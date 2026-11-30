//go:build windows

package argparse

import (
	"os"

	"golang.org/x/sys/windows"
)

// terminalColumns fragt die Breite des Konsolenfensters hinter file ab.
func terminalColumns(file *os.File) int {
	if file == nil {
		return 0
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(file.Fd()), &info); err != nil {
		return 0
	}
	return int(info.Window.Right-info.Window.Left) + 1
}
