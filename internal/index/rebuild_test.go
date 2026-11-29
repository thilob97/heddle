// Tests für das Lesemodell `index`: Aufbau, Roster-Bezug, Wächterzustand und
// die 300-Ereignis-Grenze.
package index

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// openTestDB legt eine Ablage mit dem Vertragsschema in einem Temp-Ordner an.
func openTestDB(t *testing.T) *store.DB {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "heddle.db")
	sqlDB, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(30000)")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../docs/contract/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Der Dump enthält `sqlite_sequence`; die Tabelle legt SQLite selbst an.
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	if _, err := sqlDB.Exec(text); err != nil {
		t.Fatalf("Schema: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return &store.DB{SQL: sqlDB, Home: dir}
}

func mustExec(t *testing.T, db *store.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.SQL.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func TestBuildLeereAblage(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openTestDB(t)
	payload, err := Build(db)
	if err != nil {
		t.Fatal(err)
	}
	line, err := pyjson.MarshalCompact(payload)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version": 1, "generated_at": 1800000000000, ` +
		`"tick": {"last_tick": null, "age_ms": null, "limit_ms": 300000, "stale": false}, ` +
		`"paused": false, ` +
		`"alarm": {"active": false, "count": 0, "alarms": []}, ` +
		`"tickets": [], "inbox": [], "roster": [], "teams": [], "fabrics": [], "events": []}`
	if string(line) != want {
		t.Fatalf("Build =\n%s\nwill\n%s", line, want)
	}
}

func TestBuildMitRosterUndTicket(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openTestDB(t)
	rosterJSON := `{"blueprints": [{"name": "zap", "role": "u", "color": "c1", ` +
		`"argv": ["omp", "--model=m", "--x"]}], ` +
		`"teams": [{"name": "t", "repos": ["/tmp/x"], "members": [{"blueprint": "zap"}], ` +
		`"reviewer": "zed", "max_sessions": 2, "fabric": "standard"}], ` +
		`"fabrics": [{"name": "standard", "note": ""}]}`
	mustExec(t, db, "INSERT INTO config(key,value,updated_at) VALUES ('roster',?,0)", rosterJSON)
	mustExec(t, db, "INSERT INTO tickets(id,number,data,title,status,repo,updated_at,waiting_mensch) "+
		"VALUES ('T-1',1,'{}','Titel','draft','/tmp/x',0,0)")

	payload, err := Build(db)
	if err != nil {
		t.Fatal(err)
	}
	tickets, _ := payload.Get("tickets")
	entries, _ := tickets.(pyjson.Array)
	if len(entries) != 1 {
		t.Fatalf("tickets = %#v", tickets)
	}
	entry, _ := entries[0].(*pyjson.Object)
	if team, _ := entry.Get("team"); team != "t" {
		t.Errorf("team = %#v", team)
	}
	if fabric, _ := entry.Get("fabric"); fabric != "standard" {
		t.Errorf("fabric = %#v", fabric)
	}
	rosterRows, _ := payload.Get("roster")
	rows, _ := rosterRows.(pyjson.Array)
	if len(rows) != 1 {
		t.Fatalf("roster = %#v", rosterRows)
	}
	row, _ := rows[0].(*pyjson.Object)
	if program, _ := row.Get("program"); program != "omp" {
		t.Errorf("program = %#v", program)
	}
	if model, _ := row.Get("model"); model != "m" {
		t.Errorf("model = %#v", model)
	}
	teamRows, _ := payload.Get("teams")
	teams, _ := teamRows.(pyjson.Array)
	if len(teams) != 1 {
		t.Fatalf("teams = %#v", teamRows)
	}
	teamRow, _ := teams[0].(*pyjson.Object)
	if limit, _ := teamRow.Get("max_sessions"); limit != 2 {
		t.Errorf("max_sessions = %#v", limit)
	}
	fabricRows, _ := payload.Get("fabrics")
	fabrics, _ := fabricRows.(pyjson.Array)
	if len(fabrics) != 1 || fabrics[0] != "standard" {
		t.Fatalf("fabrics = %#v", fabricRows)
	}
}

func TestTickStateUndPause(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openTestDB(t)
	mustExec(t, db, "INSERT INTO meta(key,value) VALUES ('last_tick','1799997000000')")
	tick, err := tickState(db, 1800000000000)
	if err != nil {
		t.Fatal(err)
	}
	if stale, _ := tick.Get("stale"); stale != true {
		t.Errorf("stale = %#v", stale)
	}
	if age, _ := tick.Get("age_ms"); age != int64(3000000) {
		t.Errorf("age_ms = %#v", age)
	}
	mustExec(t, db, "INSERT INTO meta(key,value) VALUES ('tick_off','1')")
	tick, err = tickState(db, 1800000000000)
	if err != nil {
		t.Fatal(err)
	}
	if stale, _ := tick.Get("stale"); stale != false {
		t.Errorf("stale bei tick_off = %#v", stale)
	}
	if age, _ := tick.Get("age_ms"); age != nil {
		t.Errorf("age_ms bei tick_off = %#v", age)
	}
}

func TestSplitArgv(t *testing.T) {
	program, model := splitArgv(pyjson.Array{"omp", "--model=a", "--x", "--model", "b", "c"})
	if program != "omp" || model != "b" {
		t.Fatalf("splitArgv = %q, %q", program, model)
	}
	program, model = splitArgv(nil)
	if program != "" || model != "" {
		t.Fatalf("splitArgv(nil) = %q, %q", program, model)
	}
}

func TestBuildGrenztEreignisseAuf300(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openTestDB(t)
	for index := range 305 {
		mustExec(t, db, "INSERT INTO events(at,kind,ticket,actor,target,text,reason) "+
			"VALUES (?, 'comment', 'T-9', 'mensch', '', ?, '')", index, "zeile")
	}
	payload, err := Build(db)
	if err != nil {
		t.Fatal(err)
	}
	events, _ := payload.Get("events")
	rows, _ := events.(pyjson.Array)
	if len(rows) != 300 {
		t.Fatalf("events = %d", len(rows))
	}
	first, _ := rows[0].(*pyjson.Object)
	if at, _ := first.Get("at"); at != int64(5) {
		t.Errorf("erstes at = %#v", at)
	}
	if !strings.Contains(string(mustMarshal(t, payload)), `"events": [`) {
		t.Fatal("events fehlen")
	}
}

func TestInboxVorschlaegeErstAlleLehren(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openTestDB(t)
	// Gleiches `at` über Tickets: Python hängt erst alle Lehren, dann alle
	// Entscheidungen an; stabil sortiert bleibt diese Reihenfolge erhalten.
	mustExec(t, db, `INSERT INTO tickets(id,number,data,title,status,updated_at) VALUES
		('T-1',1,'{"decision_proposals":[{"id":"d1","at":5000,"by":"ada","text":"D","reason":"r"}]}','A','draft',5000),
		('T-2',2,'{"lesson_proposals":[{"id":"l1","at":5000,"by":"zap","text":"L1"}]}','B','draft',5000),
		('T-3',3,'{"lesson_proposals":[{"id":"l2","at":5000,"by":"zap","text":"L2"}]}','C','draft',5000)`)
	entries, err := Inbox(db, 1800000000000)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(entries))
	for _, value := range entries {
		entry, _ := value.(*pyjson.Object)
		kind, _ := entry.Get("kind")
		ticket, _ := entry.Get("ticket")
		got = append(got, pyStr(kind)+":"+pyStr(ticket))
	}
	want := []string{"lesson:T-2", "lesson:T-3", "decision:T-1"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Reihenfolge = %v, will %v", got, want)
	}
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	data, err := pyjson.MarshalCompact(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
