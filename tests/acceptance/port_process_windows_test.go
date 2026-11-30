//go:build windows

package acceptance_test

import (
	"os"
)

// portTermSignal ist der Windows-Ersatz; die Tests, die ihn nutzen, werden
// dort übersprungen.
func portTermSignal() os.Signal { return os.Interrupt }

// portTermNumber liefert 0; Windows kennt kein SIGTERM.
func portTermNumber() int { return 0 }

// portProcessAlive meldet ohne Unix-Prozessprüfung true; die Vorschautests
// werden unter Windows übersprungen.
func portProcessAlive(pid int) bool { return pid > 0 }

// portKillHard beendet einen Prozess hart.
func portKillHard(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Kill() == nil
}
