package audit

import (
	"database/sql"
	"fmt"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Finding ist das Ergebnis von Verify.
type Finding struct {
	Events   int    // geprüfte Ereignisse im Export
	LastID   int64  // letztes Ereignis zum Exportzeitpunkt
	Head     string // Kettenkopf zum Exportzeitpunkt
	Newer    int    // Ereignisse, die seither dazukamen
	Problems []string
}

// OK meldet, ob nichts auffiel.
func (f Finding) OK() bool { return len(f.Problems) == 0 }

// VerifyFile prüft Prüfsumme und Kettenglieder einer Exportdatei ohne
// Ablage.
func VerifyFile(data []byte) (Finding, []Event, error) {
	var finding Finding
	if err := CheckDigest(data); err != nil {
		finding.Problems = append(finding.Problems, err.Error())
	}
	value, err := jsonv.Parse(data)
	if err != nil {
		return finding, nil, fmt.Errorf("kein gültiges JSON: %w", err)
	}
	doc, ok := value.(*jsonv.Object)
	if !ok || str(doc, "schema") != Schema {
		return finding, nil, fmt.Errorf("kein Export im Format %s", Schema)
	}
	ledger, _ := field(doc, "ledger").(*jsonv.Object)
	if ledger != nil {
		finding.LastID = integer(ledger, "last_id")
		finding.Head = str(ledger, "head")
	}
	var events []Event
	tickets, _ := field(doc, "tickets").(jsonv.Array)
	for _, item := range tickets {
		ticket, _ := item.(*jsonv.Object)
		if ticket == nil {
			continue
		}
		list, _ := field(ticket, "events").(jsonv.Array)
		for _, raw := range list {
			object, _ := raw.(*jsonv.Object)
			if object == nil {
				continue
			}
			event := Event{
				ID:     integer(object, "id"),
				At:     nInt(object, "at"),
				Kind:   nStr(object, "kind"),
				Ticket: nStr(object, "ticket"),
				Actor:  nStr(object, "actor"),
				Target: nStr(object, "target"),
				Text:   nStr(object, "text"),
				Reason: nStr(object, "reason"),
				Prev:   str(object, "prev"),
				Hash:   str(object, "hash"),
			}
			if Link(event.Prev, event) != event.Hash {
				finding.Problems = append(finding.Problems,
					fmt.Sprintf("Ereignis #%d passt nicht zu seinem Kettenglied", event.ID))
			}
			events = append(events, event)
		}
	}
	finding.Events = len(events)
	return finding, events, nil
}

// Verify prüft eine Exportdatei und vergleicht sie mit der Ablage: Die Kette
// bis zum damaligen letzten Ereignis muss denselben Kopf ergeben, und jedes
// exportierte Ereignis muss in der Ablage noch genauso stehen.
func Verify(db *store.DB, data []byte) (Finding, error) {
	finding, events, err := VerifyFile(data)
	if err != nil {
		return finding, err
	}
	chain, err := Chain(db)
	if err != nil {
		return finding, err
	}
	byID := map[int64]Event{}
	head := Genesis
	for _, event := range chain {
		byID[event.ID] = event
		if event.ID <= finding.LastID {
			head = event.Hash
		} else {
			finding.Newer++
		}
	}
	if finding.LastID > 0 {
		if _, ok := byID[finding.LastID]; !ok {
			finding.Problems = append(finding.Problems,
				fmt.Sprintf("Ereignis #%d fehlt in der Ablage", finding.LastID))
		} else if head != finding.Head {
			finding.Problems = append(finding.Problems,
				"Kettenkopf weicht ab: Das Ledger wurde seit dem Export verändert")
		}
	}
	for _, event := range events {
		current, ok := byID[event.ID]
		switch {
		case !ok:
			finding.Problems = append(finding.Problems, fmt.Sprintf("Ereignis #%d fehlt in der Ablage", event.ID))
		case current.Hash != event.Hash:
			finding.Problems = append(finding.Problems, fmt.Sprintf("Ereignis #%d weicht von der Ablage ab", event.ID))
		}
	}
	return finding, nil
}

func field(object *jsonv.Object, key string) any {
	value, _ := object.Get(key)
	return value
}

func str(object *jsonv.Object, key string) string {
	text, _ := field(object, key).(string)
	return text
}

func nStr(object *jsonv.Object, key string) sql.NullString {
	text, ok := field(object, key).(string)
	return sql.NullString{String: text, Valid: ok}
}

func integer(object *jsonv.Object, key string) int64 {
	value := nInt(object, key)
	return value.Int64
}

func nInt(object *jsonv.Object, key string) sql.NullInt64 {
	switch value := field(object, key).(type) {
	case jsonv.RawNumber:
		var n int64
		if _, err := fmt.Sscan(string(value), &n); err == nil {
			return sql.NullInt64{Int64: n, Valid: true}
		}
	case int64:
		return sql.NullInt64{Int64: value, Valid: true}
	case float64:
		return sql.NullInt64{Int64: int64(value), Valid: true}
	}
	return sql.NullInt64{}
}
