// Command heddlew startet `heddle tick` ohne Konsolenfenster. Die
// Aufgabenplanung ruft es jede Minute auf; es liegt neben heddle.exe und
// reicht alle Argumente weiter (ohne Argumente: `tick`).
//
// Ein Konsolenprogramm aus der Aufgabenplanung blinkt bei jedem Lauf ein
// Fenster auf. Dieses Programm wird als windowsgui gebaut (-H=windowsgui) und
// startet heddle.exe mit CREATE_NO_WINDOW.
//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"tick"}
	}
	program := filepath.Join(filepath.Dir(self), "heddle.exe")
	cmd := exec.Command(program, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		os.Exit(1)
	}
}
