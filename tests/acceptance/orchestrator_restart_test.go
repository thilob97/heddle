package acceptance_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

const (
	orchMinute     = int64(60 * 1000)
	orchName       = "heddle-herdr-app-orchestrator"
	orchTeam       = "herdr-app"
	orchTestticket = "Testticket"
)

func orchTicketID(c *acceptance.Case) string {
	c.T.Helper()
	result := c.OK("new", orchTestticket, "--repo", c.DefaultRepo(), "--no-wake")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func orchSet(c *acceptance.Case, status, address string) {
	c.SetTerminals([]map[string]any{
		{"address": address, "name": orchName, "state": "live", "status": status},
	})
}

func orchDispatchEvents(c *acceptance.Case, tid string, count int, at int64) {
	if at == 0 {
		at = now()
	}
	rows := make([]acceptance.EventSeed, 0, count)
	for range count {
		rows = append(rows, acceptance.EventSeed{
			At: at, Kind: "dispatch", Ticket: tid, Actor: "orchestrator",
			Target: "zap", Text: "heddle/" + tid + "-test · /tmp/wt",
		})
	}
	c.AddEvents(rows)
}

func orchRoster(c *acceptance.Case) map[string]any {
	c.T.Helper()
	value := acceptance.DecodeAny(c, c.RosterConfig())
	data, _ := value.(map[string]any)
	return data
}

func orchCalls(c *acceptance.Case) []string {
	out := []string{}
	for _, call := range c.HCCalls("") {
		if len(call) > 0 {
			out = append(out, call[0])
		}
	}
	return out
}

func orchComment(c *acceptance.Case, tid string, at int64, text string) {
	c.AddEvents([]acceptance.EventSeed{{
		At: at, Kind: "comment", Ticket: tid, Actor: "orchestrator", Text: text,
	}})
}

func orchStartState(c *acceptance.Case) map[string]any {
	c.T.Helper()
	raw := c.Meta("orchestrator_start:" + orchTeam)
	if raw == "" {
		return nil
	}
	value := acceptance.DecodeAny(c, raw)
	data, _ := value.(map[string]any)
	return data
}

func orchAssertNoAttention(c *acceptance.Case, at int64) {
	c.T.Helper()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "inbox")
	c.NotContains(result.Stdout, "Start ohne Antwort")
}

func TestOrchRestart_zaehler_startet_beim_wecken_neu(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchDispatchEvents(c, tid, 5, 0)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator bitte")
	c.Contains(result.Stdout, "gestartet")
	calls := orchCalls(c)
	c.Contains(strings.Join(calls, ","), "kill")
	c.Contains(strings.Join(calls, ","), "run")
	c.True(orchIndexOf(calls, "kill") < orchIndexOf(calls, "run"), "kill nicht vor run: %v", calls)
	c.Equal(1, len(c.HCCalls("run")))
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t900", sends[0][1])
	restarts := c.EventsSince(mark, "orchestrator")
	c.Equal(1, len(restarts))
	c.Equal("neu gestartet", restarts[0].Text)
	c.Contains(restarts[0].Reason, "Zähler")
}

func TestOrchRestart_zaehler_unter_schwelle_weckt_normal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchDispatchEvents(c, tid, 4, 0)
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator bitte")
	c.Contains(result.Stdout, "geweckt")
	c.Equal(0, len(c.HCCalls("kill")))
	c.Equal(0, len(c.HCCalls("run")))
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t0", sends[0][1])
}

func TestOrchRestart_einstellung_dispatches_je_team(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("settings", "set", "orchestrator_dispatches", "2", "--from", "mensch")
	teams := acceptance.Objs(orchRoster(c), "teams")
	c.Equal(2, acceptance.Int(teams[0], "orchestrator", "dispatches"))

	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchDispatchEvents(c, tid, 2, 0)
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator bitte")
	c.Contains(result.Stdout, "gestartet")
	c.Equal(1, len(c.HCCalls("run")))

	c.OK("settings", "set", "orchestrator_dispatches", "1",
		"--team", orchTeam, "--from", "mensch")
	teams = acceptance.Objs(orchRoster(c), "teams")
	c.Equal(1, acceptance.Int(teams[0], "orchestrator", "dispatches"))
	result = c.Run("settings", "set", "orchestrator_dispatches", "1",
		"--team", "fehlt", "--from", "mensch")
	c.NotEqual(0, result.Code)
	result = c.Run("settings", "set", "max_sessions", "3",
		"--team", orchTeam, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "--team")
	result = c.Run("settings", "set", "orchestrator_dispatches", "101", "--from", "mensch")
	c.NotEqual(0, result.Code)
}

