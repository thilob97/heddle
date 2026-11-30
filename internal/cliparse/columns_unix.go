//go:build unix

package cliparse

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalColumns fragt die Breite des Terminals hinter file ab.
func terminalColumns(file *os.File) int {
	if file == nil {
		return 0
	}
	size, err := unix.IoctlGetWinsize(int(file.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0
	}
	return int(size.Col)
}
