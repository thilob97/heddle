// Schreibzugriffe auf Konfiguration, Prompts und Vorlagen: Wert und
// Zeitstempel setzen, samt `meta.rev` in derselben Transaktion.
package store

import (
	"github.com/thilob97/heddle/internal/clock"
)

// ConfigSet setzt Wert und Zeitstempel und zählt `meta.rev` hoch. Das
// erste Ergebnis ist der neue Stand.
func (db *DB) ConfigSet(tx *Tx, key, value string) (int64, error) {
	at, err := clock.NowMS()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(
		"INSERT INTO config(key,value,updated_at) VALUES (?,?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value, "+
			"updated_at=excluded.updated_at",
		key, value, at); err != nil {
		return 0, err
	}
	return db.BumpRev(tx)
}

// PromptSet speichert Text und Zeitstempel unter `path` und zählt `meta.rev`
// hoch.
func (db *DB) PromptSet(tx *Tx, path, text string) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		"INSERT INTO prompts(path,text,updated_at) VALUES (?,?,?) "+
			"ON CONFLICT(path) DO UPDATE SET text=excluded.text, "+
			"updated_at=excluded.updated_at",
		path, text, at); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}

// PromptDelete entfernt den Prompt `path` und zählt `meta.rev` hoch.
func (db *DB) PromptDelete(tx *Tx, path string) error {
	if _, err := tx.Exec("DELETE FROM prompts WHERE path=?", path); err != nil {
		return err
	}
	_, err := db.BumpRev(tx)
	return err
}

// TemplateSet speichert Text und Zeitstempel unter `name` und zählt
// `meta.rev` hoch.
func (db *DB) TemplateSet(tx *Tx, name, text string) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		"INSERT INTO templates(name,text,updated_at) VALUES (?,?,?) "+
			"ON CONFLICT(name) DO UPDATE SET text=excluded.text, "+
			"updated_at=excluded.updated_at",
		name, text, at); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}
