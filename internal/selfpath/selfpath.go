// Package selfpath findet das laufende heddle-Programm. Wächter-Auftrag,
// Autopilot-Start und Workflow-Aktionen zeigen auf denselben Pfad.
package selfpath

import (
	"os"
	"path/filepath"
)

// Executable liefert den aufgelösten Pfad des laufenden Programms:
// `os.Executable()` mit `filepath.EvalSymlinks`, um Symlinks aufzulösen.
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

// Stable liefert den dauerhaften Pfad eines installierten Programms. Homebrew
// legt jede Version unter `<prefix>/Cellar/heddle/<version>/bin/heddle` ab und
// verlinkt sie als `<prefix>/opt/heddle/bin/heddle`; `brew upgrade` entfernt
// das Cellar-Verzeichnis der alten Version. Ein Dauerauftrag auf den
// Cellar-Pfad liefe danach ins Leere, deshalb zeigt er auf den
// versionierungsfreien `opt`-Pfad. Jeder andere Pfad bleibt unverändert.
func Stable(path string) string {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || filepath.Base(clean) != "heddle" {
		return clean
	}
	// <prefix>/Cellar/heddle/<version>/bin/heddle
	bin := filepath.Dir(clean)
	version := filepath.Dir(bin)
	formula := filepath.Dir(version)
	cellar := filepath.Dir(formula)
	prefix := filepath.Dir(cellar)
	if filepath.Base(bin) != "bin" ||
		filepath.Base(formula) != "heddle" ||
		filepath.Base(cellar) != "Cellar" {
		return clean
	}
	return filepath.Join(prefix, "opt", "heddle", "bin", "heddle")
}
