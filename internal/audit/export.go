package audit

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"

	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
)

// Schema ist die Kennung des Audit-Exports.
const Schema = "heddle.audit/1"

// Options wählen aus, was exportiert wird.
type Options struct {
	Tickets     []string // leer: alle
	Since       int64    // 0: ohne Untergrenze; sonst Tickets mit Ereignis ab Since
	Generator   string
	GeneratedAt int64
}

// Ticket ist ein Ticket im Export.
type Ticket struct {
	ID       string
	Title    string
	Status   string
	Criteria []evidence.Criterion
	Card     evidence.Card
	Events   []Event
}

// Report ist der ausgewertete Export, aus dem JSON, Markdown und PDF
// entstehen.
type Report struct {
	Options   Options
	Total     int
	LastID    int64
	Head      string
	Tickets   []Ticket
	Accepted  int
	Forced    int
	Evidenced int
}

// Build liest Kette und Tickets.
func Build(db *store.DB, options Options) (Report, error) {
	chain, err := Chain(db)
	if err != nil {
		return Report{}, err
	}
	report := Report{Options: options, Total: len(chain), Head: Genesis}
	if len(chain) > 0 {
		report.LastID = chain[len(chain)-1].ID
		report.Head = chain[len(chain)-1].Hash
	}
	byTicket := map[string][]Event{}
	for _, event := range chain {
		if event.Ticket.Valid && event.Ticket.String != "" {
			byTicket[event.Ticket.String] = append(byTicket[event.Ticket.String], event)
		}
	}
	ids := options.Tickets
	if len(ids) == 0 {
		all, err := db.Tickets()
		if err != nil {
			return Report{}, err
		}
		for _, ticket := range all {
			ids = append(ids, ticket.ID)
		}
	}
	for _, raw := range ids {
		object, err := lifecycle.LoadTicket(db, raw)
		if err != nil {
			return Report{}, err
		}
		id := stringField(object, "id")
		events := byTicket[id]
		if options.Since > 0 && !activeSince(events, options.Since) {
			continue
		}
		card, err := evidence.Load(db, object)
		if err != nil {
			return Report{}, err
		}
		ticket := Ticket{
			ID:       id,
			Title:    stringField(object, "title"),
			Status:   stringField(object, "status"),
			Criteria: evidence.Criteria(object),
			Card:     card,
			Events:   events,
		}
		if ticket.Status == "done" {
			report.Accepted++
			if len(ticket.Criteria) > 0 && !ticket.forced() {
				report.Evidenced++
			}
		}
		if ticket.forced() {
			report.Forced++
		}
		report.Tickets = append(report.Tickets, ticket)
	}
	return report, nil
}

func (t Ticket) forced() bool {
	for _, event := range t.Events {
		if event.Kind.String == "accept_forced" {
			return true
		}
	}
	return false
}

func activeSince(events []Event, since int64) bool {
	for _, event := range events {
		if event.At.Valid && event.At.Int64 >= since {
			return true
		}
	}
	return false
}

// JSON ist der Export als Dokument mit Prüfsumme (`digest`).
func (r Report) JSON() ([]byte, error) {
	tickets := jsonv.Array{}
	for _, ticket := range r.Tickets {
		criteria := jsonv.Array{}
		for _, criterion := range ticket.Criteria {
			criteria = append(criteria, criterion.Object())
		}
		events := jsonv.Array{}
		forced := jsonv.Array{}
		for _, event := range ticket.Events {
			events = append(events, eventObject(event))
			if event.Kind.String == "accept_forced" {
				forced = append(forced, jsonv.New().
					Set("event", event.ID).
					Set("at", nullInt(event.At)).
					Set("actor", nullString(event.Actor)).
					Set("blocked", nullString(event.Text)).
					Set("reason", nullString(event.Reason)))
			}
		}
		var card any
		if len(ticket.Criteria) > 0 && !ticket.Card.Closed {
			card = ticket.Card.JSON(ticket.ID, ticket.Status)
		}
		tickets = append(tickets, jsonv.New().
			Set("id", ticket.ID).
			Set("title", ticket.Title).
			Set("status", ticket.Status).
			Set("criteria", criteria).
			Set("evidence", card).
			Set("forced", forced).
			Set("events", events))
	}
	var since any
	if r.Options.Since > 0 {
		since = r.Options.Since
	}
	doc := jsonv.New().
		Set("schema", Schema).
		Set("generator", r.Options.Generator).
		Set("generated_at", r.Options.GeneratedAt).
		Set("since", since).
		Set("ledger", jsonv.New().
			Set("events", r.Total).
			Set("last_id", r.LastID).
			Set("head", r.Head).
			Set("genesis", Genesis)).
		Set("summary", jsonv.New().
			Set("tickets", len(r.Tickets)).
			Set("accepted", r.Accepted).
			Set("accepted_with_criteria", r.Evidenced).
			Set("forced", r.Forced)).
		Set("tickets", tickets).
		Set("digest", "")
	text, err := jsonv.MarshalString(doc)
	if err != nil {
		return nil, err
	}
	data := []byte(text + "\n")
	return SetDigest(data)
}

func eventObject(event Event) *jsonv.Object {
	return jsonv.New().
		Set("id", event.ID).
		Set("at", nullInt(event.At)).
		Set("kind", nullString(event.Kind)).
		Set("ticket", nullString(event.Ticket)).
		Set("actor", nullString(event.Actor)).
		Set("target", nullString(event.Target)).
		Set("text", nullString(event.Text)).
		Set("reason", nullString(event.Reason)).
		Set("prev", event.Prev).
		Set("hash", event.Hash)
}

// digestPattern findet das Feld `digest` auf oberster Ebene. Der Export
// schreibt es als letztes Feld in eine eigene Zeile.
var digestPattern = regexp.MustCompile(`(?m)^  "digest": "([0-9a-f]*)"\n}\n?$`)

// SetDigest trägt die Prüfsumme ein: SHA-256 über die exakten Bytes der
// Datei mit leerem `digest`.
func SetDigest(data []byte) ([]byte, error) {
	blank, _, err := blankDigest(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(blank)
	return bytes.Replace(blank, []byte(`"digest": ""`), []byte(`"digest": "`+hex.EncodeToString(sum[:])+`"`), 1), nil
}

// CheckDigest prüft die Prüfsumme einer Exportdatei.
func CheckDigest(data []byte) error {
	blank, stored, err := blankDigest(data)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(blank)
	if stored != hex.EncodeToString(sum[:]) {
		return errors.New("Prüfsumme stimmt nicht: Die Datei wurde nach dem Export verändert")
	}
	return nil
}

func blankDigest(data []byte) ([]byte, string, error) {
	match := digestPattern.FindSubmatchIndex(data)
	if match == nil {
		return nil, "", errors.New("kein Feld digest am Ende des Exports")
	}
	stored := string(data[match[2]:match[3]])
	blank := append([]byte{}, data[:match[2]]...)
	blank = append(blank, data[match[3]:]...)
	return blank, stored, nil
}

func stringField(object *jsonv.Object, key string) string {
	value, _ := object.Get(key)
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func nullString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func nullInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}
