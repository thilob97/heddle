// Die SQL-Abfragen aus store.py: offene, Prüf-, Frage- und Stillstands-Tickets
// sowie Aufmerksamkeits-Ereignisse je Ticket.
package store

import (
	"sort"
	"testing"

	"github.com/thilob97/heddle/internal/pyjson"
)

func sqlQueryTicket(tid, status string, waiting []string, stall bool) *pyjson.Object {
	waitingValues := pyjson.Array{}
	for _, item := range waiting {
		waitingValues = append(waitingValues, item)
	}
	ticket := pyjson.New().
		Set("id", tid).
		Set("title", tid).
		Set("status", status).
		Set("comments", pyjson.Array{}).
		Set("waiting", waitingValues)
	if stall {
		ticket.Set("stall", pyjson.New().
			Set("rule", "doing").
			Set("attention", true).
			Set("since", 1000).
			Set("reason", "haengt"))
	}
	return ticket
}

func sqlQueryIDs(rows []*TicketData) []string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestSqlAbfragenTicketsUndAufmerksamkeit(t *testing.T) {
	db := openLockTestDB(t)
	ids := []string{"T-1", "T-2", "T-3", "T-4", "T-5"}
	fixtures := []struct {
		id      string
		status  string
		waiting []string
		stall   bool
	}{
		{ids[0], "draft", []string{"mensch"}, false},
		{ids[1], "todo", nil, true},
		{ids[2], "doing", []string{"mensch"}, true},
		{ids[3], "review", []string{"mensch"}, true},
		{ids[4], "done", nil, true},
	}
	err := db.Locked(func(tx *Tx) error {
		for _, item := range fixtures {
			ticket := sqlQueryTicket(item.id, item.status, item.waiting, item.stall)
			if err := WriteTicket(tx, item.id, ticket); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Tickets schreiben: %v", err)
	}

	open, err := db.ticketsWhere("status NOT IN ('done','dropped')")
	if err != nil {
		t.Fatalf("offene Tickets: %v", err)
	}
	if got := sqlQueryIDs(open); !sameStringList(got, ids[:4]) {
		t.Fatalf("offen = %v", got)
	}
	review, err := db.ReviewTickets()
	if err != nil {
		t.Fatalf("Prüf-Tickets: %v", err)
	}
	if got := sqlQueryIDs(review); !sameStringList(got, []string{ids[3]}) {
		t.Fatalf("review = %v", got)
	}
	question, err := db.QuestionTickets()
	if err != nil {
		t.Fatalf("Frage-Tickets: %v", err)
	}
	if got := sqlQueryIDs(question); !sameStringList(got, []string{ids[0], ids[2]}) {
		t.Fatalf("questions = %v", got)
	}
	stalled, err := db.StalledTickets()
	if err != nil {
		t.Fatalf("Stillstands-Tickets: %v", err)
	}
	if got := sqlQueryIDs(stalled); !sameStringList(got, []string{ids[1], ids[2]}) {
		t.Fatalf("stalled = %v", got)
	}

	events := []EventSeed{
		{1000, "wake", ids[0], "test", "zap", "geweckt"},
		{2000, "wake", ids[0], "test", "zap", "geweckt"},
		{3000, "wake", ids[0], "test", "ada", "geweckt"},
		{4000, "wake", ids[1], "test", "zap", "geweckt"},
		{5000, "comment", ids[0], "test", "zap", "geweckt"},
		{6000, "wake", ids[0], "test", "zap", "unterdrückt: voll"},
		{6100, "wake", ids[0], "test", "zap", "geweckt"},
		{6200, "wake", ids[1], "test", "zap", "geweckt"},
		{6300, "wake", ids[1], "test", "zap", "unterdrückt: ping-pong"},
		{6400, "wake", ids[2], "test", "zap", "unterdrückt: start fehlgeschlagen"},
	}
	err = db.Locked(func(tx *Tx) error {
		for _, event := range events {
			if err := db.AppendEventAt(tx, event.At, event.Kind, event.Ticket,
				event.Actor, event.Target, event.Text, ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Ereignisse: %v", err)
	}
	rows, err := db.AttentionEventRows([]string{
		"unterdrückt: ping-pong",
		"unterdrückt: voll",
		"unterdrückt: start fehlgeschlagen",
		"rücksetzen: check rot",
	})
	if err != nil {
		t.Fatalf("Aufmerksamkeit: %v", err)
	}
	tickets := []string{}
	for _, row := range rows {
		tickets = append(tickets, row.Ticket.String)
	}
	sort.Strings(tickets)
	want := []string{ids[1], ids[2]}
	sort.Strings(want)
	if !sameStringList(tickets, want) {
		t.Fatalf("Aufmerksamkeit = %v, erwartet %v", tickets, want)
	}
}

// EventSeed ist ein einfügbares Ereignis mit festem Zeitpunkt.
type EventSeed struct {
	At     int64
	Kind   string
	Ticket string
	Actor  string
	Target string
	Text   string
}

func sameStringList(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
