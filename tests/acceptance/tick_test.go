package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

const minute = int64(60 * 1000)

func darwinOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("launchd nur auf macOS")
	}
}

func linuxOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("systemd nur auf Linux")
	}
}

func windowsOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("Aufgabenplanung nur auf Windows")
	}
}

func now() int64 { return acceptance.Now() }

func ago(minutes float64) int64 { return acceptance.Ago(minutes) }

// newTicket legt ein Ticket an und patcht Felder wie TickCase.new_ticket.
func newTicket(c *acceptance.Case, status, assignee string, worktree bool, fields map[string]any) string {
	c.T.Helper()
	result := c.OK("new", "Testticket", "--repo", c.DefaultRepo(), "--no-wake")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	tid := strings.TrimSpace(lines[len(lines)-1])
	values := map[string]any{
		"status": status,
		"base":   "main",
		"branch": "heddle/" + tid + "-test",
	}
	if assignee == "" {
		values["assignee"] = nil
	} else {
		values["assignee"] = assignee
	}
	if worktree {
		folder := c.Path("wt-" + tid)
		if err := os.MkdirAll(folder, 0o777); err != nil {
			c.T.Fatalf("Worktree-Ordner: %v", err)
		}
		values["worktree"] = folder
	}
	for key, value := range fields {
		values[key] = value
	}
	c.PatchTicket(tid, values)
	return tid
}

// commentAt schreibt einen Kommentar und setzt seinen Zeitstempel.
func commentAt(c *acceptance.Case, tid, author, text string, at int64) map[string]any {
	c.T.Helper()
	c.OK("comment", tid, "--from", author, "--no-wake", text)
	ticket := c.Ticket(tid)
	comments := acceptance.List(ticket, "comments")
	last := comments[len(comments)-1].(map[string]any)
	last["at"] = at
	c.PatchTicket(tid, map[string]any{"comments": comments})
	return last
}

func runs(c *acceptance.Case) []string {
	out := []string{}
	for _, call := range c.HCCalls("run") {
		out = append(out, strings.Join(call, " "))
	}
	return out
}

func lastSession(c *acceptance.Case, tid string) string {
	sessions := acceptance.List(c.Ticket(tid), "sessions")
	return acceptance.Str(sessions[len(sessions)-1], "name")
}

func liveSession(c *acceptance.Case, tid, agent, address string) string {
	if agent == "" {
		agent = "zap"
	}
	if address == "" {
		address = "t5"
	}
	name := "heddle-herdr-app-" + agent + "-" + strings.ToLower(tid)
	c.PatchTicket(tid, map[string]any{
		"sessions": []any{map[string]any{
			"agent": agent, "terminal": address, "name": name, "started_at": now(),
		}},
	})
	c.SetLive(map[string]string{name: address})
	return name
}

func endedSession(c *acceptance.Case, tid, agent string, at int64, code int) string {
	if agent == "" {
		agent = "zap"
	}
	name := "heddle-herdr-app-" + agent + "-" + strings.ToLower(tid)
	if at == 0 {
		at = ago(5)
	}
	c.PatchTicket(tid, map[string]any{
		"sessions": []any{map[string]any{
			"agent":      agent,
			"terminal":   "t5",
			"name":       name,
			"started_at": ago(30),
			"seen_live":  true,
			"ended": map[string]any{
				"at": at, "code": code, "reason": "exit", "terminal": "t5",
			},
		}},
	})
	return name
}

func blockedPair(c *acceptance.Case, age float64) (blocker, tid string, blockerAt int64) {
	blocker = newTicket(c, "review", "zap", true, nil)
	blockerAt = ago(age)
	c.PatchTicket(blocker, map[string]any{"updated_at": blockerAt})
	tid = newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{blocker}})
	return blocker, tid, blockerAt
}

func tickAlerts(c *acceptance.Case) []map[string]any {
	out := []map[string]any{}
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		if strings.HasPrefix(acceptance.Str(row, "id"), "attention:tick:") {
			out = append(out, row)
		}
	}
	return out
}

func jsonValue(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	return acceptance.DecodeText(t, string(data))
}

func lines(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// ------------------------------------------------------------------ Regel 1

func TestTick_regel1_doing_ohne_session_weckt_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	commentAt(c, tid, "zap", "erster Stand", ago(20))
	c.PatchTicket(tid, map[string]any{"updated_at": ago(11)})
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "@zap")
	c.Contains(result.Stdout, "letzter Verlauf")
	c.Equal(1, len(runs(c)))
	c.Contains(runs(c)[0], "heddle-herdr-app-zap-")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("doing", acceptance.Str(stall, "rule"))
	c.Equal("zap", acceptance.Str(stall, "agent"))
	c.Equal(1, acceptance.Int(stall, "attempts"))
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"gestartet"}, texts)
}

func TestTick_regel1_ohne_zustaendigen_oder_mit_mensch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "", true, nil)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(30)})
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")

	tid = newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(30), "waiting": []any{"mensch"}})
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
}

func TestTick_regel1_schwelle_aus_einstellungen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(6)})
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.OK("settings", "set", "tick_doing_minutes", "5", "--from", "mensch")
	data := acceptance.DecodeAny(c, c.RosterConfig()).(map[string]any)
	c.Equal(5, acceptance.Int(data, "tick_doing_minutes"))
	c.Contains(c.OK("tick").Stdout, "Regel 1 (doing)")
	c.Equal(1, len(runs(c)))
}

func TestTick_regel1_zu_frisch_ist_keine_aktion(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(2)})
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
	c.Equal(0, len(runs(c)))
}

func TestTick_beendete_session_nach_entstoerung_sofort_gemeldet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	name := liveSession(c, tid, "zap", "t5")
	c.SetTerminals([]map[string]any{
		{"address": "t5", "name": name, "state": "finished", "exit_code": 0, "reason": "exit"},
	})
	c.SetGets(map[string]any{
		"t5": map[string]any{"state": "finished", "exit_code": 0, "reason": "exit", "finished_ms": now()},
	})
	c.SetReads(map[string]string{"t5": "letzte Zeile\n"})
	c.OK("tick")
	c.True(acceptance.Bool(c.Ticket(tid), "stall", "attention"), "attention fehlt")

	c.OK("comment", tid, "--from", "zap", "--no-wake", "kurz notiert")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall blieb")

	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "beendet:")
	c.Contains(result.Stdout, name)
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"attention"}, texts)
	attention := c.Attention()
	c.Equal(1, len(attention))
	c.Contains(acceptance.Str(attention[0], "text"), "beendet:")
	c.Contains(acceptance.Str(attention[0], "text"), "Exit 0")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("doing", acceptance.Str(stall, "rule"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Equal(0, len(runs(c)))

	c.OK("tick")
	c.Equal(1, len(c.EventsSince(mark, "tick")))
}

func TestTick_beendete_session_wartet_auf_mensch_ohne_sofortmeldung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, map[string]any{"waiting": []any{"mensch"}})
	endedSession(c, tid, "zap", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
	c.Equal(0, len(c.EventsSince(mark, "tick")))
	c.Equal(0, len(c.Attention()))
	c.Equal(0, len(runs(c)))
}

