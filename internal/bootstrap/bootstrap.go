// Package bootstrap legt eine fehlende Ablage an und prüft die
// Schema-Version einer bestehenden Datenbank.
package bootstrap

import (
	"github.com/thilob97/heddle/internal/store"
)

// Ensure legt die Ablage an, falls sie fehlt.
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
	return store.Ensure(home)
}

// Migrate legt eine frische Datenbank an oder meldet den Stand der
// bestehenden (`heddle migrate`).
func Migrate() (store.MigrateReport, error) {
	home, err := store.Home()
	if err != nil {
		return store.MigrateReport{}, err
	}
	return store.Migrate(home)
}
