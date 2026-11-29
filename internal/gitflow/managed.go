// Pfade, die `heddle` selbst schreibt oder ungefragt auf main committet
// (fablib/managed.py).
package gitflow

import "strings"

const (
	// FabricDir sind die von heddle verwalteten .fabric-Pfade.
	FabricDir = ".fabric/"
	// SettingsFile, KeysFile und LayoutsDir schreibt Herdr selbst.
	SettingsFile = "settings.json"
	KeysFile     = "keys.json"
	LayoutsDir   = "layouts/"
)

// AppPaths ist die App-Konfiguration.
var AppPaths = []string{SettingsFile, KeysFile, LayoutsDir}

// FabPaths ist alles, was `heddle accept` beim Rebase mitnimmt.
var FabPaths = append([]string{FabricDir}, AppPaths...)

// ConfigPaths committet der Autopilot ungefragt.
var ConfigPaths = AppPaths

// matchesPath entspricht managed._matches: Einträge mit `/` gelten für alles
// darunter, Dateien exakt.
func matchesPath(path string, allowed []string) bool {
	for _, entry := range allowed {
		if strings.HasSuffix(entry, "/") {
			if strings.HasPrefix(path, entry) {
				return true
			}
		} else if path == entry {
			return true
		}
	}
	return false
}

// IsHeddlePath entspricht managed.is_heddle_path.
func IsHeddlePath(path string) bool { return matchesPath(path, FabPaths) }

// IsConfigPath entspricht managed.is_config_path.
func IsConfigPath(path string) bool { return matchesPath(path, ConfigPaths) }
