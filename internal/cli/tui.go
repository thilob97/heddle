// `tui`: startet die separat installierte Terminal-Oberfläche heddle-tui.
package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/thilob97/heddle/internal/selfpath"
)

func init() { register("tui", cmdTUI) }

// Nähte für Unit-Tests: dieselben Funktionen, austauschbar.
var (
	tuiExecutable = selfpath.Executable
	tuiLookPath   = exec.LookPath
	tuiRun        = runTUIProcess
)

// cmdTUI startet heddle-tui und gibt alle Argumente unverändert weiter. Die
// Version prüft heddle-tui selbst; heddle setzt nur HEDDLE_BIN auf das eigene
// Programm, damit die Oberfläche dieselbe CLI und Ablage nutzt.
func cmdTUI(args []string, env Env) error {
	self := tuiExecutable()
	path, ok := findHeddleTUI(self)
	if !ok {
		return UserError{Msg: installTUIHint()}
	}
	return tuiRun(path, args, tuiEnvironment(os.Environ(), self), env)
}

// findHeddleTUI sucht heddle-tui in fester Reihenfolge: HEDDLE_TUI als
// ausdrückliche Wahl, dann neben heddle, danach die üblichen Orte und PATH.
func findHeddleTUI(self string) (string, bool) {
	binary := tuiBinaryName()
	if explicit := strings.TrimSpace(os.Getenv("HEDDLE_TUI")); explicit != "" {
		path := expandTUIHome(explicit)
		if isTUIExecutable(path) {
			return path, true
		}
		return "", false
	}
	candidates := []string{filepath.Join(filepath.Dir(self), binary)}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			candidates = append(candidates, filepath.Join(local, "Programs", "heddle", binary))
		}
	} else {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, filepath.Join(home, ".local", "bin", binary))
		}
		candidates = append(candidates,
			filepath.Join("/opt/homebrew/bin", binary),
			filepath.Join("/usr/local/bin", binary),
			filepath.Join("/usr/bin", binary))
	}
	for _, candidate := range candidates {
		if isTUIExecutable(candidate) {
			return candidate, true
		}
	}
	if path, err := tuiLookPath(binary); err == nil && path != "" {
		return path, true
	}
	return "", false
}

// tuiEnvironment setzt HEDDLE_BIN auf das laufende heddle und entfernt einen
// geerbten Wert, damit die Oberfläche nicht auf ein anderes Programm zeigt.
func tuiEnvironment(environ []string, self string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if strings.HasPrefix(entry, "HEDDLE_BIN=") {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "HEDDLE_BIN="+self)
}

// installTUIHint nennt den plattformgerechten Einzeiler.
func installTUIHint() string {
	if runtime.GOOS == "windows" {
		return "heddle-tui ist nicht installiert. Installieren: " +
			"irm https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.ps1 | iex"
	}
	return "heddle-tui ist nicht installiert. Installieren: " +
		"curl -fsSL https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.sh | sh"
}

// tuiBinaryName hängt unter Windows die Endung .exe an.
func tuiBinaryName() string {
	if runtime.GOOS == "windows" {
		return "heddle-tui.exe"
	}
	return "heddle-tui"
}

// expandTUIHome löst ein führendes ~ auf.
func expandTUIHome(path string) string {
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

// isTUIExecutable prüft, ob der Pfad eine ausführbare Datei ist.
func isTUIExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}
