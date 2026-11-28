// Schreibzugriffe auf Tickets: dieselben Anweisungen wie store._write_ticket
// und store.next_id in der Python-CLI. Die Kostenaufstellung und die
// Lesemodelle bleiben beim Aufrufer, weil sie von fablib.costs und
// fablib.index abhängen; hier steht nur die reine Ablage.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
)

// ticketUpsert entspricht store._TICKET_UPSERT.
const ticketUpsert = `INSERT INTO tickets (
    id, number, data, title, status, parent, assignee, repo, branch, worktree,
    updated_at, created_at, waiting_mensch, stall_rule, stall_attention,
    stall_since, stall_reason, stall_agent
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
    number=excluded.number, data=excluded.data, title=excluded.title,
    status=excluded.status, parent=excluded.parent, assignee=excluded.assignee,
    repo=excluded.repo, branch=excluded.branch, worktree=excluded.worktree,
    updated_at=excluded.updated_at, created_at=excluded.created_at,
    waiting_mensch=excluded.waiting_mensch, stall_rule=excluded.stall_rule,
    stall_attention=excluded.stall_attention, stall_since=excluded.stall_since,
    stall_reason=excluded.stall_reason, stall_agent=excluded.stall_agent`

// WriteTicket entspricht store._write_ticket: die Zeile, ihre Kommentare,
// Sessions und Anhänge ersetzen. `tid` muss normalizeID-passiert sein.
func WriteTicket(tx *Tx, tid string, ticket *pyjson.Object) error {
	values, err := ticketRowValues(tid, ticket)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ticketUpsert, values...); err != nil {
		return err
	}
	if err := writeTicketComments(tx, tid, ticket); err != nil {
		return err
	}
	if err := writeTicketSessions(tx, tid, ticket); err != nil {
		return err
	}
	return writeTicketAttachments(tx, tid, ticket)
}

// ticketRowValues entspricht store._row_values.
func ticketRowValues(tid string, ticket *pyjson.Object) ([]any, error) {
	number, err := ticketNumber(tid)
	if err != nil {
		return nil, err
	}
	stall, _ := ticket.Get("stall")
	stallObject := asTicketObject(stall)
	waitingMensch, err := ticketWaitingMensch(ticket)
	if err != nil {
		return nil, err
	}
	data := pyjson.New()
	for _, key := range ticket.Keys() {
		switch key {
		case "comments", "sessions", "attachments":
			continue
		}
		value, _ := ticket.Get(key)
		data.Set(key, value)
	}
	encoded, err := pyjson.MarshalCompact(data)
	if err != nil {
		return nil, err
	}
	row := []any{tid, number, string(encoded)}
	for _, key := range []string{
		"title", "status", "parent", "assignee", "repo", "branch", "worktree",
		"updated_at", "created_at",
	} {
		value, _ := ticket.Get(key)
		bound, err := ticketBind(value)
		if err != nil {
			return nil, err
		}
		row = append(row, bound)
	}
	row = append(row, waitingMensch)
	stallRule, err := ticketBind(fieldOrNil(stallObject, "rule"))
	if err != nil {
		return nil, err
	}
	stallAttention := ticketTruthy(fieldOrNil(stallObject, "attention"))
	stallSince, err := ticketBind(fieldOrNil(stallObject, "since"))
	if err != nil {
		return nil, err
	}
	stallReason, err := ticketBind(fieldOrNil(stallObject, "reason"))
	if err != nil {
		return nil, err
	}
	stallAgent, err := ticketBind(fieldOrNil(stallObject, "agent"))
	if err != nil {
		return nil, err
	}
	row = append(row, stallRule, boolInt(stallAttention), stallSince, stallReason, stallAgent)
	return row, nil
}

// ticketNumber entspricht store._number_of für eine normalisierte ID.
func ticketNumber(tid string) (int64, error) {
	digits := strings.TrimPrefix(tid, "T-")
	number, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, ErrDelegate
	}
	return number, nil
}

