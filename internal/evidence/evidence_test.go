package evidence

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

func step(name, command, state string, exit int64) store.Step {
	return store.Step{
		Name:     sql.NullString{String: name, Valid: true},
		Command:  sql.NullString{String: command, Valid: true},
		State:    sql.NullString{String: state, Valid: true},
		ExitCode: sql.NullInt64{Int64: exit, Valid: true},
	}
}

func unit() Criterion {
	return Criterion{ID: "AC-1", Text: "Unit grün", Step: "unit", Command: "go test ./...", Rev: 1, At: 100}
}

func TestEvaluateZustaende(t *testing.T) {
	green := Run{ID: 1, Head: "aaa", State: "pass", StartedAt: 200,
		Steps: []store.Step{step("unit", "go test ./...", "pass", 0)}}
	red := Run{ID: 2, Head: "aaa", State: "fail", StartedAt: 300,
		Steps: []store.Step{step("unit", "go test ./...", "fail", 1)}}
	skipped := Run{ID: 3, Head: "aaa", State: "fail", StartedAt: 300,
		Steps: []store.Step{step("unit", "go test ./...", "skipped", 0)}}
	changed := Run{ID: 4, Head: "aaa", State: "pass", StartedAt: 300,
		Steps: []store.Step{step("unit", "true", "pass", 0)}}
	early := Run{ID: 5, Head: "aaa", State: "pass", StartedAt: 50,
		Steps: []store.Step{step("unit", "go test ./...", "pass", 0)}}
	other := Run{ID: 6, Head: "aaa", State: "pass", StartedAt: 300,
		Steps: []store.Step{step("lint", "golint", "pass", 0)}}
	cases := []struct {
		name  string
		in    Input
		state string
	}{
		{"kein Lauf", Input{Head: "aaa"}, Open},
		{"grün auf HEAD", Input{Head: "aaa", Runs: []Run{green}}, Met},
		{"jüngster Lauf rot", Input{Head: "aaa", Runs: []Run{green, red}}, Missed},
		{"rot dann grün", Input{Head: "aaa", Runs: []Run{red, {ID: 7, Head: "aaa", State: "pass",
			StartedAt: 400, Steps: green.Steps}}}, Met},
		{"anderer HEAD", Input{Head: "bbb", Runs: []Run{green}}, Stale},
		{"uncommittet", Input{Head: "aaa", Dirty: true, Runs: []Run{green}}, Stale},
		{"übersprungen", Input{Head: "aaa", Runs: []Run{skipped}}, Open},
		{"Kommando geändert", Input{Head: "aaa", Runs: []Run{changed}}, Missed},
		{"Lauf vor der Fassung", Input{Head: "aaa", Runs: []Run{early}}, Open},
		{"Schritt fehlt", Input{Head: "aaa", Runs: []Run{other}}, Missed},
	}
	for _, tc := range cases {
		tc.in.Criteria = []Criterion{unit()}
		card := Evaluate(tc.in)
		if got := card.Results[0].State; got != tc.state {
			t.Errorf("%s: Zustand %s, erwartet %s (%s)", tc.name, got, tc.state, card.Results[0].Reason)
		}
	}
}

func TestEvaluateManuell(t *testing.T) {
	criterion := Criterion{ID: "AC-2", Text: "Logs", Manual: true, Rev: 2, At: 100}
	cases := []struct {
		name      string
		confirmed *Confirmation
		head      string
		state     string
	}{
		{"unbestätigt", nil, "aaa", Open},
		{"bestätigt", &Confirmation{By: "mensch", Head: "aaa", Rev: 2}, "aaa", Met},
		{"alte Fassung", &Confirmation{By: "mensch", Head: "aaa", Rev: 1}, "aaa", Open},
		{"anderer HEAD", &Confirmation{By: "mensch", Head: "aaa", Rev: 2}, "bbb", Stale},
	}
	for _, tc := range cases {
		c := criterion
		c.Confirmed = tc.confirmed
		card := Evaluate(Input{Head: tc.head, Criteria: []Criterion{c}})
		if got := card.Results[0].State; got != tc.state {
			t.Errorf("%s: Zustand %s, erwartet %s", tc.name, got, tc.state)
		}
	}
}

