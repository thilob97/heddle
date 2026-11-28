package index

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

func event(at int64, kind, ticket, actor, target, text string) store.Event {
	return store.Event{
		At:     sql.NullInt64{Int64: at, Valid: true},
		Kind:   sql.NullString{String: kind, Valid: true},
		Ticket: sql.NullString{String: ticket, Valid: true},
		Actor:  sql.NullString{String: actor, Valid: true},
		Target: sql.NullString{String: target, Valid: true},
		Text:   sql.NullString{String: text, Valid: true},
	}
}

func TestWaitsMisstDreiStufen(t *testing.T) {
	ticket := pyjson.New().Set("id", "T-1")
	events := []store.Event{
		event(0, "status", "T-1", "", "", "todo → doing"),
		event(1000, "handover", "T-1", "", "", ""),
		event(2000, "wake", "T-1", "", "ada", ""),
		event(2500, "comment", "T-1", "mensch", "", ""),
	}
	waits := Waits(ticket, events, "ada", 4000)
	want := "{\n" +
		"  \"total_ms\": 4500,\n" +
		"  \"stages\": [\n" +
		"    {\n" +
		"      \"key\": \"doing\",\n" +
		"      \"label\": \"In Arbeit\",\n" +
		"      \"ms\": 1000,\n" +
		"      \"open\": false\n" +
		"    },\n" +
		"    {\n" +
		"      \"key\": \"review\",\n" +
		"      \"label\": \"Prüfung bei ada\",\n" +
		"      \"ms\": 2000,\n" +
		"      \"open\": true\n" +
		"    },\n" +
		"    {\n" +
		"      \"key\": \"mensch\",\n" +
		"      \"label\": \"wartet auf mensch\",\n" +
		"      \"ms\": 1500,\n" +
		"      \"open\": false\n" +
		"    }\n" +
		"  ]\n" +
		"}"
	got, err := pyjson.MarshalString(waits)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Waits =\n%s\nwill\n%s", got, want)
	}
}

func TestWaitsFailOeffnetArbeit(t *testing.T) {
	ticket := pyjson.New().Set("id", "T-1")
	events := []store.Event{
		event(0, "status", "T-1", "", "", "todo -> doing"),
		event(500, "verdict", "T-1", "", "", "fail: rot"),
	}
	waits := Waits(ticket, events, "ada", 1000)
	stages := asArray(field(waits, "stages"))
	if len(stages) != 3 {
		t.Fatalf("Stufen = %v", stages)
	}
	doing := asObject(stages[0])
	if field(doing, "ms") != int64(1000) || field(doing, "open") != true {
		t.Fatalf("doing = %v", doing)
	}
}

func TestFormateWiePython(t *testing.T) {
	costs := []any{nil, int64(0), 0.0, 0.42, 0.1, int64(1), int64(5), 5.5, -0.5}
	want := []string{"—", "$0.00", "$0.00", "$0.4200", "$0.1000", "$1.00", "$5.00", "$5.50", "$0.00"}
	for index, value := range costs {
		if got := FormatCost(value); got != want[index] {
			t.Errorf("FormatCost(%v) = %q, will %q", value, got, want[index])
		}
	}
	durations := []any{nil, int64(0), int64(1), int64(59999), int64(60000), int64(3600000), int64(3660000)}
	wantDurations := []string{"—", "0 min", "< 1 min", "< 1 min", "1 min", "1 h 00 min", "1 h 01 min"}
	for index, value := range durations {
		if got := FormatDuration(value); got != wantDurations[index] {
			t.Errorf("FormatDuration(%v) = %q, will %q", value, got, wantDurations[index])
		}
	}
}

func TestEntryReihenfolgeUndVorgaben(t *testing.T) {
	row := &store.TicketData{
		ID:   "T-2",
		Data: `{"id":"T-2","title":"Titel","status":"todo","waiting":["mensch"],"stall":{"rule":"r","since":10,"attempts":2,"attention":true,"reason":"Grund"},"sessions":[{"agent":"zap","name":"n","terminal":"t1","started_at":5}],"max_cost":5}`,
		Comments: []store.CommentRow{{
			N: 1, At: sql.NullInt64{Int64: 7, Valid: true},
			Author: sql.NullString{String: "zap", Valid: true},
			Text:   sql.NullString{String: strings.Repeat("x", 600), Valid: true},
		}},
	}
	ticket, err := Ticket(row)
	if err != nil {
		t.Fatal(err)
	}
	waits := Waits(ticket, nil, "ada", 10)
	entry := Entry(ticket, waits, "", "")
	keys := entry.Keys()
	want := []string{
		"id", "title", "status", "parent", "assignee", "repo", "branch",
		"updated_at", "comment_count", "waiting", "blocked_by", "checks",
		"verdict", "stall", "last_comment", "sessions", "team", "fabric",
		"max_cost", "cost", "waits",
	}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("Reihenfolge = %v", keys)
	}
	if field(entry, "comment_count") != 1 {
		t.Errorf("comment_count = %v", field(entry, "comment_count"))
	}
	last := asObject(field(entry, "last_comment"))
	if got := len([]rune(pyStr(field(last, "text")))); got != 500 {
		t.Errorf("Textlänge = %d, will 500", got)
	}
	mentions := asArray(field(last, "mentions"))
	if mentions == nil || len(mentions) != 0 {
		t.Errorf("mentions = %#v", mentions)
	}
	stall := asObject(field(entry, "stall"))
	if field(stall, "attention") != true || field(stall, "reason") != "Grund" {
		t.Errorf("stall = %v", stall)
	}
	if field(entry, "max_cost") != int64(5) {
		t.Errorf("max_cost = %v", field(entry, "max_cost"))
	}
}

func TestTicketVorgabenUndKommentarRueckfall(t *testing.T) {
	row := &store.TicketData{ID: "T-3", Data: `{}`}
	ticket, err := Ticket(row)
	if err != nil {
		t.Fatal(err)
	}
	if field(ticket, "status") != "draft" || field(ticket, "title") != "" {
		t.Fatalf("Vorgaben = %v", ticket)
	}
	object, err := pyjson.MarshalString(ticket)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(object, `"comments": []`) || !strings.Contains(object, `"verdict": null`) {
		t.Fatalf("Ticket = %s", object)
	}
}
