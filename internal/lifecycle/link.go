// `link`: Abhängigkeiten eintragen oder entfernen. Das Entfernen, das ein
// Ticket startbereit macht, weckt und gehört der Python-CLI.
package lifecycle

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// LinkInput sind die Richtungen von `link`.
type LinkInput struct {
	BlockedBy []string
	Remove    []string
	RemoveSet bool
	Actor     string
}

// Link entspricht cli.cmd_link. `unblocked` meldet, dass nach dem Entfernen
// keine offene Blockade bleibt; der Aufrufer startet das Ticket dann.
func Link(db *store.DB, rawID string, in LinkInput) (string, bool, error) {
	var line string
	unblocked := false
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if in.RemoveSet {
			text, start, err := linkRemove(db, tx, ticket, id, in)
			if err != nil {
				return err
			}
			line = text
			unblocked = start
			return nil
		}
		text, err := linkAdd(db, tx, ticket, id, in)
		if err != nil {
			return err
		}
		line = text
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return line, unblocked, nil
}

// blockedBy entspricht `ticket["blocked_by"]` als Liste von Zeichenketten.
func blockedBy(ticket *pyjson.Object) ([]string, error) {
	items := arrayOf(field(ticket, "blocked_by"))
	if items == nil && truthy(field(ticket, "blocked_by")) {
		return nil, failf("Ticket-Feld blocked_by ist keine Liste")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, failf("Ticket-Feld blocked_by enthält keine Ticket-ID")
		}
		out = append(out, text)
	}
	return out, nil
}

// linkRemove entspricht dem --remove-Zweig von cmd_link.
func linkRemove(db *store.DB, tx *store.Tx, ticket *pyjson.Object, id string, in LinkInput) (string, bool, error) {
	removals := make([]string, 0, len(in.Remove))
	for _, raw := range in.Remove {
		normalized, err := normalizeID(raw)
		if err != nil {
			return "", false, err
		}
		removals = append(removals, normalized)
	}
	current, err := blockedBy(ticket)
	if err != nil {
		return "", false, err
	}
	remaining := make([]string, 0, len(current))
	for _, item := range current {
		if containsString(removals, item) {
			continue
		}
		remaining = append(remaining, item)
	}
	if equalStrings(remaining, current) {
		return "", false, failf("%s: nichts zu entfernen; blockiert durch %s", id, joinedOr(current, "nichts"))
	}
	items := make(pyjson.Array, 0, len(remaining))
	for _, item := range remaining {
		items = append(items, item)
	}
	ticket.Set("blocked_by", items)
	if err := db.AppendEvent(tx, "config", id, in.Actor, "",
		"nicht mehr blockiert durch "+strings.Join(removals, ", "), ""); err != nil {
		return "", false, err
	}
	if err := save(db, tx, ticket, true); err != nil {
		return "", false, err
	}
	if err := finish(db, tx, []string{id}); err != nil {
		return "", false, err
	}
	open, err := openBlockers(db, remaining)
	if err != nil {
		return "", false, err
	}
	return id + ": blockiert durch " + joinedOr(remaining, "nichts"), len(open) == 0, nil
}

// linkAdd entspricht dem --blocked-by-Zweig von cmd_link.
func linkAdd(db *store.DB, tx *store.Tx, ticket *pyjson.Object, id string, in LinkInput) (string, error) {
	additions := make([]string, 0, len(in.BlockedBy))
	for _, raw := range in.BlockedBy {
		normalized, err := normalizeID(raw)
		if err != nil {
			return "", err
		}
		additions = append(additions, normalized)
	}
	if containsString(additions, id) {
		return "", failf("Ein Ticket kann nicht auf sich selbst warten")
	}
	for _, blocker := range additions {
		if _, err := loadTicket(db, blocker); err != nil {
			return "", err
		}
	}
	rows, err := db.AllTicketData()
	if err != nil {
		return "", err
	}
	graph := map[string][]string{}
	for _, row := range rows {
		other, err := ticketFromRow(row)
		if err != nil {
			return "", err
		}
		otherID, err := ticketText(other, "id")
		if err != nil {
			return "", err
		}
		blockers, err := blockedBy(other)
		if err != nil {
			return "", err
		}
		graph[otherID] = blockers
	}
	current, err := blockedBy(ticket)
	if err != nil {
		return "", err
	}
	merged := append([]string{}, current...)
	for _, addition := range additions {
		if !containsString(merged, addition) {
			merged = append(merged, addition)
		}
	}
	graph[id] = merged
	for _, blocker := range merged {
		seen := map[string]bool{}
		stack := []string{blocker}
		for len(stack) > 0 {
			current := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if current == id {
				return "", failf("Zyklus: %s → %s → … → %s", id, blocker, id)
			}
			if seen[current] {
				continue
			}
			seen[current] = true
			stack = append(stack, graph[current]...)
		}
	}
	items := make(pyjson.Array, 0, len(merged))
	for _, item := range merged {
		items = append(items, item)
	}
	ticket.Set("blocked_by", items)
	if err := db.AppendEvent(tx, "edited", id, in.Actor, "",
		"blockiert durch "+strings.Join(merged, ", "), ""); err != nil {
		return "", err
	}
	if err := save(db, tx, ticket, true); err != nil {
		return "", err
	}
	if err := finish(db, tx, []string{id}); err != nil {
		return "", err
	}
	return id + ": blockiert durch " + strings.Join(merged, ", "), nil
}

// openBlockers entspricht cli._open_blockers: noch offene oder fehlende
// Blockaden als Text.
func openBlockers(db *store.DB, blockers []string) ([]string, error) {
	open := []string{}
	for _, blockerID := range blockers {
		blocker, err := loadTicket(db, blockerID)
		if err != nil {
			if isUserError(err) {
				open = append(open, blockerID+" (fehlt)")
				continue
			}
			return nil, err
		}
		status, err := stringOf(field(blocker, "status"))
		if err != nil {
			return nil, err
		}
		if status != "done" && status != "dropped" {
			open = append(open, fmt.Sprintf("%s (%s)", blockerID, status))
		}
	}
	return open, nil
}

// isUserError meldet, ob err ein erwarteter Ablagefehler ist.
func isUserError(err error) bool {
	var user store.UserError
	return errors.As(err, &user)
}

// containsString entspricht `item in liste`.
func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// equalStrings entspricht dem Listenvergleich `a == b`.
func equalStrings(left, right []string) bool {
	return reflect.DeepEqual(left, right)
}

// joinedOr entspricht `", ".join(items) or fallback`.
func joinedOr(items []string, fallback string) string {
	if len(items) == 0 {
		return fallback
	}
	return strings.Join(items, ", ")
}
