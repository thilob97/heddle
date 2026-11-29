// launchd-Wächter `dev.heddle.tick`: Plist schreiben,
// `launchctl bootstrap/bootout`, Marke `meta.tick_off`.
package ops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

// Label und Intervall des Dauerauftrags.
const (
	Label    = "dev.heddle.tick"
	interval = 60
)

const (
	autostartEnv    = "HEDDLE_TICK_AUTOSTART"
	launchAgentsEnv = "HEDDLE_LAUNCH_AGENTS_DIR"
)

var (
	offValues = []string{"0", "false", "off", "no"}
	onValues  = []string{"1", "true", "on", "yes"}
)

// LaunchAgentsDir entspricht tick.launch_agents_dir.
func LaunchAgentsDir() string {
	raw := strings.TrimSpace(os.Getenv(launchAgentsEnv))
	if raw == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		return abs(filepath.Join(home, "Library", "LaunchAgents"))
	}
	return abs(expandUser(raw))
}

// PlistPath entspricht tick.plist_path.
func PlistPath() string { return filepath.Join(LaunchAgentsDir(), Label+".plist") }

// ProgramPath ist der Pfad des laufenden heddle: auf ihn zeigt der
// Dauerauftrag.
func ProgramPath() string { return selfpath.Executable() }

// StandardHome entspricht tick.standard_home: der Datenort ohne HEDDLE_HOME,
// denn launchd startet ohne die Shell-Umgebung.
func StandardHome() string { return abs(expandUser(store.DefaultHome)) }

// InstalledPath ist der Ort, an den `make install` heddle legt
// (`~/.local/bin/heddle`), mit aufgelösten Symlinks.
func InstalledPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(home, ".local", "bin", "heddle")
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// AutostartEnabled: Ohne ausdrückliche Wahl (HEDDLE_TICK_AUTOSTART) legt nur
// das installierte heddle den Wächter an. Entwicklungs-Builds (`bin/heddle`,
// Worktrees, `go run`) würden sonst einen Dauerauftrag auf sich selbst
// einrichten.
func AutostartEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(autostartEnv)))
	if contains(offValues, raw) {
		return false
	}
	if runtime.GOOS != "darwin" {
		return false
	}
	if contains(onValues, raw) {
		return true
	}
	return ProgramPath() == InstalledPath()
}

// TickDisabled entspricht store.tick_disabled: Marke `meta.tick_off`.
func TickDisabled(db *store.DB) (bool, error) { return hasMeta(db, "tick_off") }

// homeDeviation entspricht tick._home_deviation.
func homeDeviation() (string, error) {
	current, err := store.Home()
	if err != nil {
		return "", err
	}
	standard := StandardHome()
	if current != standard {
		return fmt.Sprintf(
			"HEDDLE_HOME %s weicht vom Standard-Home %s ab; Auftrag nicht angelegt",
			current, standard), nil
	}
	return "", nil
}

// payload entspricht tick.payload: die Felder der Plist.
type payloadFields struct {
	Home string
	Path string
}

// Payload entspricht tick.payload.
func payload() payloadFields {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	return payloadFields{Home: StandardHome(), Path: path}
}

// PayloadText entspricht `plistlib.dumps(payload(), sort_keys=True)`.
func PayloadText() string {
	fields := payload()
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	out.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	out.WriteString(`<plist version="1.0">` + "\n")
	out.WriteString("<dict>\n")
	out.WriteString("\t<key>EnvironmentVariables</key>\n")
	out.WriteString("\t<dict>\n")
	out.WriteString("\t\t<key>HEDDLE_HOME</key>\n")
	out.WriteString("\t\t<string>" + xmlEscape(fields.Home) + "</string>\n")
	out.WriteString("\t\t<key>PATH</key>\n")
	out.WriteString("\t\t<string>" + xmlEscape(fields.Path) + "</string>\n")
	out.WriteString("\t</dict>\n")
	out.WriteString("\t<key>Label</key>\n")
	out.WriteString("\t<string>" + Label + "</string>\n")
	out.WriteString("\t<key>ProgramArguments</key>\n")
	out.WriteString("\t<array>\n")
	out.WriteString("\t\t<string>" + xmlEscape(ProgramPath()) + "</string>\n")
	out.WriteString("\t\t<string>tick</string>\n")
	out.WriteString("\t</array>\n")
	out.WriteString("\t<key>RunAtLoad</key>\n")
	out.WriteString("\t<false/>\n")
	out.WriteString("\t<key>StartInterval</key>\n")
	out.WriteString("\t<integer>" + strconv.Itoa(interval) + "</integer>\n")
	out.WriteString("</dict>\n")
	out.WriteString("</plist>\n")
	return out.String()
}

