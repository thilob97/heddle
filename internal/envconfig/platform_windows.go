//go:build windows

package envconfig

import (
	"os"
	"path/filepath"
	"strings"
)

// defaultHomePath ist der Datenordner ohne HEDDLE_HOME:
// `%LOCALAPPDATA%\heddle`.
func defaultHomePath() string {
	if dir := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); dir != "" {
		return filepath.Join(dir, "heddle")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, "AppData", "Local", "heddle")
}

// defaultConfigDir ist der Ordner der Konfigurationsdatei:
// `%APPDATA%\heddle`.
func defaultConfigDir() string {
	if dir := strings.TrimSpace(os.Getenv("APPDATA")); dir != "" {
		return filepath.Join(dir, "heddle")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, "AppData", "Roaming", "heddle")
}

// defaultPreviewRootPath liegt unter dem Datenordner; die Vorschau selbst
// gibt es auf Windows nicht, der Pfad bleibt aber einheitlich.
func defaultPreviewRootPath() string {
	return filepath.Join(defaultHomePath(), "preview")
}
