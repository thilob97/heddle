// Package fallback übergibt Befehle, die heddle noch nicht selbst kann, an
// die bisherige Python-CLI `fab`. So lässt sich die CLI Befehl für Befehl
// nach Go ziehen, ohne dass etwas fehlt: beide arbeiten auf derselben
// SQLite-Datenbank.
package fallback

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// EnvPath wählt die Python-CLI ausdrücklich (Tests, abweichende Installation).
const EnvPath = "HEDDLE_FALLBACK"

// DefaultPath ist der Ort der Python-CLI in der heutigen Herdr-Konfiguration.
const DefaultPath = "~/.config/herdr-app/fabric/fab"

// EnvLog protokolliert jede Weitergabe als eine Zeile (nur zur Messung, wie
// viele Aufrufe noch bei Python landen).
const EnvLog = "HEDDLE_FALLBACK_LOG"

// Path liefert den Pfad zur Python-CLI; `~` wird aufgelöst.
func Path() string {
	raw := os.Getenv(EnvPath)
	if raw == "" {
		raw = DefaultPath
	}
	return expand(raw)
}

func expand(path string) string {
	if path == "~" || len(path) > 1 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// Exec ersetzt den laufenden Prozess durch `fab args…`. Ein-/Ausgabe,
// Umgebung und Exit-Code gehören danach vollständig der Python-CLI.
// Kehrt nur bei einem Fehler zurück.
func Exec(args []string) error {
	logExec(args)
	path := Path()
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("Python-CLI nicht gefunden: %s (%s setzen)", path, EnvPath)
	}
	if info.IsDir() {
		return errors.New("Python-CLI ist ein Ordner: " + path)
	}
	argv := append([]string{"python3", path}, args...)
	python, err := lookPython()
	if err != nil {
		return err
	}
	return syscall.Exec(python, argv, os.Environ())
}

// logExec schreibt argv nach $HEDDLE_FALLBACK_LOG, ohne den Aufruf zu stören.
func logExec(args []string) {
	name := os.Getenv(EnvLog)
	if name == "" {
		return
	}
	file, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	file.WriteString(strings.Join(args, " ") + "\n")
}

func lookPython() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		candidate := filepath.Join(dir, "python3")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", errors.New("python3 nicht im PATH; die Python-CLI braucht es")
}
