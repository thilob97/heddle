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

// pidAlive entspricht preview._pid_alive.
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

// processStarted entspricht preview._process_started.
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

// processGroup entspricht preview._process_group.
func processGroup(pid int) (int, bool) {
	group, err := syscall.Getpgid(pid)
	if err != nil {
		return 0, false
	}
	return group, true
}

// processMarker entspricht preview._process_marker: Linux liest /proc, macOS
// gibt fremde Umgebungen nicht heraus.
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

// processCwd entspricht preview._process_cwd.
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

// signalGroup entspricht preview._signal_group; hard wählt SIGKILL statt
// SIGTERM.
func signalGroup(pgid int, hard bool) {
	if hard {
		proc.GroupKill(pgid)
		return
	}
	proc.GroupTerm(pgid)
}
