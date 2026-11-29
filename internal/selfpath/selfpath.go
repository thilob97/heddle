// Package selfpath findet das laufende heddle-Programm. Auftrag (launchd),
// Autopilot-Start und Workflow-Aktionen zeigen auf denselben Pfad.
package selfpath

import (
	"os"
	"path/filepath"
)

// Executable liefert den aufgelösten Pfad des laufenden Programms:
// `os.Executable()` mit `filepath.EvalSymlinks` wie Pythons `realpath`.
// Lässt sich das Programm nicht ermitteln, dient `os.Args[0]`; bleibt die
// Auflösung aus, kommt der absolute Pfad ohne Symlink-Auflösung.
func Executable() string {
	path, err := os.Executable()
	if err != nil {
		path = os.Args[0]
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return path
}
