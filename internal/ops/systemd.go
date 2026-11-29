// systemd-Wächter `heddle-tick.timer`: User-Unit schreiben,
// `systemctl --user daemon-reload/enable/disable`, Marke `meta.tick_off`.
package ops

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/store"
)

const (
	systemdServiceName = "heddle-tick.service"
	systemdTimerName   = "heddle-tick.timer"
	systemdUserEnv     = "HEDDLE_SYSTEMD_USER_DIR"
	noSystemctlEnv     = "HEDDLE_TICK_NO_SYSTEMCTL"
)

// systemdUserDir entspricht dem Ort der User-Units:
// `$HEDDLE_SYSTEMD_USER_DIR`, sonst `$XDG_CONFIG_HOME/systemd/user`, sonst
// `~/.config/systemd/user`.
func systemdUserDir() string {
	raw := strings.TrimSpace(envconfig.Get(systemdUserEnv))
	if raw != "" {
		return abs(expandUser(raw))
	}
	if raw := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); raw != "" {
		return abs(filepath.Join(expandUser(raw), "systemd", "user"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return abs(filepath.Join(home, ".config", "systemd", "user"))
}

func systemdServicePath() string { return filepath.Join(systemdUserDir(), systemdServiceName) }
func systemdTimerPath() string   { return filepath.Join(systemdUserDir(), systemdTimerName) }

type systemdPayloadFields struct {
	Home    string
	Path    string
	Program string
}

func systemdPayload() systemdPayloadFields {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	return systemdPayloadFields{
		Home:    StandardHome(),
		Path:    path,
		Program: ProgramPath(),
	}
}

// systemdServiceText ist der Inhalt von `heddle-tick.service`. `Type=oneshot`
// führt `heddle tick` einmal aus; die Umgebung entspricht der Plist, weil der
// User-Manager ohne die Shell-Umgebung startet.
func systemdServiceText() string {
	fields := systemdPayload()
	var out strings.Builder
	out.WriteString("[Unit]\n")
	out.WriteString("Description=heddle tick (Stillstands-Wächter)\n")
	out.WriteString("\n[Service]\n")
	out.WriteString("Type=oneshot\n")
	out.WriteString("ExecStart=" + systemdQuote(fields.Program) + " tick\n")
	out.WriteString("Environment=" + systemdQuote("HEDDLE_HOME="+fields.Home) + "\n")
	out.WriteString("Environment=" + systemdQuote("PATH="+fields.Path) + "\n")
	return out.String()
}

// systemdTimerText ist der Inhalt von `heddle-tick.timer`: eine Minute nach
// dem Start und danach eine Minute nach jedem Lauf. `Persistent=` gilt nur
// für `OnCalendar=`-Timer; der Lauf nach dem Boot kommt bereits über
// `OnBootSec=`.
func systemdTimerText() string {
	var out strings.Builder
	out.WriteString("[Unit]\n")
	out.WriteString("Description=heddle tick timer\n")
	out.WriteString("\n[Timer]\n")
	out.WriteString("OnBootSec=1min\n")
	out.WriteString("OnUnitActiveSec=1min\n")
	out.WriteString("AccuracySec=10s\n")
	out.WriteString("Unit=" + systemdServiceName + "\n")
	out.WriteString("\n[Install]\n")
	out.WriteString("WantedBy=timers.target\n")
	return out.String()
}

// systemdQuote schützt einen Wert vor Specifier-Expansion und fasst ihn nur
// bei Leerraum oder Sonderzeichen in Anführungszeichen.
func systemdQuote(value string) string {
	escaped := strings.ReplaceAll(value, "%", "%%")
	if !strings.ContainsAny(escaped, " \t\n\"'\\;") {
		return escaped
	}
	escaped = strings.ReplaceAll(escaped, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func systemdUnescape(value string) string {
	value = strings.ReplaceAll(value, `\\`, `\`)
	value = strings.ReplaceAll(value, `\"`, `"`)
	return strings.ReplaceAll(value, "%%", "%")
}

// systemdHome liest `HEDDLE_HOME` aus einer vorhandenen Service-Datei; "" ohne
// Datei oder bei kaputtem Inhalt.
func systemdHome(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "Environment=") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "Environment="))
		if strings.HasPrefix(value, `"`) {
			end := strings.Index(value[1:], `"`)
			if end < 0 {
				continue
			}
			value = value[1 : 1+end]
		}
		if !strings.HasPrefix(value, "HEDDLE_HOME=") {
			continue
		}
		return systemdUnescape(strings.TrimPrefix(value, "HEDDLE_HOME="))
	}
	return ""
}

// systemdWatcher ist der Wächter auf Linux.
type systemdWatcher struct{}

func (systemdWatcher) name() string     { return "systemd-Timer" }
func (systemdWatcher) location() string { return systemdServicePath() }
func (systemdWatcher) activateHint() string {
	return "systemctl --user enable --now " + systemdTimerName
}
func (systemdWatcher) deactivateHint() string {
	return "systemctl --user disable --now " + systemdTimerName
}
func (systemdWatcher) managedHome() string { return systemdHome(systemdServicePath()) }

// installed: schon eine der beiden Unit-Dateien gilt als Auftrag, damit ein
// halber Stand beim Reparieren erst sauber abgebaut wird.
func (systemdWatcher) installed() bool {
	for _, path := range []string{systemdServicePath(), systemdTimerPath()} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// install schreibt Service und Timer, räumt `meta.tick_off` und lädt den
// Timer. Fehlt systemctl oder die User-Session, bleiben die Dateien liegen
// und der Hinweis nennt den Grund.
func (systemdWatcher) install(db *store.DB) (string, bool, string, error) {
	reason, err := homeDeviation()
	if err != nil {
		return "", false, "", err
	}
	if reason != "" {
		return "", false, reason, nil
	}
	service := systemdServicePath()
	if err := atomicWrite(service, systemdServiceText(), 0o644); err != nil {
		return "", false, err.Error(), err
	}
	if err := atomicWrite(systemdTimerPath(), systemdTimerText(), 0o644); err != nil {
		return "", false, err.Error(), err
	}
	if err := metaDelete(db, "tick_off"); err != nil {
		return "", false, err.Error(), err
	}
	reloadOK, reloadDetail := systemctl("daemon-reload")
	enableOK, enableDetail := systemctl("enable", "--now", systemdTimerName)
	if reloadOK && enableOK {
		return service, true, "", nil
	}
	detail := reloadDetail
	if detail == "" {
		detail = enableDetail
	}
	if detail == "" {
		detail = "systemctl --user"
	}
	return service, false, detail, nil
}

// uninstall deaktiviert den Timer, löscht beide Unit-Dateien und lädt neu.
func (systemdWatcher) uninstall(db *store.DB, keepOff bool) (string, bool, string, error) {
	service := systemdServicePath()
	disableOK, disableDetail := systemctl("disable", "--now", systemdTimerName)
	for _, path := range []string{systemdTimerPath(), service} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return service, disableOK, disableDetail, err
		}
	}
	reloadOK, reloadDetail := systemctl("daemon-reload")
	if keepOff {
		if err := metaSet(db, "tick_off", "heddle tick --uninstall"); err != nil {
			return service, disableOK && reloadOK, disableDetail, err
		}
	}
	if disableOK && reloadOK {
		return service, true, "", nil
	}
	detail := disableDetail
	if detail == "" {
		detail = reloadDetail
	}
	if detail == "" {
		detail = "systemctl --user"
	}
	return service, false, detail, nil
}

// systemctl entspricht dem User-Aufruf; `HEDDLE_TICK_NO_SYSTEMCTL` schaltet
// ihn für Tests ab.
func systemctl(args ...string) (bool, string) {
	if os.Getenv(noSystemctlEnv) != "" {
		return false, noSystemctlEnv + " gesetzt"
	}
	return runSchedulerCommand("systemctl", append([]string{"--user"}, args...)...)
}
