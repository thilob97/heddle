package cli

import (
	"errors"
	"io"
	"testing"

	"github.com/thilob97/heddle/internal/roster"
)

func mustValue(t *testing.T, raw string) roster.Value {
	t.Helper()
	value, err := roster.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("Decode(%q) = %v", raw, err)
	}
	return value
}

func TestPadRuneZaehltZeichen(t *testing.T) {
	if got := padRune("ä", 4); got != "ä   " {
		t.Fatalf("padRune = %q", got)
	}
	if got := padRune("UI / UX Designer", 10); got != "UI / UX Designer" {
		t.Fatalf("padRune = %q", got)
	}
}

func TestStatusWord(t *testing.T) {
	if got := statusWord(roster.Nil()); got != "ohne Status" {
		t.Fatalf("statusWord(null) = %q", got)
	}
	if got := statusWord(roster.String("working")); got != "working" {
		t.Fatalf("statusWord = %q", got)
	}
}

func TestMergeSessionsJeTicketUndTerminal(t *testing.T) {
	session := func(ticket, raw string) roster.Session {
		return roster.Session{Ticket: ticket, Data: mustValue(t, raw)}
	}
	sessions := []roster.Session{
		session("T-1", `{"agent":"zap","name":"fab-zap-t-1","terminal":"t3","started_at":2}`),
		session("T-1", `{"agent":"zap","name":"fab-zap-t-1","terminal":"t4","started_at":1}`),
		session("T-1", `{"agent":"ada","name":"fab-ada-t-1","terminal":"t5"}`),
		session("T-2", `{"agent":"zap","name":"fab-zap-t-2","terminal":"t9"}`),
	}
	live := map[string]roster.Value{
		"fab-zap-t-1": mustValue(t, `{"address":"t4","status":{"state":"Working"}}`),
	}
	rows, err := mergeTicketSessions(sessions, live)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("Zeilen = %d", len(rows))
	}
	if got := rows[0].Terminal.Text; got != "t3" {
		t.Fatalf("älterer Eintrag gewann: %q", got)
	}
	if !rows[0].Live || rows[0].Status.Text != "working" {
		t.Fatalf("Live/Status = %v %q", rows[0].Live, rows[0].Status.Text)
	}
	if rows[1].Live || rows[1].Status.Kind != roster.NullKind {
		t.Fatalf("nicht laufende Session = %+v", rows[1])
	}
	if rows[2].Ticket != "T-2" || rows[2].Live {
		t.Fatalf("Ticketwechsel = %+v", rows[2])
	}
}

func TestNichtUebernommeneUnterbefehleGehenAnPython(t *testing.T) {
	env := Env{Stdout: io.Discard, Stderr: io.Discard}
	calls := []struct {
		name string
		fn   Command
		args []string
	}{
		{"fabric", cmdFabric, []string{"add", "privat"}},
		{"fabric", cmdFabric, []string{"--json"}},
		{"team", cmdTeam, []string{"rm", "x"}},
		{"blueprint", cmdBlueprint, []string{"edit", "zap"}},
		{"prompt", cmdPrompt, []string{"set", "zap", "--text", "x"}},
		{"template", cmdTemplate, []string{"set", "bug", "--text", "x"}},
		{"template", cmdTemplate, []string{"list", "--nope"}},
		{"roster", cmdRoster, []string{"--json", "zu viel"}},
		{"agents", cmdAgents, []string{"-h"}},
	}
	for _, call := range calls {
		if err := call.fn(call.args, env); !errors.Is(err, errDelegate) {
			t.Errorf("%s %v = %v, will Weitergabe", call.name, call.args, err)
		}
	}
}

func TestNumberAusPayload(t *testing.T) {
	if got := number(roster.Integer(7)); got != 7 {
		t.Fatalf("number = %d", got)
	}
	if got := number(roster.Nil()); got != 0 {
		t.Fatalf("number(null) = %d", got)
	}
}
