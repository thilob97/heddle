// Schreibzugriffe auf die Ablage: Lesemodelle und `meta.rev`. Sie laufen
// nur innerhalb von DB.Locked, also unter demselben flock und in derselben
// Transaktion wie die Python-CLI.
package store

import (
	"database/sql"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
)

// ReadModelKeyIndex ist der Schlüssel des Index-Lesemodells.
const ReadModelKeyIndex = "index"

// metaKeyRev ist der Schlüssel des Revisionszählers.
const metaKeyRev = "rev"

// WriteReadModel entspricht store._model_write: Wert und Zeitstempel in
// `read_models` setzen.
func (db *DB) WriteReadModel(tx *Tx, key, text string) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"INSERT INTO read_models(key,value,updated_at) VALUES (?,?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value, "+
			"updated_at=excluded.updated_at",
		key, text, at)
	return err
}

// BumpRev entspricht store._bump_rev: `meta.rev` fortschreiben und den neuen
// Wert liefern.
func (db *DB) BumpRev(tx *Tx) (int64, error) {
	var raw sql.NullString
	var value int64
	err := tx.QueryRow("SELECT value FROM meta WHERE key=?", metaKeyRev).Scan(&raw)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return 0, err
	default:
		if raw.Valid {
			if parsed, ok := pyIntText(raw.String); ok {
				value = parsed
			}
		}
	}
	value++
	if _, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		metaKeyRev, strconv.FormatInt(value, 10)); err != nil {
		return 0, err
	}
	return value, nil
}

// MetaRevision entspricht store.rev: der aktuelle Revisionszähler, sonst 0.
func (db *DB) MetaRevision() (int64, error) {
	raw, ok, err := db.MetaValue(metaKeyRev)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	if value, parsed := pyIntText(raw); parsed {
		return value, nil
	}
	return 0, nil
}

// pyIntText entspricht `int(text)` für gespeicherte Zähler: Leerraum und
// Vorzeichen sind erlaubt, alles andere ergibt keinen Wert.
func pyIntText(text string) (int64, bool) {
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}
