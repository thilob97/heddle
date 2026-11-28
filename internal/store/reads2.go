// Weitere Lesezugriffe für die Phase-1-Befehle: Workflow-Definitionen und
// -Läufe, alle Ereignisse und die Anhänge eines Tickets. Geschrieben wird
// hier nichts.
package store

import (
	"database/sql"
	"path/filepath"
	"strconv"

	"github.com/thilob97/heddle/internal/pyjson"
)

// flowParse entspricht store._flow_parse: JSON lesen, bei Fehler den Vorgabewert.
func flowParse(raw sql.NullString, fallback any) any {
	if !raw.Valid {
		return fallback
	}
	value, err := pyjson.Parse([]byte(raw.String))
	if err != nil {
		return fallback
	}
	return value
}

// FlowDefinitions entspricht store.flow_definitions: jede Definition mit
// `name` und `updated_at` ergänzt; kein Objekt, keine Zeile.
func (db *DB) FlowDefinitions() ([]*pyjson.Object, error) {
	rows, err := db.SQL.Query("SELECT name,data,updated_at FROM workflows ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pyjson.Object
	for rows.Next() {
		var name string
		var data sql.NullString
		var updatedAt sql.NullInt64
		if err := rows.Scan(&name, &data, &updatedAt); err != nil {
			return nil, err
		}
		object, ok := flowParse(data, nil).(*pyjson.Object)
		if !ok {
			continue
		}
		object.Set("name", name)
		object.Set("updated_at", nullIntValue(updatedAt))
		out = append(out, object)
	}
	return out, rows.Err()
}

// FlowStep ist ein Schritt eines Workflow-Laufs.
type FlowStep struct {
	Run      int64
	Position int64
	Node     string
	Kind     string
	Status   string
	Data     any
	At       any
}

// FlowRun ist ein Workflow-Lauf mit seinen Schritten.
type FlowRun struct {
	ID        int64
	Workflow  string
	Status    string
	Reason    string
	Data      *pyjson.Object
	StartedAt any
	UpdatedAt any
	Steps     []FlowStep
}

// FlowRuns entspricht store.flow_run_list samt flow_steps, nach ID sortiert.
func (db *DB) FlowRuns(workflow *string) ([]FlowRun, error) {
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
	var out []FlowRun
	for rows.Next() {
		var run FlowRun
		var reason sql.NullString
		var dry int64
		var data sql.NullString
		var startedAt, updatedAt sql.NullInt64
		if err := rows.Scan(&run.ID, &run.Workflow, &run.Status, &reason, &dry,
			&data, &startedAt, &updatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		run.Reason = reason.String
		run.StartedAt = nullIntValue(startedAt)
		run.UpdatedAt = nullIntValue(updatedAt)
		if object, ok := flowParse(data, nil).(*pyjson.Object); ok {
			run.Data = object
		} else {
			run.Data = pyjson.New()
		}
		out = append(out, run)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Die Schritte erst nach dem Schließen lesen: Unter der Schreibsperre
	// teilt sich alles eine Verbindung, ein zweites Query in der Schleife
	// würde sich selbst blockieren.
	for index := range out {
		steps, err := db.FlowSteps(out[index].ID)
		if err != nil {
			return nil, err
		}
		out[index].Steps = steps
	}
	return out, nil
}

// FlowSteps entspricht store.flow_steps, nach Position sortiert.
func (db *DB) FlowSteps(runID int64) ([]FlowStep, error) {
	rows, err := db.SQL.Query(
		"SELECT run,position,node,kind,status,data,at FROM flow_steps "+
			"WHERE run=? ORDER BY position", runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlowStep
	for rows.Next() {
		var step FlowStep
		var node, kind, status, data sql.NullString
		var at sql.NullInt64
		if err := rows.Scan(&step.Run, &step.Position, &node, &kind, &status, &data, &at); err != nil {
			return nil, err
		}
		step.Node = node.String
		step.Kind = kind.String
		step.Status = status.String
		step.Data = flowParse(data, pyjson.New())
		step.At = nullIntValue(at)
		out = append(out, step)
	}
	return out, rows.Err()
}

// TicketRepo ist ein Ticket, soweit `repos` und `report` es brauchen.
type TicketRepo struct {
	ID     string
	Status string
	Repo   string
}

// TicketRepos liefert alle Tickets nach Nummer mit Status und Repo.
func (db *DB) TicketRepos() ([]TicketRepo, error) {
	rows, err := db.SQL.Query(
		"SELECT id, COALESCE(status,''), COALESCE(repo,'') FROM tickets ORDER BY number")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TicketRepo
	for rows.Next() {
		var ticket TicketRepo
		if err := rows.Scan(&ticket.ID, &ticket.Status, &ticket.Repo); err != nil {
			return nil, err
		}
		out = append(out, ticket)
	}
	return out, rows.Err()
}

// EventRows entspricht store.event_rows ohne Grenze, nach ID sortiert.
func (db *DB) EventRows() ([]Event, error) {
	return db.queryEvents("SELECT at,kind,ticket,actor,target,text,reason FROM events ORDER BY id")
}

// AttachmentModel ist ein Anhang im Lesemodell, wie store.attachment_models
// ihn liefert. HasData unterscheidet Anhänge, deren Bytes im Cache liegen
// (die Python-CLI schreibt ihn beim Lesen), von Altzeilen ohne Bytes.
type AttachmentModel struct {
	Position int64
	Name     string
	Path     string
	At       sql.NullInt64
	HasData  bool
}

// AttachmentModels entspricht store.attachment_models ohne das Schreiben des
// Caches: der relative Pfad wird genauso gebildet.
func (db *DB) AttachmentModels(rawID string) ([]AttachmentModel, error) {
	tid, err := NormalizeID(rawID)
	if err != nil {
		return nil, err
	}
	rows, err := db.SQL.Query(
		"SELECT position,name,path,at,data FROM attachments "+
			"WHERE ticket=? ORDER BY position", tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttachmentModel
	for rows.Next() {
		var position int64
		var name, path sql.NullString
		var at sql.NullInt64
		var data []byte
		if err := rows.Scan(&position, &name, &path, &at, &data); err != nil {
			return nil, err
		}
		out = append(out, AttachmentModel{
			Position: position,
			Name:     name.String,
			Path:     db.AttachmentCacheRel(tid, position, name.String),
			At:       at,
			HasData:  data != nil,
		})
	}
	return out, rows.Err()
}

// AttachmentCacheRel entspricht store.attachment_cache_rel.
func (db *DB) AttachmentCacheRel(tid string, position int64, name string) string {
	return "data/fabric/cache/attachments/" + tid + "/" +
		strconv.FormatInt(position, 10) + "-" + name
}

// nullIntValue entspricht `wert` einer Spalte, die NULL sein darf.
func nullIntValue(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

// AttachmentCacheAbs entspricht store.attachment_cache_abs.
func (db *DB) AttachmentCacheAbs(tid string, position int64, name string) string {
	return filepath.Join(db.Home, "cache", "attachments", tid,
		strconv.FormatInt(position, 10)+"-"+name)
}
