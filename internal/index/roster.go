// Roster-Lesen nur für den Prüfernamen: index._reviewer und cli._reviewer
// brauchen ihn für die Beschriftung der Liegezeiten.
package index

import (
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// rosterConfigKey ist der Schlüssel des Rosters in `config`.
const rosterConfigKey = "roster"

// Reviewer liefert den Prüfernamen.
func Reviewer(db *store.DB) (string, error) {
	if _, ok, err := db.ConfigValue(rosterConfigKey); err != nil {
		return "", err
	} else if !ok {
		return "ada", nil
	}
	data, err := roster.Load(db)
	if err != nil {
		return "", err
	}
	expansion, err := data.Expansion()
	if err != nil {
		return "", err
	}
	reviewer := expansion.Reviewer
	if reviewer == "" {
		return "ada", nil
	}
	return reviewer, nil
}
