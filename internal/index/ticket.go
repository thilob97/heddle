// Ticket-Modell: die Zeile aus SQLite plus Kommentare, Sessions und Anhänge,
// mit denselben Vorgabewerten und derselben Feldreihenfolge wie
// fablib.store._ticket_from_row.
package index

import (
	"database/sql"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// defaultKeys ist die Reihenfolge aus store.blank_ticket.
var defaultKeys = []string{
	"id", "title", "status", "body", "parent", "repo", "base", "branch",
	"worktree", "assignee", "blocked_by", "waiting", "created_at",
	"updated_at", "created_by", "comments", "sessions", "checks", "verdict",
	"issue", "max_cost",
}

// Ticket baut das Ticket-Objekt aus der Ablagezeile.
func Ticket(row *store.TicketData) (*pyjson.Object, error) {
	ticket := pyjson.New()
	if raw := row.Data; raw != "" {
		if parsed, err := pyjson.Parse([]byte(raw)); err == nil {
			if object := asObject(parsed); object != nil {
				ticket = object
			}
		}
	}
	now, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	defaults := []any{
		row.ID, "", "draft", "", nil, nil, nil, nil, nil, nil,
		pyjson.Array{}, pyjson.Array{}, now, now, "", pyjson.Array{},
		pyjson.Array{}, nil, nil, nil, nil,
	}
	for index, key := range defaultKeys {
		if !ticket.Has(key) {
			ticket.Set(key, defaults[index])
		}
	}
	ticket.Set("id", row.ID)

	comments := make(pyjson.Array, 0, len(row.Comments))
	for _, item := range row.Comments {
		var comment *pyjson.Object
		if item.Data.Valid && item.Data.String != "" {
			if parsed, err := pyjson.Parse([]byte(item.Data.String)); err == nil {
				comment = asObject(parsed)
			}
		}
		if comment == nil {
			comment = pyjson.New().
				Set("at", nullableIntValue(item.At)).
				Set("author", nullableStringValue(item.Author)).
				Set("text", nullableStringValue(item.Text)).
				Set("mentions", mentionsOf(item.Mentions))
		}
		comment.Set("n", item.N)
		comments = append(comments, comment)
	}
	ticket.Set("comments", comments)

	sessions := pyjson.Array{}
	for _, raw := range row.Sessions {
		if raw == "" {
			sessions = append(sessions, pyjson.New())
			continue
		}
		parsed, err := pyjson.Parse([]byte(raw))
		if err != nil {
			continue
		}
		if session := asObject(parsed); session != nil {
			sessions = append(sessions, session)
		}
	}
	ticket.Set("sessions", sessions)

	if len(row.Attachments) > 0 {
		attachments := make(pyjson.Array, 0, len(row.Attachments))
		for _, item := range row.Attachments {
			attachments = append(attachments, pyjson.New().
				Set("name", nullableStringValue(item.Name)).
				Set("path", nullableStringValue(item.Path)).
				Set("at", nullableIntValue(item.At)))
		}
		ticket.Set("attachments", attachments)
	}
	return ticket, nil
}

func nullableIntValue(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func nullableStringValue(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// mentionsOf entspricht dem Rückfall aus store._ticket_from_row: JSON-Liste,
// sonst leer.
func mentionsOf(raw sql.NullString) any {
	text := "[]"
	if raw.Valid && raw.String != "" {
		text = raw.String
	}
	parsed, err := pyjson.Parse([]byte(text))
	if err != nil {
		return pyjson.Array{}
	}
	if array := asArray(parsed); array != nil {
		return pyjson.Array(array)
	}
	return pyjson.Array{}
}

// ChildrenOf entspricht store.children_of: Tickets, die `parent` nennen, in
// Eingabereihenfolge.
func ChildrenOf(tickets []*pyjson.Object, parentID string) []*pyjson.Object {
	var out []*pyjson.Object
	for _, ticket := range tickets {
		value, _ := ticket.Get("parent")
		if text, ok := value.(string); ok && text == parentID {
			out = append(out, ticket)
		}
	}
	return out
}