func TestTick_beendete_session_mit_zustaendigem_mensch_ohne_sofortmeldung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "mensch", true, nil)
	endedSession(c, tid, "mensch", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
	c.Equal(0, len(c.EventsSince(mark, "tick")))
	c.Equal(0, len(c.Attention()))
	c.Equal(0, len(runs(c)))
}

func TestTick_beendete_session_mit_offenem_blocker_meldet_blocked(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker := newTicket(c, "review", "zap", true, nil)
	c.PatchTicket(blocker, map[string]any{"updated_at": ago(45)})
	tid := newTicket(c, "doing", "zap", true, map[string]any{"blocked_by": []any{blocker}})
	endedSession(c, tid, "zap", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 5 (blocked)")
	c.NotContains(result.Stdout, "Regel 1 (doing)")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("blocked", acceptance.Str(stall, "rule"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Contains(acceptance.Str(stall, "reason"), blocker)
	rows := c.EventsSince(mark, "tick")
	c.Equal(1, len(rows))
	c.True(strings.HasPrefix(rows[0].Reason, "Regel 5 (blocked):"), "reason: %s", rows[0].Reason)
	c.Equal(0, len(runs(c)))
}

func TestTick_beendete_session_ohne_zustaendigen_meldet_orchestrator(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "", true, nil)
	name := endedSession(c, tid, "zap", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "beendet:")
	c.Contains(result.Stdout, name)
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"attention"}, texts)
	attention := c.Attention()
	c.Equal(1, len(attention))
	c.Equal("orchestrator", acceptance.Str(attention[0], "agent"))
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("orchestrator", acceptance.Str(stall, "agent"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Equal(0, len(runs(c)))

	c.OK("tick")
	c.Equal(1, len(c.EventsSince(mark, "tick")))
	c.Equal(attention, c.Attention())
}

func TestTick_beendete_session_ohne_sonderzustand_sofort_gemeldet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	name := endedSession(c, tid, "zap", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "beendet:")
	c.Contains(result.Stdout, name)
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"attention"}, texts)
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("doing", acceptance.Str(stall, "rule"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Equal(0, len(runs(c)))
}

func TestTick_regel1_weckt_nach_frist_trotz_beendeter_aelterer_session(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	endedSession(c, tid, "zap", ago(30), 0)
	current := "heddle-herdr-app-zap-" + strings.ToLower(tid) + "-2"
	ticket := c.Ticket(tid)
	sessions := acceptance.List(ticket, "sessions")
	sessions = append(sessions, map[string]any{
		"agent": "zap", "terminal": "t9", "name": current,
		"started_at": ago(11), "seen_live": true,
	})
	c.PatchTicket(tid, map[string]any{"sessions": sessions, "updated_at": ago(11)})
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": current, "state": "live", "status": "idle"},
	})
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "@zap")
	c.Equal(1, len(runs(c)))
	c.Contains(runs(c)[0], "heddle-herdr-app-zap-")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))
}

func TestTick_regel1_weckt_nach_sofortmeldung_wieder(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	endedSession(c, tid, "zap", 0, 0)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(20)})
	c.OK("tick")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("doing", acceptance.Str(stall, "rule"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")

	c.PatchTicket(tid, map[string]any{"updated_at": ago(11)})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.NotContains(result.Stdout, "attention")
	c.Equal(1, len(runs(c)))
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"gestartet"}, texts)
	stall = acceptance.Obj(c.Ticket(tid), "stall")
	c.False(acceptance.Bool(stall, "attention"), "attention blieb")
	c.Equal(1, acceptance.Int(stall, "attempts"))
}

// ------------------------------------------------------------------ Regel 2

func TestTick_regel2_unbeantwortete_erwaehnung_startet_agenten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "mensch", "@zap bitte übernehmen", ago(6))
	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 2 (mention)")
	c.Equal(1, len(runs(c)))
	c.Contains(runs(c)[0], "heddle-herdr-app-zap-")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("mention", acceptance.Str(stall, "rule"))
	c.Equal("zap", acceptance.Str(stall, "agent"))
}

func TestTick_regel2_antwortet_keine_aktion(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "mensch", "@zap bitte übernehmen", ago(9))
	commentAt(c, tid, "zap", "mache ich", ago(6))
	liveSession(c, tid, "zap", "t5")
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(0, len(runs(c)))
}

// ------------------------------------------------------------------ Regel 3

func TestTick_regel3_prueferwunsch_startet_reviewer(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "zap", "@ada bitte prüfen", ago(7))
	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 3 (review)")
	c.Equal(1, len(runs(c)))
	c.Contains(runs(c)[0], "heddle-herdr-app-ada-")
	c.Equal("ada", acceptance.Str(c.Ticket(tid), "stall", "agent"))
}

func TestTick_regel3_mit_urteil_keine_aktion(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "zap", "@ada bitte prüfen", ago(9))
	c.PatchTicket(tid, map[string]any{
		"verdict": map[string]any{"state": "pass", "by": "ada", "head": "abc",
			"at": ago(4), "summary": "gut"},
	})
	liveSession(c, tid, "zap", "t5")
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(0, len(runs(c)))
}

// ------------------------------------------------------------------ Regel 4

func TestTick_regel4_todo_weckt_orchestrator(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 4 (todo)")
	c.Equal(1, len(runs(c)))
	c.Contains(runs(c)[0], "heddle-herdr-app-orchestrator")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal("orchestrator", acceptance.Str(stall, "agent"))
	c.False(acceptance.Bool(stall, "attention"), "attention gesetzt")
}

