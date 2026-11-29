package reports

import (
	"database/sql"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

const hour = 3_600_000

func msOf(day, hourOfDay int) int64 {
	return time.Date(2026, 11, day, hourOfDay, 0, 0, 0, time.Local).UnixMilli()
}

func event(ticket, kind string, at int64, text, actor string) store.Event {
	return store.Event{
		At:     sql.NullInt64{Int64: at, Valid: true},
		Kind:   sql.NullString{String: kind, Valid: true},
		Ticket: sql.NullString{String: ticket, Valid: true},
		Actor:  sql.NullString{String: actor, Valid: true},
		Text:   sql.NullString{String: text, Valid: true},
	}
}

func session(agent string, cost float64, started int64) *pyjson.Object {
	return pyjson.New().Set("agent", agent).Set("cost", cost).Set("started_at", started)
}

func ticket(id, title, status string, sessions pyjson.Array, total float64) *pyjson.Object {
	return pyjson.New().
		Set("id", id).
		Set("title", title).
		Set("status", status).
		Set("repo", nil).
		Set("worktree", nil).
		Set("sessions", pyjson.Array{}).
		Set("cost", pyjson.New().
			Set("total", total).
			Set("sessions", sessions))
}

func run(state string, started int64, duration int64, reason, trigger string) store.Run {
	return store.Run{
		State:      state,
		StartedAt:  sql.NullInt64{Int64: started, Valid: true},
		DurationMS: sql.NullInt64{Int64: duration, Valid: duration != 0},
		Reason:     reason,
		Trigger:    trigger,
	}
}

func sampleReport(t *testing.T) *pyjson.Object {
	t.Helper()
	tickets := []*pyjson.Object{
		ticket("T-1", "Alt", "done", pyjson.Array{
			session("zap", 1.0, msOf(10, 12)),
			session("ada", 4.0, msOf(10, 12)),
		}, 5),
		ticket("T-2", "Neu", "done", pyjson.Array{
			session("zap", 2.0, msOf(19, 12)),
			session("ada", 3.0, msOf(19, 12)),
			session("ada", 1.0, msOf(20, 12)),
		}, 6),
		ticket("T-3", "Offen", "doing", pyjson.Array{}, 0),
	}
	events := []store.Event{
		event("T-1", "created", msOf(9, 12), "", "heddle"),
		event("T-1", "accept", msOf(10, 12), "", "heddle"),
		event("T-2", "created", msOf(19, 8), "", "heddle"),
		event("T-2", "status", msOf(19, 9), "todo → doing", "heddle"),
		event("T-2", "status", msOf(19, 11), "doing → review", "heddle"),
		event("T-2", "verdict", msOf(19, 12), "fail: Test fehlt", "ada"),
		event("T-2", "comment", msOf(19, 13),
			"Merge-Stand mit main weicht ab. Das bisherige Urteil wird verworfen.", "heddle"),
		event("T-2", "verdict", msOf(20, 10), "pass", "ada"),
		event("T-2", "accept", msOf(20, 12), "", "heddle"),
		event("T-3", "created", msOf(20, 13), "", "heddle"),
		event("T-3", "reject", msOf(20, 14), "nein", "mensch"),
	}
	runs := []store.Run{
		run("pass", msOf(19, 12), 4*60_000, "", "main"),
		run("pass", msOf(20, 12), 6*60_000, "", "ticket"),
		run("fail", msOf(20, 12), 0, "unittest rot", "ticket"),
		run("fail", msOf(20, 12), 0, "Abbruch: neuer Stand (T-2)", "ticket"),
		run("pass", msOf(5, 12), 1, "", "main"),
	}
	result, err := Report(ReportOptions{
		Tickets:  tickets,
		Events:   events,
		Runs:     runs,
		Reviewer: "ada",
		Days:     3,
		Now:      msOf(20, 18),
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func object(t *testing.T, value any) *pyjson.Object {
	t.Helper()
	object, ok := value.(*pyjson.Object)
	if !ok {
		t.Fatalf("kein Objekt: %T", value)
	}
	return object
}

func TestReportFensterUndKosten(t *testing.T) {
	data := sampleReport(t)
	throughput, _ := field(data, "throughput").(pyjson.Array)
	if len(throughput) != 3 {
		t.Fatalf("Tage: %d", len(throughput))
	}
	if got := fieldText(field(throughput[0].(*pyjson.Object), "day")); got != "2026-11-18" {
		t.Errorf("erster Tag: %s", got)
	}
	overview := object(t, field(data, "overview"))
	if intField(overview, "created") != 2 || intField(overview, "done") != 1 {
		t.Errorf("Durchsatz: %v/%v", intField(overview, "created"), intField(overview, "done"))
	}
	if got := intField(overview, "cycle_median_ms"); got != msOf(20, 12)-msOf(19, 8) {
		t.Errorf("Median: %d", got)
	}
	if got := floatOf(field(overview, "cost_range")); got != 6.0 {
		t.Errorf("Kosten im Zeitraum: %v", got)
	}
	if got := floatOf(field(overview, "cost_total")); got != 11.0 {
		t.Errorf("Kosten gesamt: %v", got)
	}
	costs := object(t, field(data, "costs"))
	agents, _ := field(costs, "agents").(pyjson.Array)
	if len(agents) != 2 {
		t.Fatalf("Agenten: %d", len(agents))
	}
	first := agents[0].(*pyjson.Object)
	if fieldText(field(first, "name")) != "ada" {
		t.Errorf("erster Agent: %s", fieldText(field(first, "name")))
	}
	if floatOf(field(first, "range")) != 4.0 || floatOf(field(first, "total")) != 8.0 {
		t.Errorf("ada: %v/%v", floatOf(field(first, "range")), floatOf(field(first, "total")))
	}
	if intField(first, "sessions") != 2 {
		t.Errorf("ada-Sessions: %d", intField(first, "sessions"))
	}
	perDay, _ := field(costs, "per_day").(pyjson.Array)
	day := perDay[1].(*pyjson.Object)
	dayAgents := object(t, field(day, "agents"))
	if got := floatOf(field(dayAgents, "ada")); got != 3.0 {
		t.Errorf("ada am 19.: %v", got)
	}
	if got := floatOf(field(dayAgents, "zap")); got != 2.0 {
		t.Errorf("zap am 19.: %v", got)
	}
	top, _ := field(costs, "top_tickets").(pyjson.Array)
	if len(top) != 1 {
		t.Fatalf("Top-Tickets: %d", len(top))
	}
	topTicket := top[0].(*pyjson.Object)
	if fieldText(field(topTicket, "id")) != "T-2" || floatOf(field(topTicket, "cost")) != 6.0 {
		t.Errorf("Top-Ticket: %v", topTicket)
	}
}

func TestReportPruefungenUndLaeufe(t *testing.T) {
	data := sampleReport(t)
	reviews := object(t, field(data, "reviews"))
	verdicts := object(t, field(reviews, "verdicts"))
	if intField(verdicts, "pass") != 1 || intField(verdicts, "fail") != 1 {
		t.Errorf("Urteile: %v", verdicts)
	}
	if intField(reviews, "stale_verdicts") != 1 || intField(reviews, "rejects") != 1 {
		t.Errorf("verworfen/abgelehnt: %v", reviews)
	}
	topRounds, _ := field(reviews, "top_rounds").(pyjson.Array)
	if len(topRounds) != 1 || intField(topRounds[0].(*pyjson.Object), "verdicts") != 2 {
		t.Errorf("Runden: %v", topRounds)
	}
	pipelines := object(t, field(data, "pipelines"))
	counts := object(t, field(pipelines, "counts"))
	if intField(counts, "pass") != 2 || intField(counts, "fail") != 1 ||
		intField(counts, "aborted") != 1 || intField(counts, "open") != 0 {
		t.Errorf("Läufe: %v", counts)
	}
	aborts, _ := field(pipelines, "abort_reasons").(pyjson.Array)
	if len(aborts) != 1 ||
		fieldText(field(aborts[0].(*pyjson.Object), "reason")) != "Abbruch: neuer Stand" {
		t.Errorf("Abbrüche: %v", aborts)
	}
	if got := intField(pipelines, "duration_median_ms"); got != 5*60_000 {
		t.Errorf("Dauer-Median: %d", got)
	}
	overview := object(t, field(data, "overview"))
	if got := floatOf(field(overview, "pass_rate")); got != 0.5 {
		t.Errorf("Pass-Rate: %v", got)
	}
}

func TestReportLiegezeiten(t *testing.T) {
	waits := object(t, field(sampleReport(t), "waits"))
	if intField(waits, "tickets") != 1 {
		t.Fatalf("Tickets mit Liegezeit: %d", intField(waits, "tickets"))
	}
	stages, _ := field(waits, "stages").(pyjson.Array)
	values := map[string]int64{}
	for _, value := range stages {
		stage := value.(*pyjson.Object)
		values[fieldText(field(stage, "key"))] = intField(stage, "avg_ms")
	}
	if values["doing"] != 2*hour+24*hour {
		t.Errorf("In Arbeit: %d", values["doing"])
	}
	if intField(waits, "avg_total_ms") <= 0 {
		t.Errorf("Ø Liegezeit: %d", intField(waits, "avg_total_ms"))
	}
}