func TestOrchRestart_zaehler_null_schaltet_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("settings", "set", "orchestrator_dispatches", "0", "--from", "mensch")
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchDispatchEvents(c, tid, 5, 0)
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator bitte")
	c.Contains(result.Stdout, "geweckt")
	c.Equal(0, len(c.HCCalls("kill")))
}

func TestOrchRestart_leerlauf_startet_tick_neu(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchComment(c, tid, now()-31*orchMinute, "Stand")
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Orchestrator neu gestartet")
	runsCount := 0
	for _, name := range orchCalls(c) {
		if name == "run" {
			runsCount++
		}
	}
	c.Equal(1, runsCount)
	restarts := c.EventsSince(mark, "orchestrator")
	c.Equal(1, len(restarts))
	c.Contains(restarts[0].Reason, "Leerlauf")
}

func TestOrchRestart_leerlauf_schwelle_aus_einstellungen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("settings", "set", "orchestrator_idle_minutes", "10", "--from", "mensch")
	teams := acceptance.Objs(orchRoster(c), "teams")
	c.Equal(10, acceptance.Int(teams[0], "orchestrator", "idle_minutes"))
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	orchComment(c, tid, now()-9*orchMinute, "Stand")
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.ClearEvents()
	orchComment(c, tid, now()-11*orchMinute, "Stand")
	result := c.OK("tick")
	c.Contains(result.Stdout, "Orchestrator neu gestartet")
}

func TestOrchRestart_wartendes_ticket_sperrt_leerlauf(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	c.OK("comment", tid, "--from", "mensch", "--no-wake", "@orchestrator bitte ausformulieren")
	orchSet(c, "done", "t0")
	orchComment(c, tid, now()-31*orchMinute, "Stand")
	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Orchestrator bleibt")
	c.Contains(result.Stdout, tid)
	c.Equal(0, len(c.HCCalls("kill")))
	c.Equal(0, len(c.HCCalls("run")))
}

func TestOrchRestart_beschaeftigter_orchestrator_wird_nicht_gestartet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	orchSet(c, "working", "t0")
	orchComment(c, tid, now()-60*orchMinute, "Stand")
	c.ClearLog()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(0, len(c.HCCalls("kill")))
}

func TestOrchRestart_frische_ausgabe_verhindert_neustart(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetGets(map[string]any{"t0": map[string]any{"status_ms": now(), "created_ms": 1}})
	orchComment(c, tid, now()-31*orchMinute, "Stand")
	c.ClearLog()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(0, len(c.HCCalls("kill")))
}

func TestOrchRestart_schlafluecke_startet_nicht_neu_und_zaehlt_neu(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - 3*60*orchMinute)
	orchComment(c, tid, at-2*60*orchMinute, "Stand")
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Contains(result.Stdout, "Schlafzeit")
	c.NotContains(result.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))

	c.ClearLog()
	result = c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + orchMinute)}, "tick")
	c.NotContains(result.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
}

func TestOrchRestart_ohne_schlafluecke_leerlauf_startet_weiter(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Contains(result.Stdout, "Orchestrator neu gestartet")
	c.NotContains(result.Stdout, "Schlafzeit")
	c.Equal(1, len(c.HCCalls("run")))
	state := orchStartState(c)
	c.Equal(1, acceptance.Int(state, "attempt"))
	c.Equal("pending", acceptance.Str(state, "state"))
}

func TestOrchRestart_zweiter_versuch_nach_frist_genau_einmal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.ClearLog()
	first := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Contains(first.Stdout, "Orchestrator neu gestartet")
	c.Equal(1, len(c.HCCalls("run")))
	state := orchStartState(c)
	c.Equal(1, acceptance.Int(state, "attempt"))
	c.Equal("pending", acceptance.Str(state, "state"))

	c.ClearLog()
	early := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 4*orchMinute)}, "tick")
	c.NotContains(early.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))

	c.ClearLog()
	mark := c.Mark()
	late := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.Contains(late.Stdout, "Orchestrator neu gestartet")
	c.Equal(1, len(c.HCCalls("run")))
	restarts := c.EventsSince(mark, "orchestrator")
	c.Equal(1, len(restarts))
	c.Contains(restarts[0].Reason, "zweiter Versuch")
	state = orchStartState(c)
	c.Equal(2, acceptance.Int(state, "attempt"))
	c.Equal("pending", acceptance.Str(state, "state"))
	orchAssertNoAttention(c, at+6*orchMinute)
}