func TestTick_regel4_voll_startet_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	newTicket(c, "todo", "zap", true, nil)
	live := map[string]string{}
	for index := 8; index < 12; index++ {
		live["heddle-herdr-app-a-t"+itoa(index)] = "t" + itoa(index)
	}
	c.SetLive(live)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "unterdrückt: voll")
	c.Equal(0, len(runs(c)))
	c.True(acceptance.Get(c.Ticket("T-1"), "stall") == nil, "stall gesetzt")
	c.Equal(0, len(c.EventsSince(mark, "tick")))
}

// -------------------------------------------------------------- Regel 5 und 6

func TestTick_regel5_alter_blocker_ist_attention(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker, tid, blockerAt := blockedPair(c, 45)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 5 (blocked)")
	c.Contains(result.Stdout, "attention")
	c.Equal(0, len(c.HCCalls("send")))
	c.Equal(0, len(runs(c)))
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Equal("zap", acceptance.Str(stall, "agent"))
	c.Contains(acceptance.Str(stall, "reason"), blocker)
	c.Contains(acceptance.Str(stall, "reason"), "review")
	c.Contains(acceptance.Str(stall, "reason"), "45")
	rows := c.EventsSince(mark, "tick")
	c.Equal(1, len(rows))
	c.True(strings.HasPrefix(rows[0].Reason, "Regel 5 (blocked):"), "reason: %s", rows[0].Reason)

	attention := c.Attention()
	c.Equal(1, len(attention))
	c.True(strings.HasPrefix(acceptance.Str(attention[0], "text"), "stockt seit "), "text: %s",
		acceptance.Str(attention[0], "text"))
	c.Equal("zap", acceptance.Str(attention[0], "agent"))
	c.Equal(blockerAt, int64(acceptance.Int(attention[0], "since")))
	c.Contains(acceptance.Str(attention[0], "text"), "offene Blocker")
}

func TestTick_junger_blocker_ist_keine_aktion(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker := newTicket(c, "review", "zap", true, nil)
	c.PatchTicket(blocker, map[string]any{"updated_at": ago(5)})
	tid := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{blocker}})
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
}

func TestTick_junger_blocker_loest_alten_stillstand(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker, tid, _ := blockedPair(c, 45)
	c.PatchTicket(blocker, map[string]any{"updated_at": ago(5)})
	c.PatchTicket(tid, map[string]any{"stall": map[string]any{
		"rule": "blocked", "since": ago(45), "attempts": 0, "last_attempt": 0,
		"attention": true, "reason": "offene Blocker: alt", "agent": "zap",
	}})
	result := c.OK("tick")
	c.Contains(result.Stdout, "gelöst")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall blieb")
}

func TestTick_regel5_verkettete_todos_sind_kein_falschalarm(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	first := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(first, map[string]any{"updated_at": now()})
	second := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{first}})
	third := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{second}})
	mark := c.Mark()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.True(acceptance.Get(c.Ticket(second), "stall") == nil, "stall an second")
	c.True(acceptance.Get(c.Ticket(third), "stall") == nil, "stall an third")
	c.Equal(0, len(c.EventsSince(mark, "tick")))
	c.OK("index")
	c.Equal(0, len(c.Attention()))
}

func TestTick_regel5_stockendes_glied_erzeugt_genau_einen_eintrag(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker := newTicket(c, "doing", "zap", true, nil)
	liveSession(c, blocker, "zap", "t5")
	c.PatchTicket(blocker, map[string]any{"updated_at": ago(45)})
	tid := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{blocker}})
	third := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{tid}})
	c.Contains(c.OK("tick").Stdout, "Regel 5 (blocked)")
	attention := c.Attention()
	var tickets []string
	for _, row := range attention {
		tickets = append(tickets, acceptance.Str(row, "ticket"))
	}
	c.Equal([]string{tid}, tickets)
	c.Contains(acceptance.Str(c.Ticket(tid), "stall", "reason"), blocker)
	c.True(acceptance.Get(c.Ticket(third), "stall") == nil, "stall an third")
}

func TestTick_regel5_loest_bestehende_falschalarme(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	first := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(first, map[string]any{"updated_at": now()})
	second := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{first}})
	third := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{second}})
	for _, tid := range []string{second, third} {
		c.PatchTicket(tid, map[string]any{"stall": map[string]any{
			"rule": "blocked", "since": ago(120), "attempts": 0, "last_attempt": 0,
			"attention": true,
			"reason":    "offene Blocker: " + first + " (todo) seit 120 Min.",
			"agent":     "zap",
		}})
	}
	c.OK("index")
	c.Equal(2, len(c.Attention()))
	result := c.OK("tick")
	c.Contains(result.Stdout, "gelöst")
	c.True(acceptance.Get(c.Ticket(second), "stall") == nil, "stall an second")
	c.True(acceptance.Get(c.Ticket(third), "stall") == nil, "stall an third")
	c.Equal(0, len(c.Attention()))
}

func TestTick_regel5_draft_blocker_meldet_nach_schwelle(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	blocker := newTicket(c, "draft", "zap", true, nil)
	c.PatchTicket(blocker, map[string]any{"updated_at": ago(45)})
	tid := newTicket(c, "todo", "zap", true, map[string]any{"blocked_by": []any{blocker}})
	c.Contains(c.OK("tick").Stdout, "Regel 5 (blocked)")
	var tickets []string
	for _, row := range c.Attention() {
		tickets = append(tickets, acceptance.Str(row, "ticket"))
	}
	c.Equal([]string{tid}, tickets)
	c.Contains(acceptance.Str(c.Ticket(tid), "stall", "reason"), "draft")
}

func TestTick_regel6_zweiter_versuch_ist_attention(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{
		"updated_at": ago(40),
		"stall": map[string]any{
			"rule": "doing", "since": ago(40), "attempts": 2, "last_attempt": ago(20),
			"attention": false,
			"reason":    "keine Aktivität seit 40 Min.; letzter Verlauf: keine Kommentare",
			"agent":     "zap",
		},
	})
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 6 (doing)")
	c.Contains(result.Stdout, "attention")
	c.Equal(0, len(runs(c)))
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Equal(2, acceptance.Int(stall, "attempts"))
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"attention"}, texts)
	attention := c.Attention()
	c.Equal(1, len(attention))
	c.Equal("zap", acceptance.Str(attention[0], "agent"))
}

