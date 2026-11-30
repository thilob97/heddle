package acceptance_test

import (
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

func TestEvents_json_liest_verlauf_mit_limit_und_ticketfilter(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Ereignis", repo, "")
	c.OK("comment", tid, "--from", "zap", "--no-wake", "Hallo")

	all := acc.DecodeJSON[[]map[string]any](c, c.OK("events", "--json"))
	kinds := map[string]bool{}
	var lastAt int64
	for i, row := range all {
		at := int64(acc.Int(row, "at"))
		if i > 0 && at < lastAt {
			t.Fatalf("Ereignisse nicht aufsteigend: %d nach %d", at, lastAt)
		}
		lastAt = at
		kinds[acc.Str(row, "kind")] = true
		ticket := acc.Str(row, "ticket")
		if ticket != tid && ticket != "" {
			t.Fatalf("unexpected ticket %q", ticket)
		}
	}
	for _, kind := range []string{"created", "comment"} {
		if !kinds[kind] {
			t.Fatalf("Ereignis %q fehlt in %v", kind, kinds)
		}
	}

	one := acc.DecodeJSON[[]map[string]any](c, c.OK("events", tid, "--json"))
	if len(one) == 0 {
		t.Fatal("keine Ereignisse für das Ticket")
	}
	for _, row := range one {
		if acc.Str(row, "ticket") != tid {
			t.Fatalf("ticket = %q, want %q", acc.Str(row, "ticket"), tid)
		}
	}
	last := one[len(one)-1]
	if acc.Str(last, "kind") != "comment" || acc.Str(last, "text") != "Hallo" {
		t.Fatalf("letztes Ereignis = %v", last)
	}

	newest := acc.DecodeJSON[[]map[string]any](c, c.OK("events", "--json", "--limit", "1"))
	if len(newest) != 1 || acc.Str(newest[0], "kind") != "comment" {
		t.Fatalf("--limit 1 = %v", newest)
	}

	text := c.OK("events")
	if !strings.Contains(text.Stdout, tid) || !strings.Contains(text.Stdout, "comment") {
		t.Fatalf("Textausgabe ohne Ticket/Kind:\n%s", text.Stdout)
	}

	bad := c.Fail("events", "--limit", "x")
	if bad.Code != 2 {
		t.Fatalf("--limit x: Exit %d, want 2\n%s", bad.Code, bad.Combined())
	}
}
