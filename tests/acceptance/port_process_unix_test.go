//go:build !windows

package acceptance_test

import (
	"os"
	"runtime"
	"syscall"
)

// portTermSignal ist SIGTERM als os.Signal für den Aufrufer-Test.
func portTermSignal() os.Signal { return syscall.SIGTERM }

// portTermNumber ist die Signalnummer für die Assertions.
func portTermNumber() int { return int(syscall.SIGTERM) }

// portProcessAlive meldet, ob ein Prozess noch lebt (Zombie zählt nicht).
func portProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile("/proc/" + itoa(pid) + "/stat")
		if err != nil {
			return false
		}
		text := string(data)
		end := -1
		for index := len(text) - 1; index >= 0; index-- {
			if text[index] == ')' {
				end = index
				break
			}
		}
		if end < 0 || end+2 >= len(text) {
			return false
		}
		return text[end+2] != 'Z'
	}
	return true
}

// portKillHard beendet einen Prozess mit SIGKILL.
func portKillHard(pid int) bool {
	return syscall.Kill(pid, syscall.SIGKILL) == nil
}