// ticketWaitingMensch entspricht `1 if "mensch" in waiting else 0`.
func ticketWaitingMensch(ticket *pyjson.Object) (int, error) {
	waiting, _ := ticket.Get("waiting")
	if !ticketTruthy(waiting) {
		return 0, nil
	}
	switch typed := waiting.(type) {
	case pyjson.Array:
		for _, item := range typed {
			if text, ok := item.(string); ok && text == "mensch" {
				return 1, nil
			}
		}
		return 0, nil
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && text == "mensch" {
				return 1, nil
			}
		}
		return 0, nil
	case string:
		if strings.Contains(typed, "mensch") {
			return 1, nil
		}
		return 0, nil
	case *pyjson.Object:
		if typed.Has("mensch") {
			return 1, nil
		}
		return 0, nil
	}
	return 0, ErrDelegate
}

// writeTicketComments entspricht dem Kommentarteil von _write_ticket samt
// _iter_comments: gespeicherte Nummern bleiben, fehlende bekommen die
// Position.
func writeTicketComments(tx *Tx, tid string, ticket *pyjson.Object) error {
	if _, err := tx.Exec("DELETE FROM comments WHERE ticket=?", tid); err != nil {
		return err
	}
	raw, _ := ticket.Get("comments")
	items := ticketArray(raw)
	used := map[int64]bool{}
	for position, value := range items {
		comment := asTicketObject(value)
		if comment == nil {
			continue
		}
		index := int64(position + 1)
		number := index
		stored, _ := comment.Get("n")
		if candidate, ok := stored.(int64); ok && candidate >= 1 && !used[candidate] {
			number = candidate
		} else {
			for used[number] {
				number++
			}
		}
		used[number] = true
		at, err := ticketBind(fieldOrNil(comment, "at"))
		if err != nil {
			return err
		}
		author, err := ticketBind(fieldOrNil(comment, "author"))
		if err != nil {
			return err
		}
		text, err := ticketBind(fieldOrNil(comment, "text"))
		if err != nil {
			return err
		}
		var mentions any = pyjson.Array{}
		if value, _ := comment.Get("mentions"); ticketTruthy(value) {
			mentions = value
		}
		mentionsText, err := pyjson.MarshalCompact(mentions)
		if err != nil {
			return err
		}
		dataText, err := pyjson.MarshalCompact(comment)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO comments(ticket,n,at,author,text,mentions,data) "+
				"VALUES (?,?,?,?,?,?,?)",
			tid, number, at, author, text, string(mentionsText), string(dataText)); err != nil {
			return err
		}
	}
	return nil
}

// writeTicketSessions entspricht dem Sessionteil von _write_ticket.
func writeTicketSessions(tx *Tx, tid string, ticket *pyjson.Object) error {
	if _, err := tx.Exec("DELETE FROM sessions WHERE ticket=?", tid); err != nil {
		return err
	}
	raw, _ := ticket.Get("sessions")
	for position, value := range ticketArray(raw) {
		session := asTicketObject(value)
		if session == nil {
			continue
		}
		data, err := pyjson.MarshalCompact(session)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO sessions(ticket,position,data) VALUES (?,?,?)",
			tid, int64(position+1), string(data)); err != nil {
			return err
		}
	}
	return nil
}

// attachmentBlob ist eine vorhandene Anhangszeile mit ihren Bytes.
type attachmentBlob struct {
	name string
	data []byte
	mime sql.NullString
}

