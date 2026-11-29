// Windows-Wächter `heddle tick` in der Aufgabenplanung: `schtasks` legt einen
// Task an, der jede Minute läuft; `meta.tick_off` bleibt die Pause-Marke wie
// bei launchd und systemd.
package ops

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

const (
	// schtasksTask ist der Name des Tasks in der Aufgabenplanung.
	schtasksTask = "heddle tick"
	// launcherName ist das fensterlose Hilfsprogramm neben heddle.exe.
	launcherName = "heddlew.exe"
	// noSchtasksEnv schaltet die schtasks-Aufrufe für Tests ab.
	noSchtasksEnv = "HEDDLE_TICK_NO_SCHTASKS"
)

// schtasksWatcher ist der Wächter unter Windows.
type schtasksWatcher struct{}

func (schtasksWatcher) name() string         { return "Aufgabenplanung-Auftrag" }
func (schtasksWatcher) location() string     { return schtasksTask }
func (schtasksWatcher) activateHint() string { return "schtasks /Create" }
func (schtasksWatcher) deactivateHint() string {
	return "schtasks /Delete"
}

// managedHome: Der Task backt kein HEDDLE_HOME ein, sondern erbt die
// Benutzerumgebung und liest sonst die Konfigurationsdatei. Ein vorhandener
// Task verwaltet damit immer den Standard-Home. Die Antwort kostet keinen
// zweiten schtasks-Aufruf; `installed` prüft der Aufrufer separat.
func (schtasksWatcher) managedHome() string { return StandardHome() }

// installed fragt die Aufgabenplanung. HEDDLE_TICK_NO_SCHTASKS gilt wie ein
// fehlender Task.
func (schtasksWatcher) installed() bool { return schtasksInstalled() }

func schtasksInstalled() bool {
	if os.Getenv(noSchtasksEnv) != "" {
		return false
	}
	ok, _ := schtasks("/Query", "/TN", schtasksTask)
	return ok
}

// install legt den Task an und räumt `meta.tick_off`. Der Task startet
// heddlew.exe (fensterlos), damit nicht jede Minute ein Konsolenfenster
// aufblitzt; fehlt es, zeigt der Task auf heddle.exe selbst.
func (schtasksWatcher) install(db *store.DB) (string, bool, string, error) {
	reason, err := homeDeviation()
	if err != nil {
		return "", false, "", err
	}
	if reason != "" {
		return "", false, reason, nil
	}
	run := taskRun()
	ok, detail := schtasks("/Create", "/TN", schtasksTask,
		"/SC", "MINUTE", "/MO", "1", "/TR", run, "/F")
	if err := metaDelete(db, "tick_off"); err != nil {
		return schtasksTask, ok, detail, err
	}
	return schtasksTask, ok, detail, nil
}

// uninstall löscht den Task; keepOff setzt die Pause-Marke.
func (schtasksWatcher) uninstall(db *store.DB, keepOff bool) (string, bool, string, error) {
	ok, detail := schtasks("/Delete", "/TN", schtasksTask, "/F")
	if keepOff {
		if err := metaSet(db, "tick_off", "heddle tick --uninstall"); err != nil {
			return schtasksTask, ok, detail, err
		}
	}
	return schtasksTask, ok, detail, nil
}

// taskRun ist die Befehlszeile des Tasks: der fensterlose Starter neben dem
// laufenden heddle, sonst heddle selbst.
func taskRun() string { return taskRunFor(ProgramPath()) }

// taskRunFor baut die Befehlszeile für ein Programm; nur so ist die Wahl
// zwischen heddlew.exe und heddle.exe testbar.
func taskRunFor(program string) string {
	launcher := filepath.Join(filepath.Dir(program), launcherName)
	if info, err := os.Stat(launcher); err != nil || info.IsDir() {
		launcher = program
	}
	if strings.ContainsAny(launcher, " \t") {
		return `"` + launcher + `" tick`
	}
	return launcher + " tick"
}

// schtasks führt einen Aufgabenplanungs-Aufruf aus; HEDDLE_TICK_NO_SCHTASKS
// schaltet ihn ab.
func schtasks(args ...string) (bool, string) {
	if os.Getenv(noSchtasksEnv) != "" {
		return false, noSchtasksEnv + " gesetzt"
	}
	return runSchedulerCommand("schtasks", args...)
}
