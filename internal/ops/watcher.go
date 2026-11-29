// Wächter-Abstraktion: `heddle tick` läuft je nach System als launchd-Auftrag
// (macOS) oder systemd-Timer (Linux). Die Befehle und Texte der CLI arbeiten
// nur mit dieser Schnittstelle.
package ops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

const autostartEnv = "HEDDLE_TICK_AUTOSTART"

var (
	offValues = []string{"0", "false", "off", "no"}
	onValues  = []string{"1", "true", "on", "yes"}
)

// watcher ist der systemabhängige Dauerauftrag für `heddle tick`.
type watcher interface {
	// name erscheint in Meldungen: „launchd-Auftrag“ oder „systemd-Timer“.
	name() string
	// location ist die Datei, die den Auftrag beschreibt.
	location() string
	// activateHint und deactivateHint benennen den Befehl, dessen Fehler als
	// Hinweis erscheint.
	activateHint() string
	deactivateHint() string
	// managedHome liest HEDDLE_HOME aus einem vorhandenen Auftrag; "" ohne
	// Datei oder bei kaputtem Inhalt.
	managedHome() string
	// installed meldet, ob der Auftrag vollständig vorhanden ist.
	installed() bool
	install(*store.DB) (string, bool, string, error)
	uninstall(*store.DB, bool) (string, bool, string, error)
}

// currentWatcher liefert den Wächter des laufenden Systems. Auf anderen
// Systemen gibt es keinen; der Autostart bleibt dort aus.
func currentWatcher() (watcher, bool) {
	switch runtime.GOOS {
	case "darwin":
		return launchdWatcher{}, true
	case "linux":
		return systemdWatcher{}, true
	case "windows":
		return schtasksWatcher{}, true
	}
	return nil, false
}

func unsupportedWatcherError() error {
	return fmt.Errorf("heddle tick --install wird auf %s nicht unterstützt", runtime.GOOS)
}

// WatcherName beschreibt den Auftrag in Meldungen.
func WatcherName() string {
	platform, ok := currentWatcher()
	if !ok {
		return "Wächter"
	}
	return platform.name()
}

// WatcherShortName ist der Systemname ohne „-Auftrag“ für kurze Sätze.
func WatcherShortName() string {
	switch runtime.GOOS {
	case "darwin":
		return "launchd"
	case "linux":
		return "systemd-Timer"
	case "windows":
		return "Aufgabenplanung"
	}
	return runtime.GOOS
}

// WatcherActivateHint benennt den Befehl, der den Auftrag aktiviert.
func WatcherActivateHint() string {
	platform, ok := currentWatcher()
	if !ok {
		return "Wächter"
	}
	return platform.activateHint()
}

// WatcherDeactivateHint benennt den Befehl, der den Auftrag deaktiviert.
func WatcherDeactivateHint() string {
	platform, ok := currentWatcher()
	if !ok {
		return "Wächter"
	}
	return platform.deactivateHint()
}

// WatcherLocation ist die Datei, die den Auftrag beschreibt.
func WatcherLocation() string {
	platform, ok := currentWatcher()
	if !ok {
		return ""
	}
	return platform.location()
}

// WatcherInstalled meldet, ob der Auftrag vollständig vorhanden ist.
func WatcherInstalled() bool {
	platform, ok := currentWatcher()
	if !ok {
		return false
	}
	return platform.installed()
}

// ProgramPath ist der dauerhafte Pfad des laufenden heddle: auf ihn zeigt der
// Dauerauftrag. Bei einer Homebrew-Installation ist das der
// versionierungsfreie `<prefix>/opt/heddle/bin/heddle`, sonst der aufgelöste
// Pfad; ein `brew upgrade` entfernt das Cellar-Verzeichnis der alten Version.
func ProgramPath() string { return selfpath.Stable(selfpath.Executable()) }

// StandardHome entspricht tick.standard_home: der Datenort, den der Wächter
// ohne die Shell-Umgebung liest – der Dateiwert `home`, sonst der eingebaute
// Standard (`~/.local/share/heddle`).
func StandardHome() string {
	if value, ok := envconfig.Standard("HEDDLE_HOME"); ok {
		return abs(expandUser(value))
	}
	return abs(expandUser(envconfig.HomeDefault()))
}