func TestTick_zweiter_fehlstart_sofort_attention(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"stall": map[string]any{
		"rule": "todo", "since": ago(10), "attempts": 1, "last_attempt": ago(6),
		"attention": false,
		"reason":    "todo ohne Blocker und Session seit 10 Min.",
		"agent":     "orchestrator",
	}})
	result := c.OKEnv(map[string]string{"HC_RUN_FAIL": "1"}, "tick")
	c.Contains(result.Stdout, "attention")
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	c.Equal(2, acceptance.Int(stall, "attempts"))
	c.True(acceptance.Bool(stall, "attention"), "attention fehlt")
	c.Contains(acceptance.Str(stall, "reason"), "Start fehlgeschlagen")
}

func TestTick_verschwundene_session_sofort_statt_zweitem_versuch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"updated_at": ago(11)})
	c.Contains(c.OK("tick").Stdout, "Regel 1 (doing)")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))

	c.SetLive(map[string]string{lastSession(c, tid): "t9"})
	mark := c.Mark()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))
	c.Equal(0, len(c.EventsSince(mark, "tick")))

	c.SetLive(map[string]string{})
	mark = c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Regel 1 (doing)")
	c.Contains(result.Stdout, "beendet:")
	c.Contains(result.Stdout, "Verschwunden ohne Abschlusszeile")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))
	var texts []string
	for _, row := range c.EventsSince(mark, "tick") {
		texts = append(texts, row.Text)
	}
	c.Equal([]string{"attention"}, texts)

	before := len(runs(c))
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(before, len(runs(c)))
	attention := c.Attention()
	c.Equal(1, len(attention))
	c.Equal("zap", acceptance.Str(attention[0], "agent"))
}

func TestTick_regel6_ueberlebt_lebende_session_bei_erwaehnung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "mensch", "@zap bitte übernehmen", ago(6))
	c.Contains(c.OK("tick").Stdout, "Regel 2 (mention)")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))

	c.SetLive(map[string]string{lastSession(c, tid): "t9"})
	mark := c.Mark()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(1, acceptance.Int(c.Ticket(tid), "stall", "attempts"))
	c.Equal(0, len(c.EventsSince(mark, "tick")))

	c.SetLive(map[string]string{})
	stall := acceptance.Obj(c.Ticket(tid), "stall")
	stall["last_attempt"] = ago(6)
	c.PatchTicket(tid, map[string]any{"stall": stall})
	c.Contains(c.OK("tick").Stdout, "gestartet")
	c.Equal(2, acceptance.Int(c.Ticket(tid), "stall", "attempts"))

	c.SetLive(map[string]string{})
	stall = acceptance.Obj(c.Ticket(tid), "stall")
	stall["last_attempt"] = ago(6)
	c.PatchTicket(tid, map[string]any{"stall": stall})
	c.Contains(c.OK("tick").Stdout, "attention")
	c.Equal(1, len(c.Attention()))
}

func TestTick_statuswechsel_loescht_stall(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{"stall": map[string]any{
		"rule": "doing", "since": ago(40), "attempts": 2, "last_attempt": ago(20),
		"attention": true, "reason": "keine Aktivität seit 40 Min.", "agent": "zap",
	}})
	c.OK("status", tid, "review", "--from", "zap")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall blieb")
	c.Equal(0, len(c.Attention()))
}

// --------------------------------------------------------- Idempotenz/dry-run

func TestTick_zweiter_tick_aendert_nichts(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	c.OK("tick")
	before := c.Ticket(tid)
	eventsBefore := c.Events()
	mark := c.Mark()
	c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
	c.Equal(before, c.Ticket(tid))
	c.Equal(0, len(c.EventsSince(mark, "")))
	c.Equal(len(eventsBefore), c.Mark())
}

func TestTick_dry_run_ohne_wirkung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	before := c.Ticket(tid)
	mark := c.Mark()
	c.ClearLog()
	result := c.OK("tick", "--dry-run")
	c.Contains(result.Stdout, "geplant")
	c.Contains(result.Stdout, "Regel 4 (todo)")
	c.Equal(0, len(runs(c)))
	c.Equal(0, len(c.HCCalls("send")))
	c.Equal(before, c.Ticket(tid))
	c.Equal(0, len(c.EventsSince(mark, "")))
}

func TestTick_dry_run_zeigt_unterdrueckung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	newTicket(c, "todo", "zap", true, nil)
	live := map[string]string{}
	for index := 8; index < 12; index++ {
		live["heddle-herdr-app-a-t"+itoa(index)] = "t" + itoa(index)
	}
	c.SetLive(live)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick", "--dry-run")
	c.Contains(result.Stdout, "unterdrückt: voll")
	c.NotContains(result.Stdout, "geplant")
	c.Equal(0, len(runs(c)))
	c.Equal(0, len(c.EventsSince(mark, "")))
}

// --------------------------------------------------- Ping-Pong und Nebenläufigkeit

func TestTick_pingpong_bremse_startet_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "todo", "zap", true, nil)
	commentAt(c, tid, "mensch", "@zap bitte", ago(6))
	c.SetLive(map[string]string{"heddle-orchestrator": "t0"})
	at := now()
	seeds := make([]acceptance.EventSeed, 0, 9)
	for index := 0; index < 9; index++ {
		seeds = append(seeds, acceptance.EventSeed{
			At: at - 1000, Kind: "wake", Ticket: tid, Actor: "mensch", Target: "zap", Text: "geweckt",
		})
	}
	c.AddEvents(seeds)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("tick")
	c.Contains(result.Stdout, "ping-pong")
	c.Equal(0, len(runs(c)))
	c.Equal(0, len(c.EventsSince(mark, "tick")))
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall gesetzt")
}

func TestTick_parallele_ticks_wecken_genau_einmal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	newTicket(c, "todo", "zap", true, nil)
	c.ClearLog()
	first := c.Start("tick")
	second := c.Start("tick")
	answerOne := first.Wait(t)
	answerTwo := second.Wait(t)
	c.Equal(0, answerOne.Code)
	c.Equal(0, answerTwo.Code)
	output := answerOne.Stdout + "\n" + answerTwo.Stdout
	actions := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "Regel") && !strings.Contains(line, "geplant") {
			actions++
		}
	}
	c.Equal(1, actions)
	c.Equal(1, len(runs(c)))
	c.Equal(1, acceptance.Int(c.Ticket("T-1"), "stall", "attempts"))
}