func TestBlocksUndUebergabe(t *testing.T) {
	manual := Criterion{ID: "AC-2", Text: "Logs", Manual: true, Rev: 1}
	green := Run{ID: 1, Head: "aaa", State: "pass", StartedAt: 200,
		Steps: []store.Step{step("unit", "go test ./...", "pass", 0)}}
	card := Evaluate(Input{Head: "aaa", Criteria: []Criterion{unit(), manual}, Runs: []Run{green}})
	if blocks := card.Blocks(true); len(blocks) != 0 {
		t.Fatalf("Übergabe blockiert: %v", blocks)
	}
	blocks := card.Blocks(false)
	if len(blocks) != 1 || blocks[0].Criterion != "AC-2" {
		t.Fatalf("Abnahme: erwartet AC-2 offen, bekommen %v", blocks)
	}
	if got := Summary(blocks); got != "AC-2 offen" {
		t.Fatalf("Summary %q", got)
	}
	early := Evaluate(Input{NoWorktree: true, Criteria: []Criterion{unit()}})
	if got := Summary(early.Blocks(false)); got != "noch kein Worktree, AC-1 offen" {
		t.Fatalf("ohne Worktree: %q", got)
	}
	if !strings.Contains(early.Text(), "Abnahme · noch kein Worktree") {
		t.Fatalf("Kopfzeile ohne Worktree:\n%s", early.Text())
	}
	if (Card{}).Blocks(false) != nil {
		t.Fatal("ohne Kriterien keine Blockade")
	}
}

func TestKarteBreiteUndJSON(t *testing.T) {
	long := unit()
	long.Text = strings.Repeat("sehr langer Text ", 10)
	red := Run{ID: 12345, Head: "aaaaaaaaaa", State: "fail", StartedAt: 200,
		Steps: []store.Step{step("unit", "true", "pass", 0)}}
	card := Evaluate(Input{Head: "bbbbbbbbbb", Dirty: true, Criteria: []Criterion{long}, Runs: []Run{red}})
	for _, line := range strings.Split(card.Text(), "\n") {
		if len([]rune(line)) > 100 {
			t.Errorf("Zeile breiter als 100: %q", line)
		}
	}
	object := card.JSON("T-1", "review")
	if value, _ := object.Get("schema"); value != Schema {
		t.Fatalf("schema %v", value)
	}
	if value, _ := object.Get("acceptable"); value != false {
		t.Fatalf("acceptable %v", value)
	}
	text, err := jsonv.MarshalString(object)
	if err != nil || !strings.Contains(text, `"tree_dirty": true`) {
		t.Fatalf("JSON %v %s", err, text)
	}
}

func TestCriteriaRundreise(t *testing.T) {
	ticket := jsonv.New()
	in := []Criterion{unit(), {ID: "AC-3", Text: "Logs", Manual: true, Rev: 2, By: "mensch", At: 5,
		Confirmed: &Confirmation{By: "mensch", Head: "aaa", At: 6, Note: "gesehen", Rev: 2}}}
	SetCriteria(ticket, in)
	text, err := jsonv.MarshalString(ticket)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	out := Criteria(parsed.(*jsonv.Object))
	if len(out) != 2 || out[1].Confirmed == nil || out[1].Confirmed.Note != "gesehen" || out[0].Command != "go test ./..." {
		t.Fatalf("Rundreise: %+v", out)
	}
	if got := NextID(out); got != "AC-4" {
		t.Fatalf("NextID %s", got)
	}
	for raw, want := range map[string]string{"ac-2": "AC-2", "2": "AC-2", " AC-10 ": "AC-10"} {
		if got, ok := NormalizeCriterionID(raw); !ok || got != want {
			t.Errorf("%q → %q", raw, got)
		}
	}
	if _, ok := NormalizeCriterionID("AC-x"); ok {
		t.Error("AC-x gilt nicht")
	}
}
