//go:build !windows

package ops

import (
	"os"
	"path/filepath"
)

// installedPath ist der Ort, an den Installer und `make install` heddle
// legen: `~/.local/bin/heddle`.
func installedPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(home, ".local", "bin", "heddle")
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// pathEqual vergleicht zwei Pfade; Unix unterscheidet Groß- und Kleinschreibung.
func pathEqual(a, b string) bool { return a == b }