// -------------------------------------------------------- Auflösen, eingefroren

func TestTick_kommentar_loest_stillstand(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := newTicket(c, "doing", "zap", true, nil)
	c.PatchTicket(tid, map[string]any{
		"updated_at": ago(40),
		"stall": map[string]any{
			"rule": "doing", "since": ago(40), "attempts": 2, "last_attempt": ago(20),
			"attention": true,
			"reason":    "keine Aktivität seit 40 Min.; letzter Verlauf: keine Kommentare",
			"agent":     "zap",
		},
	})
	c.OK("index")
	c.OK("comment", tid, "--from", "zap", "--no-wake", "ich arbeite weiter")
	c.True(acceptance.Get(c.Ticket(tid), "stall") == nil, "stall blieb")
	c.OK("index")
	c.Equal(0, len(c.Attention()))
}

func TestTick_eingefrorene_status_bleiben_unangetastet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	for _, status := range []string{"draft", "review", "done", "dropped"} {
		tid := newTicket(c, status, "zap", true, nil)
		stall := map[string]any{
			"rule": "doing", "since": ago(90), "attempts": 3, "last_attempt": ago(60),
			"attention": true, "reason": "alt", "agent": "zap",
		}
		c.PatchTicket(tid, map[string]any{"updated_at": ago(90), "stall": stall})
		mark := c.Mark()
		c.Contains(c.OK("tick").Stdout, "Keine Aktion.")
		c.Equal(jsonValue(t, stall), acceptance.Obj(c.Ticket(tid), "stall"))
		c.Equal(0, len(c.EventsSince(mark, "tick")))
	}
}

func TestTick_tick_beendet_sessions_abgeschlossener_tickets(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	done := newTicket(c, "done", "zap", true, nil)
	dropped := newTicket(c, "dropped", "zap", true, nil)
	doneName := "heddle-herdr-app-ada-" + strings.ToLower(done)
	c.SetTerminals([]map[string]any{
		{"address": "t1", "name": doneName, "state": "live"},
		{"address": "t2", "name": "frei-name", "state": "live",
			"labels": map[string]any{"heddle.ticket": dropped}},
		{"address": "t3", "name": "heddle-herdr-app-ada-t-3", "state": "live"},
	})
	dry := c.OK("tick", "--dry-run")
	c.Contains(dry.Stdout, done+": geplant: Session "+doneName+" beenden")
	c.Contains(dry.Stdout, dropped+": geplant: Session frei-name beenden")
	c.Equal(0, len(c.HCCalls("kill")))

	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, done+": Session "+doneName+" beendet")
	c.Contains(result.Stdout, dropped+": Session frei-name beendet")
	var kills []string
	for _, call := range c.HCCalls("kill") {
		kills = append(kills, call[1])
	}
	want := []string{doneName, "frei-name"}
	sort.Strings(kills)
	sort.Strings(want)
	c.Equal(want, kills)
	c.NotContains(strings.Join(kills, ","), "heddle-herdr-app-ada-t-3")
}

// ------------------------------------------------------------------- launchd

func TestTick_install_und_uninstall(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	guard := map[string]string{
		"HEDDLE_TICK_NO_LAUNCHCTL": "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
	}
	result := c.OKEnv(guard, "tick", "--install")
	plist := filepath.Join(c.FakeHome, "Library", "LaunchAgents", "dev.heddle.tick.plist")
	c.Contains(result.Stdout, plist)
	c.True(acceptance.Exists(plist), "plist fehlt")
	data := acceptance.ReadPlist(c, plist)
	c.Equal("dev.heddle.tick", acceptance.Str(data, "Label"))
	c.Equal(60, acceptance.Int(data, "StartInterval"))
	c.False(acceptance.Bool(data, "RunAtLoad"), "RunAtLoad gesetzt")
	arguments := acceptance.List(data, "ProgramArguments")
	c.Equal([]any{"tick"}, arguments[1:])
	c.Equal(acceptance.HeddleBin, arguments[0])
	c.True(filepath.IsAbs(acceptance.Str(arguments[0])), "ProgramArguments[0] ist nicht absolut")
	c.Equal(c.UnixStandardHome(), acceptance.Str(data, "EnvironmentVariables", "HEDDLE_HOME"))
	c.True(acceptance.Str(data, "EnvironmentVariables", "PATH") != "", "PATH fehlt")
	c.Contains(result.Stdout, "Hinweis")

	result = c.OKEnv(guard, "tick", "--uninstall")
	c.Contains(result.Stdout, plist)
	c.False(acceptance.Exists(plist), "plist blieb")
	c.Contains(result.Stdout, "Hinweis")
	c.True(c.TickDisabledAt(c.UnixStandardHome()), "tick_off fehlt")
	c.False(acceptance.Exists(filepath.Join(c.UnixStandardHome(), "tick-off")), "tick-off-Datei")

	c.OKEnv(guard, "tick", "--install")
	c.False(c.TickDisabledAt(c.UnixStandardHome()), "tick_off blieb")
}

func TestTick_install_ohne_launchd_ist_nur_hinweis(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	result := c.OKEnv(map[string]string{
		"HEDDLE_TICK_NO_LAUNCHCTL": "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
	}, "tick", "--install")
	c.Equal(0, result.Code)
	c.Contains(result.Stdout, "Hinweis")
	c.True(acceptance.Exists(filepath.Join(c.FakeHome, "Library", "LaunchAgents", "dev.heddle.tick.plist")),
		"plist fehlt")
}

func TestTick_install_mit_abweichendem_home_schreibt_nichts(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	log := c.LaunchctlStub()
	result := c.FailEnv(map[string]string{
		"HEDDLE_HOME":              c.Home,
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"LAUNCHCTL_LOG":            log,
	}, "tick", "--install")
	c.Contains(result.Stdout, "HEDDLE_HOME")
	c.False(acceptance.Exists(agents), "LaunchAgents angelegt")
	c.False(acceptance.Exists(log), "launchctl lief")
}

