// Package lifecycle schreibt Tickets so, wie es die Python-CLI tut: eine
// Transaktion unter der Store-Sperre, danach die Lesemodelle `ticket:<ID>` und
// `index` sowie ein Schritt `meta.rev`. Nur Pfade ohne Nebenwirkungen laufen
// hier; alles, was jemanden weckt oder Sitzungen, Git und Repo-Dateien
// anfasst, gibt der Aufrufer an die Python-CLI weiter.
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
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// LoadTicket entspricht store.load samt Index-Vorgaben; für Befehle, die
// ihre Ticketänderung außerhalb dieses Pakets bauen.
func LoadTicket(db *store.DB, rawID string) (*pyjson.Object, error) {
	return loadTicket(db, rawID)
}

// SaveTicket entspricht store.save/touch.
func SaveTicket(db *store.DB, tx *store.Tx, ticket *pyjson.Object, touch bool) error {
	return save(db, tx, ticket, touch)
}

// FinishIDs entspricht dem Abschluss von store.locked: Lesemodelle der
// geänderten Tickets, `index` und `meta.rev`.
func FinishIDs(db *store.DB, tx *store.Tx, ids []string) error {
	return finish(db, tx, ids)
}

// AddCommentToTicket entspricht wake.add_comment ohne das Auflösen von
// Erwähnungen; der Aufrufer prüft, ob eine Erwähnung im Text steht.
func AddCommentToTicket(db *store.DB, tx *store.Tx, ticket *pyjson.Object, author, text string) error {
	fresh, err := addComment(db, tx, ticket, author, text)
	if err != nil {
		return err
	}
	*ticket = *fresh
	return nil
}

// AddCommentWithMentions entspricht wake.add_comment mit den bereits
// aufgelösten Erwähnungen (Namen in Textreihenfolge).
func AddCommentWithMentions(db *store.DB, tx *store.Tx, ticket *pyjson.Object, author, text string, mentions []string) error {
	fresh, err := addCommentMentions(db, tx, ticket, author, text, mentions)
	if err != nil {
		return err
	}
	*ticket = *fresh
	return nil
}

// TicketText liest ein Pflicht-Textfeld eines Tickets.
func TicketText(ticket *pyjson.Object, key string) (string, error) {
	return ticketText(ticket, key)
}

// normalizeID entspricht store.normalize_id.
func normalizeID(raw string) (string, error) {
	return store.NormalizeID(raw)
}

// ticketID liest `ticket["id"]` und normalisiert sie wie store.save.
func ticketID(ticket *pyjson.Object) (string, error) {
	value, _ := ticket.Get("id")
	raw, ok := value.(string)
	if !ok {
		// Python formatiert hier repr(raw); diesen Fall übernimmt die CLI.
		return "", store.ErrDelegate
	}
	return normalizeID(raw)
}

// loadTicket entspricht store.load: Zeile lesen, Vorgabewerte ergänzen.
func loadTicket(db *store.DB, rawID string) (*pyjson.Object, error) {
	row, err := db.TicketData(rawID)
	if err != nil {
		return nil, err
	}
	return index.Ticket(row)
}

// save entspricht store.save/_save_db: ID normalisieren, bei Bedarf
// `updated_at`, die Kostenaufstellung und die Zeilen schreiben.
func save(db *store.DB, tx *store.Tx, ticket *pyjson.Object, touch bool) error {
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
	if truthy(sessions) && truthy(worktree) {
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		ticket.Set("cost", index.Collect(ticket, now))
	}
	return store.WriteTicket(tx, id, ticket)
}

// WriteTicketModel entspricht store._write_model samt _ticket_model.
func WriteTicketModel(db *store.DB, tx *store.Tx, tid, reviewer string) error {
	return writeTicketModel(db, tx, tid, reviewer)
}

// finish entspricht dem Ende von store.locked: Lesemodell je geändertem
// Ticket (nach Nummer), danach `index` und ein Schritt `meta.rev`.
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
	line, err := pyjson.MarshalLine(payload)
	if err != nil {
		return err
	}
	if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, line); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}

// sortedIDs entspricht `sorted(ids, key=_number_of)`; doppelte IDs fallen weg.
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

// numberOf entspricht store._number_of.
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

// writeTicketModel entspricht store._write_model samt _ticket_model.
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
	text, err := pyjson.MarshalString(ticket)
	if err != nil {
		return err
	}
	return db.WriteReadModel(tx, "ticket:"+tid, text+"\n")
}

// errNoState ist ein Abbruch ohne Zustandsänderung; die Transaktion wird
// verworfen und der Aufruf geht an die Python-CLI.
var errNoState = store.ErrDelegate

// failf meldet einen Bedienfehler wie `fab`.
func failf(format string, args ...any) error {
	return store.UserError{Msg: fmt.Sprintf(format, args...)}
}

// field entspricht `obj.get(key)`.
func field(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// objectOf liefert einen Wert als Objekt oder nil.
func objectOf(value any) *pyjson.Object {
	if object, ok := value.(*pyjson.Object); ok {
		return object
	}
	return nil
}

// arrayOf entspricht `value or []` für Listen.
func arrayOf(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

// truthy entspricht Pythons Wahrheitswert.
func truthy(value any) bool {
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

// stringOf entspricht `str(value or "")`.
func stringOf(value any) (string, error) {
	if !truthy(value) {
		return "", nil
	}
	return strValue(value)
}

// strValue entspricht Pythons str(); Objekte und Listen gehören der CLI.
func strValue(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "None", nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case string:
		return typed, nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case int:
		return strconv.Itoa(typed), nil
	case float64:
		return pyjson.Float(typed), nil
	}
	return "", store.ErrDelegate
}

// intOrZero entspricht `int(value or 0)` für Zähler und Positionen.
func intOrZero(value any) (int64, error) {
	if !truthy(value) {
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
			return 0, store.ErrDelegate
		}
		return number, nil
	}
	return 0, store.ErrDelegate
}

// foreignTilde meldet `~name`, das Go nicht auflöst; die Python-CLI kennt
// fremde Heimatordner.
func foreignTilde(path string) bool {
	if !strings.HasPrefix(path, "~") {
		return false
	}
	return path != "~" && !strings.HasPrefix(path, "~/")
}

// expandUser entspricht os.path.expanduser.
func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// pySplit entspricht `" ".join(text.split())` ohne Argument: Folgen von
// Leerraum werden zu einem Leerzeichen.
func pySplit(text string) string {
	fields := strings.FieldsFunc(text, pythonSpace)
	return strings.Join(fields, " ")
}

// pythonSpace ist str.isspace aus Python.
func pythonSpace(runeValue rune) bool {
	switch {
	case runeValue >= 0x09 && runeValue <= 0x0d:
		return true
	case runeValue >= 0x1c && runeValue <= 0x20:
		return true
	case runeValue == 0x85, runeValue == 0xa0:
		return true
	}
	return isUnicodeSpace(runeValue)
}

// isUnicodeSpace entspricht der Kategorie Zs (ohne die oben genannten Fälle).
func isUnicodeSpace(runeValue rune) bool {
	switch runeValue {
	case 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return runeValue >= 0x2000 && runeValue <= 0x200a
}

// RegenerateAll entspricht store._regenerate_all: alle Lesemodelle aus der
// Datenbank neu schreiben und `meta.rev` einmal zählen. Der Aufrufer hält die
// Dateisperre und die Transaktion.
func RegenerateAll(db *store.DB, tx *store.Tx) error {
	ids, err := db.AllTicketIDs()
	if err != nil {
		return err
	}
	return finish(db, tx, ids)
}
