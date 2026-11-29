//go:build !windows

package main

import "os/exec"

// shCommand ist der POSIX-Fall; der Starter wird nur unter Windows gebaut
// (scripts/acceptance.sh), damit das Paket aber auch dort übersetzt.
func shCommand(script string, args []string) *exec.Cmd {
	return exec.Command("sh", append([]string{script}, args...)...)
}
