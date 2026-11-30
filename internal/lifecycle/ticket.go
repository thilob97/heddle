// Package lifecycle schreibt Tickets: eine Transaktion unter der
// Store-Sperre, danach die Lesemodelle `ticket:<ID>` und `index` sowie ein
// Schritt `meta.rev`. Pfade, die jemanden wecken oder Sitzungen, Git und
// Repo-Dateien anfassen, laufen über die jeweiligen Aufrufer.
package lifecycle

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// LoadTicket lädt ein Ticket samt Index-Vorgaben für Befehle, die ihre
// Ticketänderung außerhalb dieses Pakets bauen.
func LoadTicket(db *store.DB, rawID string) (*jsonv.Object, error) {
	return loadTicket(db, rawID)
}

// SaveTicket speichert ein Ticket; `touch` frischt `updated_at` auf.
func SaveTicket(db *store.DB, tx *store.Tx, ticket *jsonv.Object, touch bool) error {
	return save(db, tx, ticket, touch)
}

// FinishIDs schreibt die Lesemodelle der geänderten Tickets, `index` und
// `meta.rev`.
func FinishIDs(db *store.DB, tx *store.Tx, ids []string) error {
	return finish(db, tx, ids)
}

// AddCommentToTicket hängt einen Kommentar ohne aufgelöste Erwähnungen an;
// der Aufrufer prüft, ob eine Erwähnung im Text steht.
func AddCommentToTicket(db *store.DB, tx *store.Tx, ticket *jsonv.Object, author, text string) error {
	fresh, err := addComment(db, tx, ticket, author, text)
	if err != nil {
		return err
	}
	*ticket = *fresh
	return nil
}

// AddCommentWithMentions hängt einen Kommentar mit den bereits aufgelösten
// Erwähnungen an (Namen in Textreihenfolge).
func AddCommentWithMentions(db *store.DB, tx *store.Tx, ticket *jsonv.Object, author, text string, mentions []string) error {
	fresh, err := addCommentMentions(db, tx, ticket, author, text, mentions)
	if err != nil {
		return err
	}
	*ticket = *fresh
	return nil
}

// TicketText liest ein Pflicht-Textfeld eines Tickets.
func TicketText(ticket *jsonv.Object, key string) (string, error) {
	return ticketText(ticket, key)
}

// normalizeID normalisiert eine Ticket-ID.
func normalizeID(raw string) (string, error) {
	return store.NormalizeID(raw)
}

// ticketID liest `id` und normalisiert sie.
func ticketID(ticket *jsonv.Object) (string, error) {
	value, _ := ticket.Get("id")
	raw, ok := value.(string)
	if !ok {
		return "", failf("Ticket hat keine gültige ID (%T)", value)
	}
	return normalizeID(raw)
}

// loadTicket liest die Zeile und ergänzt Vorgabewerte.
func loadTicket(db *store.DB, rawID string) (*jsonv.Object, error) {
	row, err := db.TicketData(rawID)
	if err != nil {
		return nil, err
	}
	return index.Ticket(row)
}

// save normalisiert die ID, frischt bei Bedarf `updated_at` auf, rechnet die
// Kosten und schreibt die Zeilen.
func save(db *store.DB, tx *store.Tx, ticket *jsonv.Object, touch bool) error {
	id, err := ticketID(ticket)
	if err != nil {
		return err
	}
	ticket.Set("id", id)
	if touch {
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		ticket.Set("updated_at", at)
	}
	sessions, _ := ticket.Get("sessions")
	worktree, _ := ticket.Get("worktree")
	if isTruthy(sessions) && isTruthy(worktree) {
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		ticket.Set("cost", index.Collect(ticket, now))
	}
	return store.WriteTicket(tx, id, ticket)
}

// WriteTicketModel schreibt das Lesemodell eines Tickets.
func WriteTicketModel(db *store.DB, tx *store.Tx, tid, reviewer string) error {
	return writeTicketModel(db, tx, tid, reviewer)
}

