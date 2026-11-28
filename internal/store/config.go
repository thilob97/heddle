// Lesezugriffe auf Roster, Prompts und Vorlagen. Geschrieben wird hier
// nichts: Änderungen gehören der Python-CLI (Phase 2 der Roadmap).
package store

import (
	"database/sql"
	"errors"
)

// RosterKey ist der Schlüssel des Rosters in der Tabelle `config`.
const RosterKey = "roster"

// ConfigGet liest einen Konfigurationswert; das zweite Ergebnis meldet, ob
// der Schlüssel existiert (NULL zählt als fehlend).
func (db *DB) ConfigGet(key string) (string, bool, error) {
	var value sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM config WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value.String, value.Valid, nil
}

// PromptGet liest einen Prompttext; fehlt er, ist das zweite Ergebnis falsch.
func (db *DB) PromptGet(path string) (string, bool, error) {
	var text sql.NullString
	err := db.SQL.QueryRow("SELECT text FROM prompts WHERE path=?", path).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return text.String, true, nil
}

// TemplateGet liest eine Vorlage; fehlt sie, ist das zweite Ergebnis falsch.
func (db *DB) TemplateGet(name string) (string, bool, error) {
	var text sql.NullString
	err := db.SQL.QueryRow("SELECT text FROM templates WHERE name=?", name).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return text.String, true, nil
}

// TemplateNames liefert die Vorlagennamen aufsteigend wie store.template_names.
func (db *DB) TemplateNames() ([]string, error) {
	rows, err := db.SQL.Query("SELECT name FROM templates ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