var plistHomeRE = regexp.MustCompile(`<key>HEDDLE_HOME</key>\s*<string>([^<]*)</string>`)

// plistHome entspricht tick._plist_home: `HEDDLE_HOME` aus einer vorhandenen
// Plist, `""` bei kaputter Datei.
func plistHome(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	match := plistHomeRE.FindSubmatch(data)
	if match == nil {
		return ""
	}
	return xmlUnescape(string(match[1]))
}

// Install entspricht tick.install: Plist schreiben, `meta.tick_off` räumen
// und `launchctl bootstrap` versuchen.
func Install(db *store.DB) (string, bool, string, error) {
	reason, err := homeDeviation()
	if err != nil {
		return "", false, "", err
	}
	if reason != "" {
		return "", false, reason, nil
	}
	target := PlistPath()
	if err := atomicWrite(target, PayloadText(), 0o644); err != nil {
		return "", false, err.Error(), err
	}
	if err := metaDelete(db, "tick_off"); err != nil {
		return "", false, err.Error(), err
	}
	ok, detail := launchctl("bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), target)
	return target, ok, detail, nil
}

// Uninstall entspricht tick.uninstall: `launchctl bootout`, Plist löschen,
// optional die Marke `meta.tick_off` setzen.
func Uninstall(db *store.DB, keepOff bool) (string, bool, string, error) {
	target := PlistPath()
	ok, detail := launchctl("bootout", fmt.Sprintf("gui/%d", os.Getuid()), target)
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return target, ok, detail, err
	}
	if keepOff {
		if err := metaSet(db, "tick_off", "heddle tick --uninstall"); err != nil {
			return target, ok, detail, err
		}
	}
	return target, ok, detail, nil
}

// EnsureInstalled entspricht tick.ensure_installed: fehlenden Auftrag
// anlegen, eine Plist mit abweichendem `HEDDLE_HOME` vorher ersetzen.
func EnsureInstalled(db *store.DB) (string, error) {
	if !AutostartEnabled() {
		return "", nil
	}
	disabled, err := TickDisabled(db)
	if err != nil {
		return "", err
	}
	if disabled {
		return "", nil
	}
	reason, err := homeDeviation()
	if err != nil || reason != "" {
		return "", err
	}
	target := PlistPath()
	if _, err := os.Stat(target); err == nil {
		if plistHome(target) == StandardHome() {
			return "", nil
		}
		if _, _, _, err := Uninstall(db, false); err != nil {
			return "", err
		}
		path, _, _, err := Install(db)
		return path, err
	}
	path, _, _, err := Install(db)
	return path, err
}

// launchctl entspricht tick._launchctl.
func launchctl(args ...string) (bool, string) {
	if os.Getenv("HEDDLE_TICK_NO_LAUNCHCTL") != "" {
		return false, "HEDDLE_TICK_NO_LAUNCHCTL gesetzt"
	}
	command := exec.Command("launchctl", args...)
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	done := make(chan error, 1)
	if err := command.Start(); err != nil {
		return false, err.Error()
	}
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return true, ""
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			text := strings.TrimSpace(stderr.String())
			if text == "" {
				text = strings.TrimSpace(stdout.String())
			}
			if text == "" {
				text = fmt.Sprintf("Exit %d", exit.ExitCode())
			}
			return false, text
		}
		return false, err.Error()
	case <-time.After(60 * time.Second):
		_ = command.Process.Kill()
		<-done
		return false, "timeout"
	}
}

// atomicWrite entspricht store.atomic_write: temporäre Datei, fsync, Rechte,
// dann an ihren Platz.
func atomicWrite(path, text string, mode os.FileMode) error {
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	handle, err := os.CreateTemp(folder, ".heddle-*.tmp")
	if err != nil {
		return err
	}
	tmp := handle.Name()
	if _, err := handle.WriteString(text); err != nil {
		handle.Close()
		os.Remove(tmp)
		return err
	}
	if err := handle.Sync(); err != nil {
		handle.Close()
		os.Remove(tmp)
		return err
	}
	if err := handle.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func xmlEscape(text string) string {
	text = strings.ReplaceAll(text, "&", "&amp;")
	text = strings.ReplaceAll(text, "<", "&lt;")
	text = strings.ReplaceAll(text, ">", "&gt;")
	return text
}

func xmlUnescape(text string) string {
	text = strings.ReplaceAll(text, "&lt;", "<")
	text = strings.ReplaceAll(text, "&gt;", ">")
	text = strings.ReplaceAll(text, "&quot;", `"`)
	text = strings.ReplaceAll(text, "&apos;", "'")
	return strings.ReplaceAll(text, "&amp;", "&")
}

func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

func abs(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