func TestTick_abweichendes_home_im_auftrag_wird_repariert(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	log := c.LaunchctlStub()
	if err := os.MkdirAll(agents, 0o777); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(agents, "dev.heddle.tick.plist")
	acceptance.WritePlist(c, plist, map[string]any{
		"Label":                "dev.heddle.tick",
		"EnvironmentVariables": map[string]any{"HEDDLE_HOME": "/tmp/woanders"},
	})
	c.OKEnv(map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"LAUNCHCTL_LOG":            log,
	}, "list", "--json")
	data := acceptance.ReadPlist(c, plist)
	c.Equal(c.UnixStandardHome(), acceptance.Str(data, "EnvironmentVariables", "HEDDLE_HOME"))
	calls := lines(c.ReadFile(log))
	c.Equal(3, len(calls))
	c.Contains(calls[0], "bootout")
	c.True(strings.HasPrefix(calls[1], "bootout gui/"), "calls[1]: %s", calls[1])
	c.True(strings.HasSuffix(calls[1], "/dev.heddle.tick"), "calls[1]: %s", calls[1])
	c.Contains(calls[2], "bootstrap")
}

func TestTick_erster_aufruf_installiert_den_auftrag_genau_einmal(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	log := c.LaunchctlStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"LAUNCHCTL_LOG":            log,
	}
	c.OKEnv(env, "list", "--json")
	plist := filepath.Join(agents, "dev.heddle.tick.plist")
	c.True(acceptance.Exists(plist), "plist fehlt")
	data := acceptance.ReadPlist(c, plist)
	c.Equal("dev.heddle.tick", acceptance.Str(data, "Label"))
	c.Equal([]any{"tick"}, acceptance.List(data, "ProgramArguments")[1:])
	calls := lines(c.ReadFile(log))
	c.Equal(2, len(calls))
	c.True(strings.HasSuffix(calls[0], "/dev.heddle.tick"), "calls[0]: %s", calls[0])
	c.Contains(calls[0], "bootout")
	c.Contains(calls[1], "bootstrap")

	before := c.ReadFile(plist)
	c.OKEnv(env, "list", "--json")
	c.Equal(before, c.ReadFile(plist))
	c.Equal(2, len(lines(c.ReadFile(log))))
}

func TestTick_abgeschalteter_autostart_schreibt_nichts(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	log := c.LaunchctlStub()
	c.OKEnv(map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "0",
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"LAUNCHCTL_LOG":            log,
	}, "list", "--json")
	c.False(acceptance.Exists(agents), "LaunchAgents angelegt")
	c.False(acceptance.Exists(log), "launchctl lief")
}

func TestTick_uninstall_bleibt_bis_zum_install_aus(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	log := c.LaunchctlStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"LAUNCHCTL_LOG":            log,
	}
	plist := filepath.Join(agents, "dev.heddle.tick.plist")
	c.OKEnv(env, "list", "--json")
	c.True(acceptance.Exists(plist), "plist fehlt")
	c.OKEnv(env, "tick", "--uninstall")
	c.False(acceptance.Exists(plist), "plist blieb")
	c.OKEnv(env, "list", "--json")
	c.False(acceptance.Exists(plist), "plist wieder da")
	c.ClearLog()
	result := c.OKEnv(env, "tick")
	c.Contains(result.Stdout, "Wächter aus")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(c.HCCalls("send")))
	c.OKEnv(env, "tick", "--install")
	c.True(acceptance.Exists(plist), "plist fehlt")
	c.OKEnv(env, "tick", "--uninstall")
	c.OKEnv(env, "tick", "--install")
	if err := os.Remove(plist); err != nil {
		t.Fatal(err)
	}
	c.OKEnv(env, "list", "--json")
	c.True(acceptance.Exists(plist), "plist fehlt")
}

// ------------------------------------------------------------------- systemd

func TestTick_systemd_install_und_uninstall(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	env := map[string]string{
		"HEDDLE_HOME":             c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}
	service := filepath.Join(unitDir, "heddle-tick.service")
	timer := filepath.Join(unitDir, "heddle-tick.timer")
	result := c.OKEnv(env, "tick", "--install")
	c.Contains(result.Stdout, "systemd-Timer installiert")
	c.Contains(result.Stdout, service)
	c.True(acceptance.Exists(service), "service fehlt")
	c.True(acceptance.Exists(timer), "timer fehlt")

	serviceText := c.ReadFile(service)
	c.Contains(serviceText, "Type=oneshot")
	c.Contains(serviceText, "ExecStart="+acceptance.HeddleBin+" tick")
	c.Contains(serviceText, "HEDDLE_HOME="+c.UnixStandardHome())
	c.Contains(serviceText, "PATH=")
	timerText := c.ReadFile(timer)
	c.Contains(timerText, "OnBootSec=1min")
	c.Contains(timerText, "OnUnitActiveSec=1min")
	c.Contains(timerText, "AccuracySec=10s")
	c.Contains(timerText, "WantedBy=timers.target")

	c.Equal([]string{"--user daemon-reload", "--user enable --now heddle-tick.timer"},
		lines(c.ReadFile(log)))

	result = c.OKEnv(env, "tick", "--uninstall")
	c.Contains(result.Stdout, "systemd-Timer entfernt")
	c.Contains(result.Stdout, service)
	c.False(acceptance.Exists(service), "service blieb")
	c.False(acceptance.Exists(timer), "timer blieb")
	all := lines(c.ReadFile(log))
	c.Equal([]string{"--user disable --now heddle-tick.timer", "--user daemon-reload"}, all[len(all)-2:])
	c.True(c.TickDisabledAt(c.UnixStandardHome()), "tick_off fehlt")
	c.False(acceptance.Exists(filepath.Join(c.UnixStandardHome(), "tick-off")), "tick-off-Datei")

	c.OKEnv(env, "tick", "--install")
	c.False(c.TickDisabledAt(c.UnixStandardHome()), "tick_off blieb")
}

func TestTick_systemd_install_ohne_systemctl_ist_nur_hinweis(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	result := c.OKEnv(map[string]string{
		"HEDDLE_TICK_NO_SYSTEMCTL": "1",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR":  unitDir,
	}, "tick", "--install")
	c.Equal(0, result.Code)
	c.Contains(result.Stdout, "Hinweis")
	c.True(acceptance.Exists(filepath.Join(unitDir, "heddle-tick.service")), "service fehlt")
	c.True(acceptance.Exists(filepath.Join(unitDir, "heddle-tick.timer")), "timer fehlt")
}

func TestTick_systemd_install_mit_abweichendem_home_schreibt_nichts(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	result := c.FailEnv(map[string]string{
		"HEDDLE_HOME":             c.Home,
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}, "tick", "--install")
	c.Contains(result.Stdout, "HEDDLE_HOME")
	c.False(acceptance.Exists(unitDir), "systemd-user angelegt")
	c.False(acceptance.Exists(log), "systemctl lief")
}

