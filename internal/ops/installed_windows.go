//go:build windows

package ops

import (
	"os"
	"path/filepath"
	"strings"
)

// installedPath ist der Ort, an den der PowerShell-Installer heddle legt:
// `%LOCALAPPDATA%\Programs\heddle\heddle.exe`.
func installedPath() string {
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, "AppData", "Local")
	}
	path := filepath.Join(base, "Programs", "heddle", "heddle.exe")
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// pathEqual vergleicht zwei Pfade ohne Rücksicht auf Groß- und
// Kleinschreibung: Windows-Dateisysteme sind case-insensitiv.
func pathEqual(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
