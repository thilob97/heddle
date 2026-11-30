//go:build !windows

package acceptance

import (
	"os"
	"syscall"
)

// exitSignal liefert die Signalnummer, wenn der Prozess durch ein Signal
// endete; sonst 0. Python meldet für denselben Fall einen negativen
// Returncode (-SIGTERM).
func exitSignal(state *os.ProcessState) int {
	if state == nil {
		return 0
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return int(status.Signal())
	}
	return 0
}