// InstalledPath ist der Ort, an den die Installation heddle legt, mit
// aufgelösten Symlinks: `~/.local/bin/heddle` bzw. unter Windows
// `%LOCALAPPDATA%\Programs\heddle\heddle.exe`.
func InstalledPath() string { return installedPath() }

// AutostartEnabled: Ohne ausdrückliche Wahl (HEDDLE_TICK_AUTOSTART) legt nur
// das installierte heddle den Wächter an. Entwicklungs-Builds (`bin/heddle`,
// Worktrees, `go run`) würden sonst einen Dauerauftrag auf sich selbst
// einrichten. Auf Systemen ohne Wächter bleibt der Autostart aus.
func AutostartEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(envconfig.Get(autostartEnv)))
	if contains(offValues, raw) {
		return false
	}
	if _, ok := currentWatcher(); !ok {
		return false
	}
	if contains(onValues, raw) {
		return true
	}
	return autostartPath(ProgramPath())
}

// autostartPath meldet, ob ein Programm an einem der Orte liegt, an denen eine
// Paket-Installation heddle ablegt: `~/.local/bin/heddle` (Installer,
// `make install`), `%LOCALAPPDATA%\Programs\heddle\heddle.exe` (Windows),
// `<prefix>/opt/heddle/bin/heddle` (Homebrew; jedes Präfix, z. B.
// /opt/homebrew, /usr/local, /home/linuxbrew/.linuxbrew) und
// `/usr/bin/heddle` (deb/rpm). Entwicklungs-Builds (`bin/heddle`, Worktrees,
// `go run`) richten so keinen Dauerauftrag auf sich selbst ein.
func autostartPath(path string) bool {
	if path == "" {
		return false
	}
	if installed := InstalledPath(); installed != "" && pathEqual(path, installed) {
		return true
	}
	if pathEqual(path, "/usr/bin/heddle") {
		return true
	}
	bin := filepath.Dir(path)
	base := filepath.Base(path)
	if !filepath.IsAbs(path) || (base != "heddle" && base != "heddle.exe") ||
		filepath.Base(bin) != "bin" {
		return false
	}
	return filepath.Base(filepath.Dir(bin)) == "heddle" &&
		filepath.Base(filepath.Dir(filepath.Dir(bin))) == "opt"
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

// Install entspricht tick.install im Wächter des laufenden Systems.
func Install(db *store.DB) (string, bool, string, error) {
	platform, ok := currentWatcher()
	if !ok {
		return "", false, "", unsupportedWatcherError()
	}
	return platform.install(db)
}

// Uninstall entspricht tick.uninstall im Wächter des laufenden Systems.
func Uninstall(db *store.DB, keepOff bool) (string, bool, string, error) {
	platform, ok := currentWatcher()
	if !ok {
		return "", false, "", fmt.Errorf(
			"heddle tick --uninstall wird auf %s nicht unterstützt", runtime.GOOS)
	}
	return platform.uninstall(db, keepOff)
}

// EnsureInstalled entspricht tick.ensure_installed: fehlenden Auftrag
// anlegen, einen Auftrag mit abweichendem `HEDDLE_HOME` vorher ersetzen.
func EnsureInstalled(db *store.DB) (string, error) {
	platform, ok := currentWatcher()
	if !ok {
		return "", nil
	}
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
	if platform.installed() && platform.managedHome() == StandardHome() {
		return "", nil
	}
	if platform.installed() {
		if _, _, _, err := platform.uninstall(db, false); err != nil {
			return "", err
		}
	}
	path, _, _, err := platform.install(db)
	return path, err
}

// runSchedulerCommand führt ein Wächter-Kommando mit Zeitlimit aus. Der
// Fehlertext ist die erste nichtleere Meldung des Kommandos.
func runSchedulerCommand(name string, args ...string) (bool, string) {
	command := proc.Command(name, args...)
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

func expandUser(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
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