func TestTick_systemd_abweichendes_home_im_auftrag_wird_repariert(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	if err := os.MkdirAll(unitDir, 0o777); err != nil {
		t.Fatal(err)
	}
	service := filepath.Join(unitDir, "heddle-tick.service")
	c.WriteFile(service, "[Service]\nEnvironment=HEDDLE_HOME=/tmp/woanders\n")
	c.OKEnv(map[string]string{
		"HEDDLE_TICK_AUTOSTART":   "1",
		"HEDDLE_HOME":             c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}, "list", "--json")
	c.Contains(c.ReadFile(service), "Environment=HEDDLE_HOME="+c.UnixStandardHome())
	calls := lines(c.ReadFile(log))
	c.Contains(calls[0], "--user disable --now heddle-tick.timer")
	c.Contains(calls[len(calls)-1], "--user enable --now heddle-tick.timer")
}

func TestTick_systemd_erster_aufruf_installiert_den_auftrag_genau_einmal(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART":   "1",
		"HEDDLE_HOME":             c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}
	c.OKEnv(env, "list", "--json")
	service := filepath.Join(unitDir, "heddle-tick.service")
	c.True(acceptance.Exists(service), "service fehlt")
	c.True(acceptance.Exists(filepath.Join(unitDir, "heddle-tick.timer")), "timer fehlt")
	c.Contains(c.ReadFile(service), "ExecStart="+acceptance.HeddleBin+" tick")
	c.Equal([]string{"--user daemon-reload", "--user enable --now heddle-tick.timer"},
		lines(c.ReadFile(log)))

	before := c.ReadFile(service)
	c.OKEnv(env, "list", "--json")
	c.Equal(before, c.ReadFile(service))
	c.Equal(2, len(lines(c.ReadFile(log))))
}

func TestTick_systemd_abgeschalteter_autostart_schreibt_nichts(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	c.OKEnv(map[string]string{
		"HEDDLE_TICK_AUTOSTART":   "0",
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}, "list", "--json")
	c.False(acceptance.Exists(unitDir), "systemd-user angelegt")
	c.False(acceptance.Exists(log), "systemctl lief")
}

func TestTick_systemd_uninstall_bleibt_bis_zum_install_aus(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART":   "1",
		"HEDDLE_HOME":             c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}
	service := filepath.Join(unitDir, "heddle-tick.service")
	c.OKEnv(env, "list", "--json")
	c.True(acceptance.Exists(service), "service fehlt")
	c.OKEnv(env, "tick", "--uninstall")
	c.False(acceptance.Exists(service), "service blieb")
	c.OKEnv(env, "list", "--json")
	c.False(acceptance.Exists(service), "service wieder da")
	c.ClearLog()
	result := c.OKEnv(env, "tick")
	c.Contains(result.Stdout, "Wächter aus")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(c.HCCalls("send")))
	c.OKEnv(env, "tick", "--install")
	c.True(acceptance.Exists(service), "service fehlt")
	c.OKEnv(env, "tick", "--uninstall")
	c.OKEnv(env, "tick", "--install")
	if err := os.Remove(service); err != nil {
		t.Fatal(err)
	}
	c.OKEnv(env, "list", "--json")
	c.True(acceptance.Exists(service), "service fehlt")
}

func TestTick_systemd_autostart_nur_fuer_installiertes_heddle(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	unitDir := c.Path("systemd-user")
	log := c.SystemctlStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART":   "",
		"HEDDLE_HOME":             c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR": unitDir,
		"SYSTEMCTL_LOG":           log,
	}
	c.OKEnv(env, "list", "--json")
	c.False(acceptance.Exists(unitDir), "systemd-user angelegt")
	c.False(acceptance.Exists(log), "systemctl lief")

	installed := filepath.Join(c.FakeHome, ".local", "bin", "heddle")
	if err := os.MkdirAll(filepath.Dir(installed), 0o777); err != nil {
		t.Fatal(err)
	}
	c.Symlink(acceptance.HeddleBin, installed)
	c.OKEnv(env, "list", "--json")
	c.True(acceptance.Exists(filepath.Join(unitDir, "heddle-tick.service")), "service fehlt")
}

// ------------------------------------- Homebrew: Binary im Cellar, Auftrag in opt

func TestTick_systemd_auftrag_zeigt_bei_homebrew_auf_opt(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	binary, opt := c.HomebrewBinary()
	unitDir := c.Path("systemd-user")
	c.ExecOK(binary, map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_SYSTEMD_USER_DIR":  unitDir,
		"HEDDLE_TICK_NO_SYSTEMCTL": "1",
	}, c.Tmp, "list", "--json")
	service := filepath.Join(unitDir, "heddle-tick.service")
	c.True(acceptance.Exists(service), "service fehlt")
	c.Contains(c.ReadFile(service), "ExecStart="+opt+" tick")
	c.NotContains(c.ReadFile(service), "Cellar")
}

func TestTick_plist_zeigt_bei_homebrew_auf_opt(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	binary, opt := c.HomebrewBinary()
	agents := c.Path("LaunchAgents")
	c.ExecOK(binary, map[string]string{
		"HEDDLE_TICK_AUTOSTART":    "",
		"HEDDLE_HOME":              c.UnixStandardHome(),
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"HEDDLE_TICK_NO_LAUNCHCTL": "1",
	}, c.Tmp, "list", "--json")
	plist := filepath.Join(agents, "dev.heddle.tick.plist")
	c.True(acceptance.Exists(plist), "plist fehlt")
	data := acceptance.ReadPlist(c, plist)
	c.Equal([]any{opt, "tick"}, acceptance.List(data, "ProgramArguments"))
}

// ------------------------------------------------------- Aufgabenplanung (Windows)

func windowsStandardHome(c *acceptance.Case) string {
	return filepath.Join(c.FakeHome, "AppData", "Local", "heddle")
}

