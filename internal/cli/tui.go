// `tui`: startet die separat installierte Terminal-Oberfläche heddle-tui.
package cli

import (
	"errors"
	"fmt"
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
	tuiInstallRun = runInstaller
)

// tuiInstallerURL ist der Installer von heddle-tui je Plattform.
func tuiInstallerURL(goos string) string {
	if goos == "windows" {
		return "https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.ps1"
	}
	return "https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.sh"
}

// cmdTUI startet heddle-tui und gibt alle Argumente unverändert weiter.
// heddle-tui prüft beim Start `heddle version --json`; heddle setzt nur
// HEDDLE_BIN auf das eigene Programm, damit die Oberfläche dieselbe CLI und
// Ablage nutzt. `heddle tui --install` installiert oder aktualisiert
// heddle-tui neben heddle.
func cmdTUI(args []string, env Env) error {
	self := tuiExecutable()
	if len(args) == 1 && args[0] == "--install" {
		return installTUI(self, env)
	}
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

// installTUIHint nennt den Weg über heddle selbst und den Einzeiler.
func installTUIHint() string {
	if runtime.GOOS == "windows" {
		return "heddle-tui ist nicht installiert. Installieren: heddle tui --install " +
			"(oder: irm " + tuiInstallerURL("windows") + " | iex)"
	}
	return "heddle-tui ist nicht installiert. Installieren: heddle tui --install " +
		"(oder: curl -fsSL " + tuiInstallerURL(runtime.GOOS) + " | sh)"
}

// homebrewPath erkennt ein von Homebrew verwaltetes heddle; dort gehört
// heddle-tui ebenfalls in Homebrew.
func homebrewPath(path string) bool {
	slash := filepath.ToSlash(path)
	return strings.Contains(slash, "/Cellar/") || strings.HasPrefix(slash, "/opt/homebrew/") ||
		strings.Contains(slash, "/.linuxbrew/") || strings.Contains(slash, "/linuxbrew/")
}

// tuiInstallCommand baut den Aufruf des heddle-tui-Installers für den Ordner.
func tuiInstallCommand(goos, dir string) []string {
	if goos == "windows" {
		script := "& ([scriptblock]::Create((Invoke-RestMethod '" + tuiInstallerURL(goos) + "'))) -Dir '" +
			strings.ReplaceAll(dir, "'", "''") + "'"
		return []string{"powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script}
	}
	return []string{"/bin/sh", "-c", `curl -fsSL "$1" | sh -s -- --dir "$2"`, "sh", tuiInstallerURL(goos), dir}
}

// installTUI installiert oder aktualisiert heddle-tui: neben einem
// gefundenen heddle-tui, sonst neben heddle. Bei Homebrew nennt es den
// brew-Befehl, statt in den Cellar zu schreiben.
func installTUI(self string, env Env) error {
	dir := filepath.Dir(self)
	if existing, ok := findHeddleTUI(self); ok {
		dir = filepath.Dir(existing)
	}
	if homebrewPath(self) || homebrewPath(dir) {
		return UserError{Msg: "heddle kommt aus Homebrew; heddle-tui ebenso: " +
			"brew install thilob97/heddle/heddle-tui (brew upgrade heddle aktualisiert es mit)"}
	}
	command := tuiInstallCommand(runtime.GOOS, dir)
	fmt.Fprintf(env.Stderr, "heddle-tui wird nach %s installiert …\n", dir)
	return tuiInstallRun(command, env)
}

// runInstaller führt den Installer mit Terminal-Ausgabe aus und reicht den
// Exit-Code weiter.
func runInstaller(command []string, env Env) error {
	run := exec.Command(command[0], command[1:]...)
	run.Stdin = os.Stdin
	run.Stdout = env.Stdout
	run.Stderr = env.Stderr
	err := run.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return ExitError{Code: exit.ExitCode()}
	}
	return err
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
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return info.Mode().Perm()&0o111 != 0
}