func TestOrchRestart_schlafluecke_nach_neustart_verlaengert_startfrist(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal(at, int64(acceptance.Int(orchStartState(c), "at")))

	wake := at + 60*orchMinute
	c.SetLastTick(at)
	c.ClearLog()
	mark := c.Mark()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake)}, "tick")
	c.Contains(result.Stdout, "Startfrist beginnt neu")
	c.NotContains(result.Stdout, "neu gestartet")
	c.NotContains(result.Stdout, "Start ohne Antwort")
	c.Equal(0, len(c.HCCalls("run")))
	state := orchStartState(c)
	c.Equal("pending", acceptance.Str(state, "state"))
	c.Equal(1, acceptance.Int(state, "attempt"))
	c.Equal(wake, int64(acceptance.Int(state, "at")))
	c.Equal(0, len(c.EventsSince(mark, "orchestrator")))
	orchAssertNoAttention(c, wake)
}

func TestOrchRestart_nach_schlafluecke_greift_zweiter_versuch_wieder(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	wake := at + 60*orchMinute
	c.SetLastTick(at)
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake)}, "tick")

	c.ClearLog()
	mark := c.Mark()
	late := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake + 6*orchMinute)}, "tick")
	c.Contains(late.Stdout, "Orchestrator neu gestartet")
	c.Equal(1, len(c.HCCalls("run")))
	restarts := c.EventsSince(mark, "orchestrator")
	c.Equal(1, len(restarts))
	c.Contains(restarts[0].Reason, "zweiter Versuch")
	state := orchStartState(c)
	c.Equal("pending", acceptance.Str(state, "state"))
	c.Equal(2, acceptance.Int(state, "attempt"))
	orchAssertNoAttention(c, wake+6*orchMinute)
}

func TestOrchRestart_zweiter_versuch_ohne_antwort_meldet_attention(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.Equal(2, len(c.HCCalls("run")))

	c.ClearLog()
	mark := c.Mark()
	failed := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 12*orchMinute)}, "tick")
	c.Contains(failed.Stdout, "Start ohne Antwort")
	c.Equal(0, len(c.HCCalls("run")))
	state := orchStartState(c)
	c.Equal("failed", acceptance.Str(state, "state"))
	c.True(acceptance.Get(state, "failed_at") != nil, "failed_at fehlt")
	reported := c.EventsSince(mark, "orchestrator")
	c.Equal(1, len(reported))
	c.Equal("Start ohne Antwort", reported[0].Text)
	c.Contains(reported[0].Reason, "zwei Startversuche")

	inbox := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 12*orchMinute)}, "inbox")
	c.Contains(inbox.Stdout, "Start ohne Antwort")
	status := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 12*orchMinute)},
		"orchestrator", "status")
	c.Contains(status.Stdout, "Start ohne Antwort")
	c.NotContains(status.Stdout, "idle")

	c.ClearLog()
	later := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 60*orchMinute)}, "tick")
	c.NotContains(later.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
}

func TestOrchRestart_antwort_vor_schlafluecke_geht_nicht_verloren(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal("pending", acceptance.Str(orchStartState(c), "state"))
	c.OK("settings", "set", "orchestrator_idle_minutes", "0", "--from", "mensch")
	orchComment(c, tid, at+2*orchMinute, "")
	c.SetLastTick(at + orchMinute)
	wake := at + 60*orchMinute
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake)}, "tick")
	c.Contains(result.Stdout, "antwortet wieder")
	c.NotContains(result.Stdout, "Startfrist beginnt neu")
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	c.Equal(0, len(c.HCCalls("run")))

	c.ClearLog()
	later := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake + 6*orchMinute)}, "tick")
	c.NotContains(later.Stdout, "zweiter Versuch")
	c.NotContains(later.Stdout, "Start ohne Antwort")
	c.Equal(0, len(c.HCCalls("run")))
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	orchAssertNoAttention(c, wake+6*orchMinute)
}