func TestTick_schtasks_install_und_uninstall(t *testing.T) {
	t.Parallel()
	windowsOnly(t)
	c := acceptance.NewCase(t)
	log, task := c.SchtasksStub()
	env := map[string]string{
		"HEDDLE_HOME":   windowsStandardHome(c),
		"SCHTASKS_LOG":  log,
		"SCHTASKS_TASK": task,
	}
	result := c.OKEnv(env, "tick", "--install")
	c.Contains(result.Stdout, "Aufgabenplanung-Auftrag installiert: heddle tick")
	c.True(acceptance.Exists(task), "Task fehlt")
	calls := lines(c.ReadFile(log))
	c.Equal(1, len(calls))
	c.Contains(calls[0], "/Create")
	c.Contains(calls[0], "heddle tick")
	c.Contains(calls[0], "/SC MINUTE")
	c.Contains(calls[0], "/MO 1")
	// Der Wächter startet heddlew.exe, wenn es neben heddle.exe liegt
	// (TestMain baut es unter Windows mit); sonst heddle.exe selbst.
	launcher := acceptance.HeddleBin
	if acceptance.HeddlewBin != "" && acceptance.Exists(acceptance.HeddlewBin) {
		launcher = acceptance.HeddlewBin
	}
	expected := launcher + " tick"
	if strings.ContainsAny(launcher, " \t") {
		expected = `"` + launcher + `" tick`
	}
	c.Contains(calls[0], expected)

	result = c.OKEnv(env, "tick", "--uninstall")
	c.Contains(result.Stdout, "Aufgabenplanung-Auftrag entfernt: heddle tick")
	c.False(acceptance.Exists(task), "Task blieb")
	calls = lines(c.ReadFile(log))
	c.Equal(2, len(calls))
	c.Contains(calls[1], "/Delete")
	c.True(c.TickDisabledAt(windowsStandardHome(c)), "tick_off fehlt")

	c.OKEnv(env, "tick", "--install")
	c.True(acceptance.Exists(task), "Task fehlt")
	c.False(c.TickDisabledAt(windowsStandardHome(c)), "tick_off blieb")
}

func TestTick_schtasks_install_ohne_schtasks_ist_nur_hinweis(t *testing.T) {
	t.Parallel()
	windowsOnly(t)
	c := acceptance.NewCase(t)
	result := c.OKEnv(map[string]string{
		"HEDDLE_HOME":             windowsStandardHome(c),
		"HEDDLE_TICK_NO_SCHTASKS": "1",
	}, "tick", "--install")
	c.Contains(result.Stdout, "Hinweis")
	c.Contains(result.Stdout, "HEDDLE_TICK_NO_SCHTASKS")
}

func TestTick_schtasks_install_mit_abweichendem_home_schreibt_nichts(t *testing.T) {
	t.Parallel()
	windowsOnly(t)
	c := acceptance.NewCase(t)
	log, task := c.SchtasksStub()
	result := c.FailEnv(map[string]string{
		"HEDDLE_HOME":   c.Home,
		"SCHTASKS_LOG":  log,
		"SCHTASKS_TASK": task,
	}, "tick", "--install")
	c.Contains(result.Stdout, "HEDDLE_HOME")
	c.False(acceptance.Exists(log), "schtasks lief")
}

func TestTick_schtasks_autostart_nur_fuer_installiertes_heddle(t *testing.T) {
	t.Parallel()
	windowsOnly(t)
	c := acceptance.NewCase(t)
	programs := filepath.Join(c.FakeHome, "AppData", "Local", "Programs", "heddle")
	if err := os.MkdirAll(programs, 0o777); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(programs, "heddle.exe")
	if err := copyFileForTest(acceptance.HeddleBin, installed); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(programs, "heddlew.exe")
	if err := copyFileForTest(acceptance.HeddlewBin, launcher); err != nil {
		t.Fatal(err)
	}
	log, task := c.SchtasksStub()
	env := map[string]string{
		"HEDDLE_TICK_AUTOSTART": "",
		"HEDDLE_HOME":           windowsStandardHome(c),
		"SCHTASKS_LOG":          log,
		"SCHTASKS_TASK":         task,
	}
	c.ExecOK(installed, env, c.Tmp, "list", "--json")
	calls := lines(c.ReadFile(log))
	var creates []string
	for _, call := range calls {
		if strings.Contains(call, "/Create") {
			creates = append(creates, call)
		}
	}
	c.Equal(1, len(creates))
	c.Contains(calls[0], "/Query")
	c.Contains(creates[0], launcher+" tick")

	before := len(calls)
	c.ExecOK(installed, env, c.Tmp, "list", "--json")
	calls = lines(c.ReadFile(log))
	c.True(len(calls) > before, "kein neuer Aufruf")
	c.Contains(calls[len(calls)-1], "/Query")
	c.NotContains(calls[len(calls)-1], "/Create")
}

// --------------------------------------------------- Alarm bei ausbleibendem Tick

func TestTick_tick_4_59_min_alt_ist_kein_alarm(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	clockNow := int64(1800000000000)
	c.SetLastTick(clockNow - 4*minute - 59000)
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "index")
	c.Equal(0, len(tickAlerts(c)))
	c.False(acceptance.Bool(c.Index(), "tick", "stale"), "stale gesetzt")
}

func TestTick_tick_5_01_min_alt_erzeugt_genau_einen_alarm(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	clockNow := int64(1800000000000)
	last := clockNow - 5*minute - 1000
	c.SetLastTick(last)
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "index")
	alerts := tickAlerts(c)
	c.Equal(1, len(alerts))
	c.Equal("attention", acceptance.Str(alerts[0], "kind"))
	c.Equal(last, int64(acceptance.Int(alerts[0], "since")))
	c.Contains(acceptance.Str(alerts[0], "text"), "heddle tick")

	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "inbox")
	c.Equal(1, len(tickAlerts(c)))
}

func TestTick_neuer_tick_loescht_den_alarm(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	clockNow := int64(1800000000000)
	c.SetLastTick(clockNow - 6*minute)
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "index")
	c.Equal(1, len(tickAlerts(c)))

	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "tick")
	c.OKEnv(map[string]string{"HEDDLE_NOW": itoa64(clockNow)}, "index")
	c.Equal(0, len(tickAlerts(c)))
	c.False(acceptance.Bool(c.Index(), "tick", "stale"), "stale gesetzt")
	c.Equal(itoa64(clockNow), c.Meta("last_tick"))
}

// ---------------------------------------------------------------- Formathilfen

func itoa(number int) string { return strconv.Itoa(number) }

func itoa64(number int64) string { return strconv.FormatInt(number, 10) }

func copyFileForTest(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o755)
}