// writeTicketAttachments entspricht dem Anhangteil von _write_ticket: die
// Bytes und der MIME-Typ einer vorhandenen Zeile bleiben erhalten.
func writeTicketAttachments(tx *Tx, tid string, ticket *pyjson.Object) error {
	existing := attachmentStore{byName: map[string]attachmentBlob{}}
	stored, err := tx.db.SQL.Query(
		"SELECT name,data,mime FROM attachments WHERE ticket=?", tid)
	if err != nil {
		return err
	}
	for stored.Next() {
		var name sql.NullString
		var data []byte
		var mime sql.NullString
		if err := stored.Scan(&name, &data, &mime); err != nil {
			stored.Close()
			return err
		}
		blob := attachmentBlob{name: name.String, data: data, mime: mime}
		if name.Valid {
			existing.byName[name.String] = blob
		} else {
			existing.null, existing.hasNull = blob, true
		}
	}
	stored.Close()
	if err := stored.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM attachments WHERE ticket=?", tid); err != nil {
		return err
	}
	raw, _ := ticket.Get("attachments")
	for position, value := range ticketArray(raw) {
		item := asTicketObject(value)
		if item == nil {
			continue
		}
		index := int64(position + 1)
		nameValue, _ := item.Get("name")
		previous, hasPrevious := attachmentMatch(existing, nameValue)
		storedPosition, _ := item.Get("position")
		number := index
		if ticketTruthy(storedPosition) {
			converted, err := ticketInt(storedPosition)
			if err != nil {
				return err
			}
			number = converted
		}
		at, err := ticketBind(fieldOrNil(item, "at"))
		if err != nil {
			return err
		}
		name, err := ticketBind(nameValue)
		if err != nil {
			return err
		}
		display := ticketStr(nameValue)
		if display == "" {
			display = "anhang"
		}
		path := AttachmentCacheRelPath(tid, number, display)
		var data any
		var mime any
		if hasPrevious {
			if previous.data != nil {
				data = previous.data
			}
			if previous.mime.Valid {
				mime = previous.mime.String
			}
		}
		if _, err := tx.Exec(
			"INSERT INTO attachments(ticket,position,name,path,at,data,mime) "+
				"VALUES (?,?,?,?,?,?,?)",
			tid, number, name, path, at, data, mime); err != nil {
			return err
		}
	}
	return nil
}

// attachmentStore sind die vorhandenen Anhänge nach Name, mit einem Platz
// für eine Zeile ohne Namen (Pythons Schlüssel None).
type attachmentStore struct {
	byName  map[string]attachmentBlob
	null    attachmentBlob
	hasNull bool
}

// attachmentMatch entspricht dem Nachschlagen über `existing.get(name)`.
func attachmentMatch(existing attachmentStore, value any) (attachmentBlob, bool) {
	if value == nil {
		return existing.null, existing.hasNull
	}
	text, ok := value.(string)
	if !ok {
		return attachmentBlob{}, false
	}
	blob, found := existing.byName[text]
	return blob, found
}

// AttachmentCacheRelPath entspricht store.attachment_cache_rel.
func AttachmentCacheRelPath(tid string, position int64, name string) string {
	return "data/fabric/cache/attachments/" + tid + "/" +
		strconv.FormatInt(position, 10) + "-" + name
}

// NextTicketID entspricht store.next_id: Zähler lesen, fortschreiben und die
// nächste ID liefern.
func (db *DB) NextTicketID(tx *Tx) (string, error) {
	var raw any
	err := tx.QueryRow("SELECT value FROM counter WHERE id=1").Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.Exec(
			"INSERT INTO counter(id,value) VALUES (1,?)", int64(2)); err != nil {
			return "", err
		}
		return "T-1", nil
	case err != nil:
		return "", err
	}
	value, err := ticketInt(raw)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec("UPDATE counter SET value=? WHERE id=1", value+1); err != nil {
		return "", err
	}
	if value < 1 {
		return "", UserError{fmt.Sprintf(
			"counter enthält keine gültige Nummer: %s",
			filepath.Join(db.Home, "fabric.db"))}
	}
	return fmt.Sprintf("T-%d", value), nil
}

// AttachmentBlobRow ist eine Anhangszeile für das Lesemodell.
type AttachmentBlobRow struct {
	Position int64
	Name     sql.NullString
	At       sql.NullInt64
	Mime     sql.NullString
	Data     []byte
}

