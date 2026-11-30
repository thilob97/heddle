// Schreibzugriffe auf Workflow-Definitionen, -Läufe und -Schritte sowie
// `meta`-Marken ohne Revisionszählung. Sie laufen nur innerhalb von
// DB.Locked.
package store

import (
	"database/sql"
	"errors"
	"strconv"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
)

// FlowDefinitionSave speichert die Definition samt Zeitstempel; ein gleicher
// Name wird überschrieben.
func (db *DB) FlowDefinitionSave(tx *Tx, name string, data *jsonv.Object) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	encoded, err := jsonv.MarshalCompact(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"INSERT INTO workflows(name,data,created_at,updated_at) VALUES (?,?,?,?) "+
			"ON CONFLICT(name) DO UPDATE SET data=excluded.data, updated_at=excluded.updated_at",
		name, string(encoded), at, at)
	return err
}

// FlowDefinitionLoad liefert die Definition und ergänzt `name` und
// `updated_at`; kaputtes JSON zählt als leeres Objekt.
func (db *DB) FlowDefinitionLoad(name string) (*jsonv.Object, bool, error) {
	var rowName string
	var data sql.NullString
	var updatedAt sql.NullInt64
	err := db.SQL.QueryRow(
		"SELECT name,data,updated_at FROM workflows WHERE name=?", name).
		Scan(&rowName, &data, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	object, ok := flowParse(data, jsonv.New()).(*jsonv.Object)
	if !ok {
		object = jsonv.New()
	}
	object.Set("name", rowName)
	object.Set("updated_at", nullIntValue(updatedAt))
	return object, true, nil
}

// FlowDefinitionDelete löscht die Definition und meldet, ob sie existierte.
func (db *DB) FlowDefinitionDelete(tx *Tx, name string) (bool, error) {
	result, err := tx.Exec("DELETE FROM workflows WHERE name=?", name)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// FlowRunList liefert die Läufe ohne die Schritte; die Engine liest die
// Schritte nur bei Bedarf.
func (db *DB) FlowRunList(workflow *string) ([]FlowRun, error) {
	sqlText := "SELECT id,workflow,status,reason,dry,data,started_at,updated_at " +
		"FROM flow_runs ORDER BY id"
	var args []any
	if workflow != nil {
		sqlText = "SELECT id,workflow,status,reason,dry,data,started_at,updated_at " +
			"FROM flow_runs WHERE workflow=? ORDER BY id"
		args = append(args, *workflow)
	}
	rows, err := db.SQL.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlowRun
	for rows.Next() {
		var run FlowRun
		var reason sql.NullString
		var dry int64
		var data sql.NullString
		var startedAt, updatedAt sql.NullInt64
		if err := rows.Scan(&run.ID, &run.Workflow, &run.Status, &reason, &dry,
			&data, &startedAt, &updatedAt); err != nil {
			return nil, err
		}
		run.Reason = reason.String
		run.StartedAt = nullIntValue(startedAt)
		run.UpdatedAt = nullIntValue(updatedAt)
		if object, ok := flowParse(data, jsonv.New()).(*jsonv.Object); ok {
			run.Data = object
		} else {
			run.Data = jsonv.New()
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// FlowRunLoad liefert einen Lauf mit seinen Daten als Objekt; `false` heißt,
// der Lauf existiert nicht.
func (db *DB) FlowRunLoad(runID int64) (*FlowRun, bool, error) {
	var run FlowRun
	var reason sql.NullString
	var dry int64
	var data sql.NullString
	var startedAt, updatedAt sql.NullInt64
	err := db.SQL.QueryRow(
		"SELECT id,workflow,status,reason,dry,data,started_at,updated_at "+
			"FROM flow_runs WHERE id=?", runID).
		Scan(&run.ID, &run.Workflow, &run.Status, &reason, &dry, &data,
			&startedAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	run.Reason = reason.String
	run.StartedAt = nullIntValue(startedAt)
	run.UpdatedAt = nullIntValue(updatedAt)
	if object, ok := flowParse(data, jsonv.New()).(*jsonv.Object); ok {
		run.Data = object
	} else {
		run.Data = jsonv.New()
	}
	return &run, true, nil
}

// FlowRunNew legt einen Lauf mit Status `running` und leerer Ursache an und
// liefert seine ID.
func (db *DB) FlowRunNew(tx *Tx, workflow string, data *jsonv.Object, dry bool, at int64) (int64, error) {
	encoded, err := jsonv.MarshalCompact(data)
	if err != nil {
		return 0, err
	}
	dryValue := int64(0)
	if dry {
		dryValue = 1
	}
	result, err := tx.Exec(
		"INSERT INTO flow_runs(workflow,status,reason,dry,data,started_at,updated_at) "+
			"VALUES (?,?,?,?,?,?,?)",
		workflow, "running", "", dryValue, string(encoded), at, at)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// FlowRunSave schreibt Daten, Status und Ursache des Laufs samt `updated_at`.
func (db *DB) FlowRunSave(tx *Tx, run *FlowRun) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	encoded, err := jsonv.MarshalCompact(run.Data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"UPDATE flow_runs SET data=?, status=?, reason=?, updated_at=? WHERE id=?",
		string(encoded), run.Status, run.Reason, at, run.ID)
	return err
}

// FlowStepAdd hängt einen Schritt an der nächsten freien Position an, legt
// `data` als JSON ab und liefert die Position.
func (db *DB) FlowStepAdd(tx *Tx, runID int64, node, kind, status string, data any) (int64, error) {
	var next int64
	if err := tx.QueryRow(
		"SELECT COALESCE(MAX(position),-1)+1 FROM flow_steps WHERE run=?",
		runID).Scan(&next); err != nil {
		return 0, err
	}
	at, err := clock.NowMS()
	if err != nil {
		return 0, err
	}
	encoded, err := jsonv.MarshalCompact(data)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(
		"INSERT INTO flow_steps(run,position,node,kind,status,data,at) "+
			"VALUES (?,?,?,?,?,?,?)",
		runID, next, node, kind, status, string(encoded), at)
	if err != nil {
		return 0, err
	}
	return next, nil
}

// MetaSetTx schreibt einen `meta`-Wert ohne Revisionszählung: Workflow-Marken
// zählen `meta.rev` nicht hoch.
func (db *DB) MetaSetTx(tx *Tx, key, value string) error {
	_, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

// MetaDeleteTx löscht einen `meta`-Wert ohne Revisionszählung.
func (db *DB) MetaDeleteTx(tx *Tx, key string) error {
	_, err := tx.Exec("DELETE FROM meta WHERE key=?", key)
	return err
}

// AppendEventAt fügt ein Ereignis mit vorgegebenem Zeitpunkt ein; die
// Vorschau braucht feste Zeitstempel für ihre Demo-Ereignisse.
func (db *DB) AppendEventAt(tx *Tx, at int64, kind, ticket, actor, target, text, reason string) error {
	if !EventKinds[kind] {
		return errors.New("unbekanntes Ereignis: " + kind)
	}
	return insertEvent(tx, at, kind, ticket, actor, target, text, reason)
}

// EventRowsForTicket liefert nur Ereignisse dieses Tickets, optional einer
// Art.
func (db *DB) EventRowsForTicket(tid string, kind *string) ([]Event, error) {
	id, err := NormalizeID(tid)
	if err != nil {
		return nil, err
	}
	if kind == nil {
		return db.queryEvents(
			"SELECT at,kind,ticket,actor,target,text,reason FROM events "+
				"WHERE ticket=? ORDER BY id", id)
	}
	return db.queryEvents(
		"SELECT at,kind,ticket,actor,target,text,reason FROM events "+
			"WHERE ticket=? AND kind=? ORDER BY id", id, *kind)
}

// AllTicketIDs liefert alle IDs nach Nummer.
func (db *DB) AllTicketIDs() ([]string, error) {
	rows, err := db.SQL.Query("SELECT id FROM tickets ORDER BY number")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// intOr liest Ganzzahltext und ignoriert Unterstriche; unlesbarer Text
// liefert den Vorgabewert.
func intOr(text string, fallback int64) int64 {
	cleaned := make([]byte, 0, len(text))
	for _, char := range []byte(text) {
		if char == '_' {
			continue
		}
		cleaned = append(cleaned, char)
	}
	value, err := strconv.ParseInt(string(cleaned), 10, 64)
	if err != nil {
		return fallback
	}
	return value
}
