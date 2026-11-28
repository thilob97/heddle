// Package bootstrap legt eine fehlende Ablage an, übernimmt Altdateien und
// hebt eine bestehende Datenbank auf Schema 4 – der Teil, den bis Phase 4 die
// Python-CLI beim ersten Aufruf erledigt hat. Die Lesemodelle baut
// `lifecycle` (store allein kennt `index` nicht).
package bootstrap

import (
	"os"
	"path/filepath"

	"github.com/thilob97/heddle/internal/fallback"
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

// Migrate entspricht `fab migrate` (store.migrate).
func Migrate(force bool) (store.MigrateReport, error) {
	home, err := store.Home()
	if err != nil {
		return store.MigrateReport{}, err
	}
	return store.Migrate(home, rosterDir(), Rebuild, force)
}

// rosterDir entspricht store._legacy_roster_dir: `FAB_ROSTER` oder der Ordner
// der Python-CLI (`<repo>/fabric`).
func rosterDir() string {
	if raw := os.Getenv("FAB_ROSTER"); raw != "" {
		return filepath.Dir(expandUser(raw))
	}
	path := fallback.Path()
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Dir(path)
}

func expandUser(path string) string {
	if path == "~" || len(path) > 1 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}
