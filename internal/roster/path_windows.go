//go:build windows

package roster

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// canonicalPath bringt einen vorhandenen Pfad auf die Langform der
// Windows-API: 8.3-Kurznamen (RUNNER~1) werden zu RUNNERADMIN. Git gibt
// `rev-parse --show-toplevel` bereits in Langform aus; Python-realpath ebenso.
func canonicalPath(path string) string {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buffer := make([]uint16, 32768)
	length, err := windows.GetLongPathName(pointer, &buffer[0], uint32(len(buffer)))
	if err != nil || length == 0 || int(length) >= len(buffer) {
		return path
	}
	return windows.UTF16ToString(buffer[:length])
}

// sameRepoPath vergleicht zwei normalisierte Repo-Pfade. Windows-Pfade sind
// case-insensitiv; os.SameFile erkennt zusätzlich Kurz-/Langformen (RUNNER~1
// gegen RUNNERADMIN) und Junctions, sofern beide Pfade existieren.
func sameRepoPath(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(left, right)
}