// finish schreibt je geändertem Ticket ein Lesemodell (nach Nummer), danach
// `index` und einen Schritt `meta.rev`.
func finish(db *store.DB, tx *store.Tx, ids []string) error {
	reviewer, err := index.Reviewer(db)
	if err != nil {
		return err
	}
	for _, id := range sortedIDs(ids) {
		if err := writeTicketModel(db, tx, id, reviewer); err != nil {
			return err
		}
	}
	payload, err := index.Build(db)
	if err != nil {
		return err
	}
	line, err := jsonv.MarshalLine(payload)
	if err != nil {
		return err
	}
	if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, line); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}

// sortedIDs sortiert IDs nach Nummer; doppelte fallen weg.
func sortedIDs(ids []string) []string {
	seen := map[string]bool{}
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	sort.SliceStable(unique, func(left, right int) bool {
		return numberOf(unique[left]) < numberOf(unique[right])
	})
	return unique
}

// numberOf liest die Nummer aus einer Ticket-ID.
func numberOf(tid string) int64 {
	if len(tid) < 3 || (tid[0] != 'T' && tid[0] != 't') || tid[1] != '-' {
		return 0
	}
	number, err := strconv.ParseInt(tid[2:], 10, 64)
	if err != nil {
		return 0
	}
	return number
}

// writeTicketModel schreibt das Lesemodell eines Tickets.
func writeTicketModel(db *store.DB, tx *store.Tx, tid, reviewer string) error {
	ticket, err := loadTicket(db, tid)
	if err != nil {
		return err
	}
	events, err := db.EventRowsFor(tid)
	if err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	ticket.Set("waits", index.Waits(ticket, events, reviewer, now))
	attachments, err := attachmentModels(db, tid, true)
	if err != nil {
		return err
	}
	if len(attachments) > 0 {
		ticket.Set("attachments", attachments)
	}
	text, err := jsonv.MarshalString(ticket)
	if err != nil {
		return err
	}
	return db.WriteReadModel(tx, "ticket:"+tid, text+"\n")
}

// failf meldet einen Bedienfehler wie `heddle`.
func failf(format string, args ...any) error {
	return store.UserError{Msg: fmt.Sprintf(format, args...)}
}

// field liefert den Wert eines Feldes oder nil.
func field(object *jsonv.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// objectOf liefert einen Wert als Objekt oder nil.
func objectOf(value any) *jsonv.Object {
	if object, ok := value.(*jsonv.Object); ok {
		return object
	}
	return nil
}

// arrayOf liefert Listen unverändert, sonst eine leere Liste.
func arrayOf(value any) []any {
	switch typed := value.(type) {
	case jsonv.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

// isTruthy meldet, ob ein Wert gesetzt ist.
func isTruthy(value any) bool {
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
	case jsonv.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *jsonv.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

// stringOf liefert den Text eines gesetzten Werts, sonst einen leeren Text.
func stringOf(value any) (string, error) {
	if !isTruthy(value) {
		return "", nil
	}
	return strValue(value)
}

// strValue schreibt skalare Werte als Text.
func strValue(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "", nil
	case bool:
		return strconv.FormatBool(typed), nil
	case string:
		return typed, nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case int:
		return strconv.Itoa(typed), nil
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64), nil
	}
	return "", fmt.Errorf("Wert lässt sich nicht als Text schreiben (%T)", value)
}

// intOrZero liest einen Zähler oder eine Position, sonst 0.
func intOrZero(value any) (int64, error) {
	if !isTruthy(value) {
		return 0, nil
	}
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
			return 0, fmt.Errorf("Zahl ist ungültig: %q", typed)
		}
		return number, nil
	}
	return 0, fmt.Errorf("Wert ist keine Zahl (%T)", value)
}

// foreignTilde meldet `~name`, das Go nicht auflöst.
func foreignTilde(path string) bool {
	if !strings.HasPrefix(path, "~") {
		return false
	}
	return path != "~" && !strings.HasPrefix(path, "~/")
}

// expandUser ersetzt ein führendes `~` durch das Benutzerverzeichnis.
func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// squeezeSpaces fasst Leerraumfolgen zu je einem Leerzeichen zusammen.
func squeezeSpaces(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// RegenerateAll schreibt alle Lesemodelle neu und zählt `meta.rev` einmal. Der
// Aufrufer hält die Dateisperre und die Transaktion.
func RegenerateAll(db *store.DB, tx *store.Tx) error {
	ids, err := db.AllTicketIDs()
	if err != nil {
		return err
	}
	return finish(db, tx, ids)
}
