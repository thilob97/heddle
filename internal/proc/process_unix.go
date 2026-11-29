//go:build !windows

package proc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Detach löst den Prozess von der Sitzung des Aufrufers: eigener
// Prozessgruppenführer, kein SIGHUP beim Schließen des Terminals.
func Detach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}

// GroupTerm entspricht `kill -TERM -pgid`.
func GroupTerm(pgid int) {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
}

// GroupKill entspricht `kill -KILL -pgid`.
func GroupKill(pgid int) {
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// GroupAlive entspricht `kill -0 -pgid`; EPERM zählt als lebendig.
func GroupAlive(pgid int) bool {
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Alive entspricht `kill -0 pid`.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// KillTree beendet die Prozessgruppe hart.
func KillTree(pgid int) {
	GroupKill(pgid)
}

// Terminate bittet einen einzelnen Prozess zu enden (SIGTERM).
func Terminate(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
}
