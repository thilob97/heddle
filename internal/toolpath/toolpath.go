// Package toolpath findet die Hilfsprogramme hc und herdr-app. Ein Start aus
// einer GUI erbt oft keinen Shell-PATH; deshalb sucht heddle dieselben Orte,
// an denen die Herdr-Mods die Programme suchen: zuerst die ausdrückliche
// Umgebungsvariable bzw. der Konfigurationsschlüssel, dann neben heddle,
// ~/.local/bin, /opt/homebrew/bin, /usr/local/bin und zuletzt PATH.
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

const searchHint = "neben heddle, ~/.local/bin, /opt/homebrew/bin, /usr/local/bin, PATH"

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
	out = append(out, filepath.Join(filepath.Dir(executableFn()), name))
	if home, err := homeDirFn(); err == nil && home != "" {
		out = append(out, filepath.Join(home, ".local", "bin", name))
	}
	out = append(out,
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name))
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
		return name + " nicht gefunden (gesucht: " + key + ", " + searchHint + ")"
	}
	return name + " nicht gefunden (gesucht: " + searchHint + ")"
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

// executableNames ergänzt unter Windows die Endung .exe.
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
