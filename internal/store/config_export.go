// Roster, Prompts und Vorlagen als Daten exportieren und importieren, wie
// store.config_export/config_import in fablib/store.py. Die Vorschau legt
// damit eine Kopie der Konfiguration in ihrer eigenen Datenbank an.
package store

import (
	"database/sql"
	"errors"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
)

// ConfigExport entspricht store.config_export: Roster, Prompts und Vorlagen
// der aktuellen Datenbank als Daten.
func (db *DB) ConfigExport() (*pyjson.Object, error) {
	result := pyjson.New()
	var roster sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM config WHERE key='roster'").Scan(&roster)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		result.Set("roster", nil)
	case err != nil:
		return nil, err
	default:
		result.Set("roster", nullableTextValue(roster))
	}
	prompts := pyjson.New()
	rows, err := db.SQL.Query("SELECT path, text FROM prompts")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var path, text string
		if err := rows.Scan(&path, &text); err != nil {
			rows.Close()
			return nil, err
		}
		prompts.Set(path, text)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	templates := pyjson.New()
	rows, err = db.SQL.Query("SELECT name, text FROM templates")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			rows.Close()
			return nil, err
		}
		templates.Set(name, text)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result.Set("prompts", prompts).Set("templates", templates), nil
}

// ConfigImport entspricht store.config_import: Einträge schreiben, die
// Importmarke setzen und `meta.rev` einmal zählen.
func (db *DB) ConfigImport(tx *Tx, data *pyjson.Object) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	if roster, ok := data.Get("roster"); ok && truthyValue(roster) {
		text, _ := roster.(string)
		if _, err := tx.Exec(
			"INSERT INTO config(key,value,updated_at) VALUES ('roster',?,?) "+
				"ON CONFLICT(key) DO UPDATE SET value=excluded.value, "+
				"updated_at=excluded.updated_at", text, at); err != nil {
			return err
		}
	}
	if prompts, ok := data.Get("prompts"); ok {
		if object, ok := prompts.(*pyjson.Object); ok {
			for _, path := range object.Keys() {
				value, _ := object.Get(path)
				text, _ := value.(string)
				if _, err := tx.Exec(
					"INSERT INTO prompts(path,text,updated_at) VALUES (?,?,?) "+
						"ON CONFLICT(path) DO UPDATE SET text=excluded.text, "+
						"updated_at=excluded.updated_at", path, text, at); err != nil {
					return err
				}
			}
		}
	}
	if templates, ok := data.Get("templates"); ok {
		if object, ok := templates.(*pyjson.Object); ok {
			for _, name := range object.Keys() {
				value, _ := object.Get(name)
				text, _ := value.(string)
				if _, err := tx.Exec(
					"INSERT INTO templates(name,text,updated_at) VALUES (?,?,?) "+
						"ON CONFLICT(name) DO UPDATE SET text=excluded.text, "+
						"updated_at=excluded.updated_at", name, text, at); err != nil {
					return err
				}
			}
		}
	}
	if _, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		configMarker, "1"); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}

// nullableTextValue entspricht `value` einer NULL-fähigen Textspalte.
func nullableTextValue(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}
