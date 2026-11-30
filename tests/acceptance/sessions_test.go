package acceptance_test

import (
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// sessDoingTicket legt ein Ticket in Arbeit mit einer laufenden Session an.
func sessDoingTicket(t *testing.T, c *acc.Case, status string, started *int64) (string, string) {
	t.Helper()
	result := c.OK("new", "Testticket", "--repo", c.DefaultRepo(), "--no-wake")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	tid := strings.TrimSpace(lines[len(lines)-1])
	name := "heddle-herdr-app-zap-" + strings.ToLower(tid)
	startedAt := acc.Now()
	if started != nil {
		startedAt = *started
	}
	c.PatchTicket(tid, map[string]any{
		"status":   status,
		"assignee": "zap",
		"worktree": c.Tmp,
		"sessions": []any{map[string]any{
			"agent": "zap", "name": name, "terminal": "t5", "started_at": startedAt,
		}},
	})
	return tid, name
}

// sessFinished meldet eine beendete Session über die Stubs.
func sessFinished(c *acc.Case, name, address string, code int, reason string, at *int64, text string) {
	c.SetTerminals([]map[string]any{{
		"address": address, "name": name, "state": "finished",
		"exit_code": code, "reason": reason,
	}})
	finishedAt := acc.Now()
	if at != nil {
		finishedAt = *at
	}
	c.SetGets(map[string]any{
		address: map[string]any{
			"state": "finished", "exit_code": code, "reason": reason,
			"finished_ms": finishedAt,
		},
	})
	c.SetReads(map[string]string{address: text})
}

func sessEnded(c *acc.Case, mark int) []acc.Event {
	return c.EventsSince(mark, "session_ended")
}

func sessAttention(c *acc.Case) []map[string]any {
	return c.Attention()
}

func TestSessions_exit_null_beendet_session_und_schreibt_ereignis(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid, name := sessDoingTicket(t, c, "doing", nil)
	sessFinished(c, name, "t5", 0, "exit", nil, "fertig\nletzte Zeile\n")
	mark := c.Mark()

	result := c.OK("tick")

	c.Contains(result.Stdout, tid+": Session "+name+" beendet")
	rows := sessEnded(c, mark)
	c.Equal(1, len(rows))
	c.Equal(tid, rows[0].Ticket)
	c.Equal(name, rows[0].Target)
	c.Contains(rows[0].Reason, "Exit 0")
	c.Contains(rows[0].Reason, "Ende ")
	c.Contains(rows[0].Text, "letzte Zeile")

	attention := sessAttention(c)
	c.Equal(1, len(attention))
	c.Contains(acc.Str(attention[0], "text"), "beendet:")
	c.Contains(acc.Str(attention[0], "text"), "Exit 0")
	stall := acc.Obj(c.Ticket(tid), "stall")
	c.Equal("doing", acc.Str(stall, "rule"))
	c.True(acc.Bool(stall, "attention"), "stall.attention falsch")
	c.Contains(acc.Str(stall, "reason"), "beendet:")

	shown := c.OK("show", tid).Stdout
	c.Contains(shown, "## Beendete Sessions")
	c.Contains(shown, name)
	c.Contains(shown, "Exit 0")
	c.Contains(shown, "letzte Zeile")
}

func TestSessions_absturz_mit_exitcode_und_grund(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, name := sessDoingTicket(t, c, "doing", nil)
	sessFinished(c, name, "t5", 129, "killed", nil, "")
	mark := c.Mark()

	c.OK("tick")

	rows := sessEnded(c, mark)
	c.Equal(1, len(rows))
	c.Contains(rows[0].Reason, "Exit 129")
	c.Contains(rows[0].Reason, "Grund killed")
}

func TestSessions_fehlstart_session_nie_sichtbar(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, name := sessDoingTicket(t, c, "doing", nil)
	c.SetTerminals([]map[string]any{})
	mark := c.Mark()

	result := c.OK("tick")

	c.Contains(result.Stdout, "Fehlstart")
	rows := sessEnded(c, mark)
	c.Equal(1, len(rows))
	c.Equal(name, rows[0].Target)
	c.Contains(rows[0].Reason, "Fehlstart: Session nie sichtbar")
	c.Equal(0, len(c.HCCalls("get")))
	c.Equal(0, len(c.HCCalls("read")))
	c.Contains(acc.Str(sessAttention(c)[0], "text"), "beendet:")
}

func TestSessions_seen_live_dann_verschwunden_wird_als_beendet_gemeldet(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid, name := sessDoingTicket(t, c, "doing", nil)
	c.SetTerminals([]map[string]any{
		{"address": "t5", "name": name, "state": "live", "status": "working"},
	})
	c.OK("tick")
	c.True(acc.Bool(c.Ticket(tid), "sessions", 0, "seen_live"), "seen_live fehlt")

	c.SetTerminals([]map[string]any{})
	mark := c.Mark()
	c.ClearLog()
	result := c.OK("tick")

	c.Contains(result.Stdout, "beendet:")
	rows := sessEnded(c, mark)
	c.Equal(1, len(rows))
	c.Equal(name, rows[0].Target)
	c.Contains(rows[0].Reason, "Verschwunden ohne Abschlusszeile")
	c.NotContains(rows[0].Reason, "Fehlstart")
	c.True(acc.Obj(c.Ticket(tid), "sessions", 0, "ended") != nil, "ended fehlt")
	attention := sessAttention(c)
	c.Equal(1, len(attention))
	c.Contains(acc.Str(attention[0], "text"), "beendet:")
	c.Equal(0, len(c.HCCalls("get")))
	c.Equal(0, len(c.HCCalls("read")))

	mark = c.Mark()
	c.OK("tick")
	c.Equal(0, len(sessEnded(c, mark)))
}

func TestSessions_zweiter_tick_schreibt_kein_zweites_ereignis(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, name := sessDoingTicket(t, c, "doing", nil)
	sessFinished(c, name, "t5", 0, "exit", nil, "")
	c.OK("tick")
	mark := c.Mark()

	c.OK("tick")

	c.Equal(0, len(sessEnded(c, mark)))
}

func TestSessions_dry_run_schreibt_nichts(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid, name := sessDoingTicket(t, c, "doing", nil)
	sessFinished(c, name, "t5", 0, "exit", nil, "")
	mark := c.Mark()

	result := c.OK("tick", "--dry-run")

	c.Contains(result.Stdout, "geplant: session_ended")
	c.Equal(0, len(sessEnded(c, mark)))
	c.True(acc.Get(c.Ticket(tid), "sessions", 0, "ended") == nil, "ended gesetzt")
}

func TestSessions_letzte_zeilen_sind_begrenzt_und_genannt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, name := sessDoingTicket(t, c, "doing", nil)
	lines := make([]string, 0, 40)
	for index := range 40 {
		lines = append(lines, "zeile-"+pad2(index))
	}
	sessFinished(c, name, "t5", 0, "exit", nil, strings.Join(lines, "\n"))
	mark := c.Mark()

	c.OK("tick")

	body := sessEnded(c, mark)[0].Text
	c.NotContains(body, "zeile-00")
	c.Contains(body, "zeile-39")
	c.Contains(body, "gekürzt: hc read")
}

func TestSessions_dispatch_startet_bei_beendeter_session_neu(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kurzer Titel", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--repo", repo,
		"--body", "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n",
		"--from", "mensch")
	c.SetLive(map[string]string{})
	c.OK("dispatch", tid, "--from", "mensch")
	name := acc.Str(c.Ticket(tid), "sessions", 0, "name")
	sessFinished(c, name, "t900", 0, "exit", nil, "")
	mark := c.Mark()

	c.ClearLog()
	result := c.OK("dispatch", tid, "--from", "mensch")

	c.Contains(result.Stdout, "verteilt")
	c.NotContains(result.Stdout, "lief schon")
	c.Equal(1, len(c.HCCalls("run")))
	rows := sessEnded(c, mark)
	c.Equal(1, len(rows))
	c.Equal(name, rows[0].Target)
	ticket := c.Ticket(tid)
	c.Equal(1, len(acc.List(ticket, "sessions")))
	c.True(acc.Get(ticket, "sessions", 0, "ended") == nil, "ended gesetzt")
}

// pad2 formatierte zweistellige Zahlen für die Zeilen-Fixture.
func pad2(number int) string {
	if number < 10 {
		return "0" + itoa(number)
	}
	return itoa(number)
}
