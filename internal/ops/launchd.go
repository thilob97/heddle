// launchd-Wächter `dev.heddle.tick`: Plist schreiben,
// `launchctl bootstrap/bootout`, Marke `meta.tick_off`.
package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/store"
)

// Label und Intervall des Dauerauftrags.
const (
	Label    = "dev.heddle.tick"
	interval = 60
)

const launchAgentsEnv = "HEDDLE_LAUNCH_AGENTS_DIR"

// LaunchAgentsDir liefert das launchd-Verzeichnis: `HEDDLE_LAUNCH_AGENTS_DIR`
// oder `~/Library/LaunchAgents`.
func LaunchAgentsDir() string {
	raw := strings.TrimSpace(envconfig.Get(launchAgentsEnv))
	if raw == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		return abs(filepath.Join(home, "Library", "LaunchAgents"))
	}
	return abs(expandUser(raw))
}

// PlistPath liefert den Pfad der Plist des Wächter-Auftrags.
func PlistPath() string { return filepath.Join(LaunchAgentsDir(), Label+".plist") }

// payloadFields sind die Felder der Plist.
type payloadFields struct {
	Home string
	Path string
}

// Payload liefert die Felder der Plist.
func payload() payloadFields {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	return payloadFields{Home: StandardHome(), Path: path}
}

// PayloadText serialisiert die Plist mit sortierten Schlüsseln.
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

// plistHome liest `HEDDLE_HOME` aus einer vorhandenen Plist; eine kaputte
// Datei ergibt "".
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

// launchdWatcher ist der Wächter auf macOS.
type launchdWatcher struct{}

func (launchdWatcher) name() string         { return "launchd-Auftrag" }
func (launchdWatcher) location() string     { return PlistPath() }
func (launchdWatcher) activateHint() string { return "launchctl bootstrap" }
func (launchdWatcher) deactivateHint() string {
	return "launchctl bootout"
}
func (launchdWatcher) managedHome() string { return plistHome(PlistPath()) }
func (launchdWatcher) installed() bool {
	_, err := os.Stat(PlistPath())
	return err == nil
}

// install schreibt die Plist, räumt `meta.tick_off` und versucht
// `launchctl bootstrap`.
func (launchdWatcher) install(db *store.DB) (string, bool, string, error) {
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
	// Ein schon geladener Auftrag ließe `bootstrap` mit Fehler 5 scheitern;
	// neu einrichten heißt erst abmelden. Fehlt er, scheitert nur das bootout.
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	launchctl("bootout", domain+"/"+Label)
	ok, detail := launchctl("bootstrap", domain, target)
	return target, ok, detail, nil
}

// uninstall bootet den Auftrag aus, löscht die Plist und setzt optional die
// Marke `meta.tick_off`.
func (launchdWatcher) uninstall(db *store.DB, keepOff bool) (string, bool, string, error) {
	target := PlistPath()
	ok, detail := launchctl("bootout", fmt.Sprintf("gui/%d", os.Getuid()), target)
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return target, ok, detail, err
	}
	if keepOff {
		if err := metaSet(db, "tick_off", "heddle tick --uninstall"); err != nil {
			return target, ok, detail, err
		}
	}
	return target, ok, detail, nil
}

// launchctl führt ein launchctl-Kommando aus und meldet Erfolg und Ausgabe.
func launchctl(args ...string) (bool, string) {
	if os.Getenv("HEDDLE_TICK_NO_LAUNCHCTL") != "" {
		return false, "HEDDLE_TICK_NO_LAUNCHCTL gesetzt"
	}
	return runSchedulerCommand("launchctl", args...)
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
