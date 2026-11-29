// Roster-Lesen nur für den Prüfernamen: index._reviewer und cli._reviewer
// brauchen ihn für die Beschriftung der Liegezeiten.
package index

import (
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// migratesOnLoad entspricht teams.migrate: Nur ohne `teams`-Liste und mit
// `agents`- oder `blueprints`-Liste schreibt agents.load beim Laden um.
func migratesOnLoad(roster *pyjson.Object) bool {
	if roster == nil || arrayType(field(roster, "teams")) {
		return false
	}
	return arrayType(field(roster, "agents")) || arrayType(field(roster, "blueprints"))
}

// rosterConfigKey ist der Schlüssel des Rosters in `config`.
const rosterConfigKey = "roster"

// Reviewer liefert den Prüfernamen wie agents.load + index._reviewer.
// Ein Roster, das die Python-CLI erst migrieren müsste, führt zu
// store.ErrDelegate: Diese Migration schreibt und gehört ihr.
func Reviewer(db *store.DB) (string, error) {
	raw, ok, err := db.ConfigValue(rosterConfigKey)
	if err != nil {
		return "", err
	}
	if !ok {
		return "ada", nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return "", store.ErrDelegate
	}
	roster := asObject(parsed)
	if roster == nil {
		return "", store.ErrDelegate
	}
	reviewer := ""
	if teams := asArray(field(roster, "teams")); len(teams) > 0 {
		for _, value := range teams {
			team := asObject(value)
			if team == nil {
				continue
			}
			reviewer = strOrEmpty(field(team, "reviewer"))
			break
		}
	} else {
		// Legacy-Roster mit Agenten migriert die Python-CLI beim Laden. Ein
		// `teams` als Liste (auch leer) ist bereits die neue Form.
		if migratesOnLoad(roster) {
			return "", store.ErrDelegate
		}
		reviewer = strOrEmpty(field(roster, "reviewer"))
	}
	if reviewer == "" {
		return "ada", nil
	}
	return reviewer, nil
}
