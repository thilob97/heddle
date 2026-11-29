// Package bootstrap legt eine fehlende Ablage an, übernimmt Altdateien und
// hebt eine bestehende Datenbank auf Schema 5. Die Lesemodelle baut
// `lifecycle` (store allein kennt `index` nicht).
package bootstrap

import (
	"os"
	"path/filepath"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
)

// Rebuild entspricht store._regenerate_all.
func Rebuild(db *store.DB, tx *store.Tx) error {
	return lifecycle.RegenerateAll(db, tx)
}

// Ensure entspricht store.ensure samt Migration und Datei-Upgrade.
func Ensure() error {
	home, err := store.Home()
	if err != nil {
		return err
	}
	return EnsureHome(home)
}

// EnsureHome ist Ensure für einen ausdrücklich genannten Datenordner (etwa
// das eigene Home einer Vorschau).
func EnsureHome(home string) error {
	return store.Ensure(home, RosterDir(), Rebuild)
}

// RosterDir entspricht store._legacy_roster_dir.
func RosterDir() string { return rosterDir() }

// Migrate entspricht `heddle migrate` (store.migrate).
func Migrate(force bool) (store.MigrateReport, error) {
	home, err := store.Home()
	if err != nil {
		return store.MigrateReport{}, err
	}
	return store.Migrate(home, rosterDir(), Rebuild, force)
}

// LegacyRosterDir ist der Ordner der alten Python-CLI, aus dem Altdateien und
// ein Roster einmalig übernommen werden.
const LegacyRosterDir = "~/.config/herdr-app/fabric"

// rosterDir entspricht store._legacy_roster_dir: `HEDDLE_ROSTER` oder der
// Ordner der alten Python-CLI (`<repo>/fabric`).
func rosterDir() string {
	if raw := envconfig.Get("HEDDLE_ROSTER"); raw != "" {
		return filepath.Dir(expandUser(raw))
	}
	return expandUser(LegacyRosterDir)
}

func expandUser(path string) string {
	if path == "~" || len(path) > 1 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}
