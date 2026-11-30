//go:build !windows

package preview

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/thilob97/heddle/internal/proc"
)

// supportedPlatform: Vorschau braucht ps/lsof und Prozessgruppen.
func supportedPlatform() bool { return true }

// pidAlive meldet, ob der Prozess mit dieser PID läuft.
func pidAlive(pid any) bool {
	value, ok := pidOf(pid)
	if !ok {
		return false
	}
	process, err := os.FindProcess(value)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

// processStarted liefert die Startzeit des Prozesses aus `ps`.
func processStarted(pid int) (string, bool) {
	command := proc.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		return "", false
	}
	text := strings.TrimSpace(stdout.String())
	return text, text != ""
}

// processGroup liefert die Prozessgruppe der PID.
func processGroup(pid int) (int, bool) {
	group, err := syscall.Getpgid(pid)
	if err != nil {
		return 0, false
	}
	return group, true
}

// processMarker erkennt die Markierung in der Umgebung; Linux liest /proc,
// macOS gibt fremde Umgebungen nicht heraus.
func processMarker(pid int) (bool, string) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return false, ""
	}
	prefix := []byte(MarkerEnv + "=")
	for _, entry := range bytes.Split(data, []byte{0}) {
		if bytes.HasPrefix(entry, prefix) {
			return true, string(entry[len(prefix):])
		}
	}
	return true, ""
}

// processCwd liefert das Arbeitsverzeichnis des Prozesses über lsof.
func processCwd(pid int) (string, bool) {
	command := proc.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		return "", false
	}
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			return resolvePath(line[1:]), true
		}
	}
	return "", false
}

// signalGroup signalisiert die Gruppe; hard wählt SIGKILL statt SIGTERM.
func signalGroup(pgid int, hard bool) {
	if hard {
		proc.GroupKill(pgid)
		return
	}
	proc.GroupTerm(pgid)
}