// AttachmentBlobRows entspricht store.attachment_rows ohne Pfadbildung.
func (db *DB) AttachmentBlobRows(tid string) ([]AttachmentBlobRow, error) {
	rows, err := db.SQL.Query(
		"SELECT position,name,at,mime,data FROM attachments "+
			"WHERE ticket=? ORDER BY position", tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttachmentBlobRow
	for rows.Next() {
		var row AttachmentBlobRow
		if err := rows.Scan(&row.Position, &row.Name, &row.At, &row.Mime, &row.Data); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AttachmentByData entspricht dem Doppel-Nachweis aus attachment_add.
func (db *DB) AttachmentByData(tx *Tx, tid string, data []byte) (int64, string, bool, error) {
	var position int64
	var name sql.NullString
	err := tx.QueryRow(
		"SELECT position,name FROM attachments WHERE ticket=? AND data=?",
		tid, data).Scan(&position, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return position, name.String, true, nil
}

// AttachmentNameUsed entspricht dem Namensvergleich aus _unique_name.
func (db *DB) AttachmentNameUsed(tx *Tx, tid, name string) (bool, error) {
	var one int
	err := tx.QueryRow(
		"SELECT 1 FROM attachments WHERE ticket=? AND name=?", tid, name).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// NextAttachmentPosition entspricht `COALESCE(MAX(position),0)+1`.
func (db *DB) NextAttachmentPosition(tx *Tx, tid string) (int64, error) {
	var next int64
	if err := tx.QueryRow(
		"SELECT COALESCE(MAX(position),0)+1 FROM attachments WHERE ticket=?",
		tid).Scan(&next); err != nil {
		return 0, err
	}
	return next, nil
}

// InsertAttachment entspricht der Einfügung aus attachment_add.
func (db *DB) InsertAttachment(tx *Tx, tid string, position int64, name, path string, at int64, data []byte, mime string) error {
	_, err := tx.Exec(
		"INSERT INTO attachments(ticket,position,name,path,at,data,mime) "+
			"VALUES (?,?,?,?,?,?,?)",
		tid, position, name, path, at, data, mime)
	return err
}

// ticketBind bildet einen Python-Wert auf einen SQLite-Parameter ab. Objekte
// und Listen kann sqlite3 nicht binden; diese Aufrufe übernimmt die
// Python-CLI samt ihrer Meldung.
func ticketBind(value any) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		return typed, nil
	case int:
		return int64(typed), nil
	case int64:
		return typed, nil
	case float64:
		return typed, nil
	case bool:
		if typed {
			return int64(1), nil
		}
		return int64(0), nil
	case pyjson.RawNumber:
		number, err := strconv.ParseFloat(string(typed), 64)
		if err != nil {
			return nil, ErrDelegate
		}
		return number, nil
	}
	return nil, ErrDelegate
}

// ticketInt entspricht Pythons int(): Zahlen werden geschnitten, Text wird
// gelesen; alles andere gehört der Python-CLI.
func ticketInt(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case float64:
		return int64(typed), nil
	case bool:
		if typed {
			return 1, nil
		}
		return 0, nil
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, ErrDelegate
		}
		return number, nil
	}
	return 0, ErrDelegate
}

// ticketStr entspricht str() für die Pfadbildung; Objekte und Listen würden
// in Python-Syntax erscheinen und gehören der Python-CLI.
func ticketStr(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return pyjson.Float(typed)
	case bool:
		if typed {
			return "True"
		}
		return "False"
	}
	return ""
}

// ticketTruthy entspricht Pythons Wahrheitswert.
func ticketTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int64:
		return typed != 0
	case int:
		return typed != 0
	case float64:
		return typed != 0
	case pyjson.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *pyjson.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

// asTicketObject liefert einen Wert als Objekt; alles andere ist keines.
func asTicketObject(value any) *pyjson.Object {
	if object, ok := value.(*pyjson.Object); ok {
		return object
	}
	return nil
}

// ticketArray entspricht `value or []`: nur echte Listen zählen.
func ticketArray(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

// fieldOrNil entspricht `obj.get(key)`; ein fehlendes Objekt hat keine Felder.
func fieldOrNil(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// boolInt entspricht `1 if value else 0`.
func boolInt(flag bool) int {
	if flag {
		return 1
	}
	return 0
}
