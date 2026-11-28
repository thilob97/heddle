// Schreibzugriffe auf Konfiguration, Prompts und Vorlagen: dieselben
// Anweisungen wie store.config_set/prompt_set/prompt_delete/template_set in
// der Python-CLI, samt `meta.rev` in derselben Transaktion.
package store

import (
	"github.com/thilob97/heddle/internal/clock"
)

// ConfigSet entspricht store.config_set: Wert und Zeitstempel setzen und
// `meta.rev` hochzählen. Das erste Ergebnis ist der neue Stand.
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

// PromptSet entspricht store.prompt_set.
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

// PromptDelete entspricht store.prompt_delete.
func (db *DB) PromptDelete(tx *Tx, path string) error {
	if _, err := tx.Exec("DELETE FROM prompts WHERE path=?", path); err != nil {
		return err
	}
	_, err := db.BumpRev(tx)
	return err
}

// TemplateSet entspricht store.template_set.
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
