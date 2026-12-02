// Package toolpath findet die Hilfsprogramme hc und herdr-app. Ein Start aus
// einer GUI erbt oft keinen Shell-PATH; deshalb sucht heddle dieselben Orte,
// an denen die Herdr-Mods die Programme suchen: zuerst die ausdrückliche
// Umgebungsvariable bzw. der Konfigurationsschlüssel, dann neben heddle, auf
// Unix ~/.local/bin, /opt/homebrew/bin und /usr/local/bin, unter Windows
// %LOCALAPPDATA%\Programs\heddle und zuletzt PATH.
package toolpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/selfpath"
)

const (
	// Hc ist herdr-core.
	Hc = "hc"
	// HerdrApp ist Herdrs Fenster.
	HerdrApp = "herdr-app"
)

// Nähte für Unit-Tests: dieselben Funktionen, austauschbar.
var (
	executableFn = selfpath.Executable
	lookPathFn   = exec.LookPath
	homeDirFn    = os.UserHomeDir
)

// EnvKey liefert die konfigurierbare Umgebungsvariable eines Programms.
func EnvKey(name string) string {
	switch name {
	case Hc:
		return "HEDDLE_HC"
	case HerdrApp:
		return "HEDDLE_HERDR_APP"
	}
	return ""
}

// Candidates liefert die Suchorte in Reihenfolge. Nicht vorhandene Pfade
// bleiben in der Liste; Find prüft sie der Reihe nach.
func Candidates(name string) []string {
	out := []string{}
	if key := EnvKey(name); key != "" {
		if value := envconfig.Get(key); value != "" {
			out = append(out, expandHome(value))
		}
	}
	binary := binaryName(name)
	out = append(out, filepath.Join(filepath.Dir(executableFn()), binary))
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			out = append(out, filepath.Join(local, "Programs", "heddle", binary))
		}
	} else {
		if home, err := homeDirFn(); err == nil && home != "" {
			out = append(out, filepath.Join(home, ".local", "bin", binary))
		}
		out = append(out,
			filepath.Join("/opt/homebrew/bin", binary),
			filepath.Join("/usr/local/bin", binary))
	}
	if path, err := lookPathFn(name); err == nil && path != "" {
		out = append(out, path)
	}
	return out
}

// Resolve liefert den ersten vorhandenen Pfad. Findet sich keiner, bleibt der
// bloße Name; ein Start meldet dann errNotFound und NotFound nennt die Orte.
func Resolve(name string) string {
	if path, ok := Find(name); ok {
		return path
	}
	return name
}

// Find liefert den ersten vorhandenen, ausführbaren Pfad.
func Find(name string) (string, bool) {
	for _, candidate := range Candidates(name) {
		for _, path := range executableNames(candidate) {
			if isExecutable(path) {
				return path, true
			}
		}
	}
	return "", false
}

// NotFound ist die Meldung, wenn kein Suchort das Programm hat.
func NotFound(name string) string {
	if key := EnvKey(name); key != "" {
		return name + " nicht gefunden (gesucht: " + key + ", " + searchHint() + ")"
	}
	return name + " nicht gefunden (gesucht: " + searchHint() + ")"
}

// searchHint nennt die plattformgerechten Suchorte.
func searchHint() string {
	if runtime.GOOS == "windows" {
		return `neben heddle, %LOCALAPPDATA%\Programs\heddle, PATH`
	}
	return "neben heddle, ~/.local/bin, /opt/homebrew/bin, /usr/local/bin, PATH"
}

// binaryName hängt unter Windows die Endung .exe an.
func binaryName(name string) string {
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(name), ".exe") {
		return name + ".exe"
	}
	return name
}

// expandHome löst ein führendes ~ auf; die Umgebung liefert den Pfad roh.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
		return path
	}
	home, err := homeDirFn()
	if err != nil || home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, path[2:])
}

// executableNames ergänzt unter Windows die Endung .exe, etwa für einen
// ausdrücklich gesetzten Pfad ohne Endung.
func executableNames(path string) []string {
	if runtime.GOOS != "windows" {
		return []string{path}
	}
	if strings.EqualFold(filepath.Ext(path), ".exe") {
		return []string{path}
	}
	return []string{path, path + ".exe"}
}

// isExecutable meldet eine reguläre Datei mit Ausführungsrecht.
func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}
