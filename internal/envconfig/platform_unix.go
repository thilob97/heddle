//go:build !windows

package envconfig

import (
	"os"
	"path/filepath"
)

// defaultHomePath ist der Datenordner ohne HEDDLE_HOME.
func defaultHomePath() string { return "~/.local/share/heddle" }

// defaultConfigDir ist der Ordner der Konfigurationsdatei:
// `$XDG_CONFIG_HOME/heddle`, sonst `~/.config/heddle`.
func defaultConfigDir() string {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return filepath.Join(expand(base), "heddle")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".config", "heddle")
}

// defaultPreviewRootPath ist der gemeinsame Vorschau-Ordner.
func defaultPreviewRootPath() string { return "/tmp/heddle-preview" }