func TestOrchRestart_antwort_vor_schlafluecke_setzt_leerlauf_zurueck(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal("pending", acceptance.Str(orchStartState(c), "state"))
	orchComment(c, tid, at+2*orchMinute, "")
	c.SetLastTick(at + orchMinute)
	wake := at + 60*orchMinute
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake)}, "tick")
	c.Contains(result.Stdout, "antwortet wieder")
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	c.Equal(0, len(c.HCCalls("run")))
	reset, err := strconv.ParseInt(strings.TrimSpace(c.Meta("orchestrator_idle_reset:"+orchTeam)), 10, 64)
	if err != nil {
		c.T.Fatalf("idle_reset: %v", err)
	}
	c.Equal(wake, reset)

	c.ClearLog()
	mark := c.Mark()
	later := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(wake + 5*orchMinute)}, "tick")
	c.NotContains(later.Stdout, "Leerlauf")
	c.NotContains(later.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(c.EventsSince(mark, "orchestrator")))
	orchAssertNoAttention(c, wake+5*orchMinute)
}

func TestOrchRestart_antwort_nach_neustart_verhindert_zweiten_start(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal("pending", acceptance.Str(orchStartState(c), "state"))
	orchComment(c, tid, at+2*orchMinute, "")
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.NotContains(result.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	orchAssertNoAttention(c, at+6*orchMinute)
}

func TestOrchRestart_arbeitsstatus_nach_neustart_gilt_als_antwort(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal("pending", acceptance.Str(orchStartState(c), "state"))
	orchSet(c, "working", "t0")
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.NotContains(result.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	orchAssertNoAttention(c, at+6*orchMinute)
}

func TestOrchRestart_lesedurchlauf_ohne_ereignis_gilt_als_antwort(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal("t900", acceptance.Str(orchStartState(c), "terminal"))

	c.SetTerminals([]map[string]any{
		{"address": "t900", "name": orchName, "state": "live", "status": "done"},
	})
	c.SetGets(map[string]any{"t900": map[string]any{
		"turn": 1, "status_ms": at + orchMinute, "created_ms": at,
	}})
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.Contains(result.Stdout, "antwortet wieder")
	c.NotContains(result.Stdout, "neu gestartet")
	c.Equal(0, len(c.HCCalls("run")))
	c.True(orchStartState(c) == nil, "Startzustand blieb")
	orchAssertNoAttention(c, at+6*orchMinute)
}

func TestOrchRestart_start_ohne_bearbeitung_bleibt_retry_und_fail(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal("t900", acceptance.Str(orchStartState(c), "terminal"))
	c.SetTerminals([]map[string]any{
		{"address": "t900", "name": orchName, "state": "live", "status": "idle"},
	})
	c.SetGets(map[string]any{"t900": map[string]any{
		"turn": 1, "status": "idle", "status_ms": at, "created_ms": at,
	}})

	c.ClearLog()
	retry := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.Contains(retry.Stdout, "zweiter Versuch")
	c.Equal(1, len(c.HCCalls("run")))

	c.ClearLog()
	failed := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 12*orchMinute)}, "tick")
	c.Contains(failed.Stdout, "Start ohne Antwort")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal("failed", acceptance.Str(orchStartState(c), "state"))
}

func TestOrchRestart_done_des_alten_terminals_zaehlt_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	at := now()
	tid := orchTicketID(c)
	orchSet(c, "done", "t0")
	c.SetLastTick(at - orchMinute)
	orchComment(c, tid, at-31*orchMinute, "Stand")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at)}, "tick")
	c.Equal("t900", acceptance.Str(orchStartState(c), "terminal"))
	c.SetGets(map[string]any{
		"t0": map[string]any{
			"turn": 5, "status": "done", "status_ms": at + orchMinute, "created_ms": 1,
		},
		"t900": map[string]any{"turn": 1, "status": "idle"},
	})
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(at + 6*orchMinute)}, "tick")
	c.Contains(result.Stdout, "zweiter Versuch")
	c.Equal(1, len(c.HCCalls("run")))
}

// indexOf liefert die erste Position eines Werts oder -1.
func orchIndexOf(values []string, wanted string) int {
	for position, value := range values {
		if value == wanted {
			return position
		}
	}
	return -1
}
