// Ticket-Lesen aus der SQLite-Ablage: eine Zeile plus Kommentare, Sessions
// und Anhänge – dieselben Teile, die fablib.store.load zusammensetzt.
package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
)

// UserError ist ein erwarteter Bedienfehler; die CLI meldet den Text wie
// `heddle` als „Fehler: …“ und endet mit Exit-Code 1.
type UserError struct{ Msg string }

func (e UserError) Error() string { return e.Msg }

var idRE = regexp.MustCompile(`^[Tt]-(\d+)$`)

// NormalizeID entspricht store.normalize_id: `T-007` wird `T-7`.
func NormalizeID(raw string) (string, error) {
	match := idRE.FindStringSubmatch(strings.TrimSpace(raw))
	if match == nil {
		return "", UserError{fmt.Sprintf("Ungültige Ticket-ID: %s (erwartet T-1)", pyjson.Repr(raw))}
	}
	number, err := strconv.Atoi(match[1])
	if err != nil {
		return "", UserError{fmt.Sprintf("Ungültige Ticket-ID: %s (erwartet T-1)", pyjson.Repr(raw))}
	}
	return fmt.Sprintf("T-%d", number), nil
}

// CommentRow ist eine Zeile der Tabelle comments.
type CommentRow struct {
	N        int64
	At       sql.NullInt64
	Author   sql.NullString
	Text     sql.NullString
	Mentions sql.NullString
	Data     sql.NullString
}

// AttachmentRow ist eine Zeile der Tabelle attachments.
type AttachmentRow struct {
	Name sql.NullString
	Path sql.NullString
	At   sql.NullInt64
}

// TicketData ist ein Ticket mit seinem Verlauf; die JSON-Texte bleiben roh,
// damit die Reihenfolge der Felder erhalten bleibt.
type TicketData struct {
	ID          string
	Data        string
	Comments    []CommentRow
	Sessions    []string
	Attachments []AttachmentRow
}

// Event ist eine Zeile der Tabelle events.
type Event struct {
	At     sql.NullInt64
	Kind   sql.NullString
	Ticket sql.NullString
	Actor  sql.NullString
	Target sql.NullString
	Text   sql.NullString
	Reason sql.NullString
}

// TicketData lädt ein Ticket wie store.load; `T-99` und Unsinn sind
// UserErrors.
func (db *DB) TicketData(rawID string) (*TicketData, error) {
	id, err := NormalizeID(rawID)
	if err != nil {
		return nil, err
	}
	ticket, err := db.ticketDataByID(id)
	if err != nil {
		return nil, err
	}
	if ticket == nil {
		return nil, UserError{fmt.Sprintf("Ticket %s gibt es nicht", id)}
	}
	return ticket, nil
}

// AllTicketData lädt alle Tickets nach Nummer.
func (db *DB) AllTicketData() ([]*TicketData, error) {
	rows, err := db.SQL.Query("SELECT id FROM tickets ORDER BY number")
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]*TicketData, 0, len(ids))
	for _, id := range ids {
		ticket, err := db.ticketDataByID(id)
		if err != nil {
			return nil, err
		}
		if ticket != nil {
			out = append(out, ticket)
		}
	}
	return out, nil
}

func (db *DB) ticketsWhere(where string) ([]*TicketData, error) {
	rows, err := db.SQL.Query("SELECT id FROM tickets WHERE " + where + " ORDER BY number")
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]*TicketData, 0, len(ids))
	for _, id := range ids {
		ticket, err := db.ticketDataByID(id)
		if err != nil {
			return nil, err
		}
		if ticket != nil {
			out = append(out, ticket)
		}
	}
	return out, nil
}

// StalledTickets entspricht store.stalled_tickets.
func (db *DB) StalledTickets() ([]*TicketData, error) {
	return db.ticketsWhere("status IN ('todo','doing') AND stall_attention=1 AND stall_since IS NOT NULL")
}

// QuestionTickets entspricht store.question_tickets.
func (db *DB) QuestionTickets() ([]*TicketData, error) {
	return db.ticketsWhere("status NOT IN ('done','dropped','review') AND waiting_mensch=1")
}

