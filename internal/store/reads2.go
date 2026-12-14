// Weitere Lesezugriffe für die Phase-1-Befehle: Workflow-Definitionen und
// -Läufe, alle Ereignisse und die Anhänge eines Tickets. Geschrieben wird
// hier nichts.
package store

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
)

// flowParse liest JSON und liefert bei Fehlern den Vorgabewert.
func flowParse(raw sql.NullString, fallback any) any {
	if !raw.Valid {
		return fallback
	}
	value, err := jsonv.Parse([]byte(raw.String))
	if err != nil {
		return fallback
	}
	return value
}

// FlowDefinitions liefert jede Definition mit `name` und `updated_at`; kein
// Objekt, keine Zeile.
func (db *DB) FlowDefinitions() ([]*jsonv.Object, error) {
	rows, err := db.SQL.Query("SELECT name,data,updated_at FROM workflows ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*jsonv.Object
	for rows.Next() {
		var name string
		var data sql.NullString
		var updatedAt sql.NullInt64
		if err := rows.Scan(&name, &data, &updatedAt); err != nil {
			return nil, err
		}
		object, ok := flowParse(data, nil).(*jsonv.Object)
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
	Data      *jsonv.Object
	StartedAt any
	UpdatedAt any
	Steps     []FlowStep
}

// FlowRuns liefert die Läufe samt ihren Schritten, nach ID sortiert.
func (db *DB) FlowRuns(workflow *string) ([]FlowRun, error) {
	out, err := db.FlowRunList(workflow)
	if err != nil {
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

// FlowSteps liefert die Schritte eines Laufs, nach Position sortiert.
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
		step.Data = flowParse(data, jsonv.New())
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

// EventRows liefert alle Ereignisse ohne Grenze, nach ID sortiert.
func (db *DB) EventRows() ([]Event, error) {
	return db.queryEvents("SELECT at,kind,ticket,actor,target,text,reason FROM events ORDER BY id")
}

// AttachmentModel ist ein Anhang im Lesemodell. HasData unterscheidet
// Anhänge, deren Bytes im Cache liegen, von Altzeilen ohne Bytes.
type AttachmentModel struct {
	Position int64
	Name     string
	Path     string
	At       sql.NullInt64
	HasData  bool
}

// AttachmentModels liefert die Anhänge eines Tickets ohne Cache-Schreiben;
// der relative Pfad wird genauso gebildet.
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
			Path:     db.AttachmentCachePath(tid, position, name.String),
			At:       at,
			HasData:  data != nil,
		})
	}
	return out, rows.Err()
}

// RequireCriteriaSetting ist der Roster-Schlüssel, der festgelegte
// Abnahmekriterien vor `dispatch` verlangt (Standard: an).
const RequireCriteriaSetting = "require_criteria"

// RequireCriteria meldet, ob `dispatch` festgelegte Abnahmekriterien
// verlangt. Nur ein ausdrückliches `false` im Roster schaltet es ab.
func (db *DB) RequireCriteria() bool {
	raw, found, err := db.ConfigGet(RosterKey)
	if err != nil || !found {
		return true
	}
	parsed, err := jsonv.Parse([]byte(raw))
	if err != nil {
		return true
	}
	object, ok := parsed.(*jsonv.Object)
	if !ok {
		return true
	}
	value, ok := object.Get(RequireCriteriaSetting)
	if !ok {
		return true
	}
	flag, isBool := value.(bool)
	return !isBool || flag
}

// AttachmentCacheSetting ist der Roster-Schlüssel des Anhang-Cache-Ordners.
const AttachmentCacheSetting = "attachment_cache"

// AttachmentCacheRoot ist der tatsächliche Cache-Ordner: die Einstellung
// `attachment_cache` (absolut, `~` erlaubt) oder
// `$HEDDLE_HOME/cache/attachments`.
func (db *DB) AttachmentCacheRoot() string {
	raw, found, err := db.ConfigGet(RosterKey)
	if err == nil && found {
		if parsed, parseErr := jsonv.Parse([]byte(raw)); parseErr == nil {
			if object, ok := parsed.(*jsonv.Object); ok {
				if value, ok := object.Get(AttachmentCacheSetting); ok {
					if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
						return expand(strings.TrimSpace(text))
					}
				}
			}
		}
	}
	return filepath.Join(db.Home, "cache", "attachments")
}

// AttachmentCachePath ist der absolute Pfad der Cache-Datei unter dem
// eingestellten Cache-Ordner.
func (db *DB) AttachmentCachePath(tid string, position int64, name string) string {
	return filepath.Join(db.AttachmentCacheRoot(), tid,
		strconv.FormatInt(position, 10)+"-"+name)
}

// nullIntValue entspricht `wert` einer Spalte, die NULL sein darf.
func nullIntValue(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

// AttachmentCacheAbs ist der alte Name für denselben absoluten Pfad.
func (db *DB) AttachmentCacheAbs(tid string, position int64, name string) string {
	return db.AttachmentCachePath(tid, position, name)
}