// ReviewTickets entspricht store.review_tickets.
func (db *DB) ReviewTickets() ([]*TicketData, error) {
	return db.ticketsWhere("status='review'")
}

func (db *DB) ticketDataByID(id string) (*TicketData, error) {
	var data sql.NullString
	err := db.SQL.QueryRow("SELECT data FROM tickets WHERE id=?", id).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ticket := &TicketData{ID: id, Data: data.String}
	comments, err := db.SQL.Query(
		"SELECT n,at,author,text,mentions,data FROM comments WHERE ticket=? ORDER BY n", id)
	if err != nil {
		return nil, err
	}
	for comments.Next() {
		var row CommentRow
		if err := comments.Scan(&row.N, &row.At, &row.Author, &row.Text, &row.Mentions, &row.Data); err != nil {
			comments.Close()
			return nil, err
		}
		ticket.Comments = append(ticket.Comments, row)
	}
	comments.Close()
	if err := comments.Err(); err != nil {
		return nil, err
	}
	sessions, err := db.SQL.Query("SELECT data FROM sessions WHERE ticket=? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	for sessions.Next() {
		var raw sql.NullString
		if err := sessions.Scan(&raw); err != nil {
			sessions.Close()
			return nil, err
		}
		ticket.Sessions = append(ticket.Sessions, raw.String)
	}
	sessions.Close()
	if err := sessions.Err(); err != nil {
		return nil, err
	}
	attachments, err := db.SQL.Query(
		"SELECT name,path,at FROM attachments WHERE ticket=? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	for attachments.Next() {
		var row AttachmentRow
		if err := attachments.Scan(&row.Name, &row.Path, &row.At); err != nil {
			attachments.Close()
			return nil, err
		}
		ticket.Attachments = append(ticket.Attachments, row)
	}
	attachments.Close()
	if err := attachments.Err(); err != nil {
		return nil, err
	}
	return ticket, nil
}

// EventRowsFor entspricht store.event_rows_for: Ereignisse des Tickets,
// Zeilen ohne Ticket-ID gelten mit.
func (db *DB) EventRowsFor(ticketID string) ([]Event, error) {
	id, err := NormalizeID(ticketID)
	if err != nil {
		return nil, err
	}
	return db.queryEvents(
		"SELECT at,kind,ticket,actor,target,text,reason FROM events WHERE ticket=? OR ticket='' ORDER BY id",
		id)
}

// AttentionEventRows entspricht store.attention_event_rows: je Ticket nur
// die letzte Ereigniszeile, wenn sie eine Aufmerksamkeits-Weckung ist.
func (db *DB) AttentionEventRows(texts []string) ([]Event, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(texts)), ",")
	sqlText := "SELECT e.at,e.kind,e.ticket,e.actor,e.target,e.text,e.reason FROM events e JOIN (" +
		"  SELECT ticket, MAX(id) AS last_id FROM events GROUP BY ticket" +
		") last ON e.id = last.last_id " +
		"LEFT JOIN tickets t ON t.id = e.ticket " +
		"WHERE e.kind='wake' AND e.text IN (" + marks + ") " +
		"ORDER BY COALESCE(t.number, 0), e.id"
	args := make([]any, len(texts))
	for index, text := range texts {
		args[index] = text
	}
	return db.queryEvents(sqlText, args...)
}

func (db *DB) queryEvents(sqlText string, args ...any) ([]Event, error) {
	rows, err := db.SQL.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.At, &event.Kind, &event.Ticket, &event.Actor,
			&event.Target, &event.Text, &event.Reason); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

// MetaValue liest einen Wert aus meta; der zweite Wert meldet, ob er fehlt.
func (db *DB) MetaValue(key string) (string, bool, error) {
	var value sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM meta WHERE key=?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value.String, true, nil
}

// ConfigValue liest einen Wert aus config; der zweite Wert meldet, ob er fehlt.
func (db *DB) ConfigValue(key string) (string, bool, error) {
	var value string
	err := db.SQL.QueryRow("SELECT value FROM config WHERE key=?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}
