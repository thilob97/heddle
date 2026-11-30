package acceptance_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/tests/acceptance"
)

const (
	wakeFirstFailed = "erster Versuch fehlgeschlagen"
	wakeStartFailed = "unterdrückt: start fehlgeschlagen"
	wakeRetryEvent  = "zweiter Versuch erfolgreich"
)

// wakeWorktreeTicket legt ein Ticket mit Worktree und Zuständigem an.
func wakeWorktreeTicket(c *acceptance.Case, title, agent string) (string, string) {
	c.T.Helper()
	tid := c.New(title)
	worktree := c.Path("wt-" + tid)
	if err := os.MkdirAll(worktree, 0o777); err != nil {
		c.T.Fatalf("Worktree: %v", err)
	}
	c.PatchTicket(tid, map[string]any{
		"worktree": worktree,
		"branch":   "heddle/" + tid + "-start",
		"base":     "main",
		"assignee": agent,
	})
	return tid, worktree
}

func wakeStartFailures(c *acceptance.Case, tid, target string) []acceptance.Event {
	out := []acceptance.Event{}
	for _, row := range c.WakeEvents(tid) {
		if row.Text != wakeFirstFailed && row.Text != wakeStartFailed {
			continue
		}
		if target != "" && row.Target != target {
			continue
		}
		out = append(out, row)
	}
	return out
}

func wakeAttentionFor(c *acceptance.Case, tid string) []map[string]any {
	out := []map[string]any{}
	for _, row := range c.Attention() {
		if acceptance.Str(row, "ticket") == tid {
			out = append(out, row)
		}
	}
	return out
}

func wakeFabComments(c *acceptance.Case, tid string) []string {
	out := []string{}
	for _, row := range acceptance.Objs(c.Ticket(tid), "comments") {
		if acceptance.Str(row, "author") == "heddle" {
			out = append(out, acceptance.Str(row, "text"))
		}
	}
	return out
}

func wakeAnyComment(c *acceptance.Case, tid string, predicate func(string) bool) bool {
	for _, text := range wakeFabComments(c, tid) {
		if predicate(text) {
			return true
		}
	}
	return false
}

func wakeWait(c *acceptance.Case, predicate func() bool) {
	c.T.Helper()
	if !c.WaitFor(predicate, 20*time.Second) {
		c.T.Fatalf("Bedingung nicht erfüllt")
	}
}

func wakeTicketTexts(rows []acceptance.Event) []string {
	out := []string{}
	for _, row := range rows {
		out = append(out, row.Text)
	}
	return out
}

func TestWake_autor_weckt_sich_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Autor")
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "zap", "@zap selbst")
	c.Contains(result.Stdout, "kein Wecken: du bist der Autor")
	c.Equal(0, len(c.HCCalls("")))
	c.Equal(1, len(c.EventsSince(mark, "")))
	c.Equal(0, len(c.WakeSince(mark, tid)))
}

func TestWake_no_wake_weckt_niemanden(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Stille")
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "zap", "--no-wake", "@ada @orchestrator bitte")
	c.Equal(2, strings.Count(result.Stdout, "kein Wecken (--no-wake)"))
	c.Equal(0, len(c.HCCalls("")))
	c.Equal(1, len(c.EventsSince(mark, "")))
	c.Equal(0, len(c.WakeSince(mark, tid)))
	c.Equal([]any{}, acceptance.List(c.Ticket(tid), "waiting"))
}

func TestWake_mensch_kommt_in_waiting(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Mensch")
	result := c.OK("comment", tid, "--from", "zap", "@mensch bitte entscheiden")
	c.Contains(result.Stdout, "unterdrückt: mensch")
	c.True(acceptance.Strs(c.Ticket(tid), "waiting")[0] == "mensch", "mensch fehlt")
	wakes := c.WakeEvents(tid)
	c.Equal("unterdrückt: mensch", wakes[len(wakes)-1].Text)
	found := false
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		if acceptance.Str(row, "kind") == "question" {
			found = true
		}
	}
	c.True(found, "keine Frage in der Inbox")
	c.OK("comment", tid, "--from", "mensch", "meine Antwort")
	for _, name := range acceptance.Strs(c.Ticket(tid), "waiting") {
		c.NotEqual("mensch", name)
	}
}

func TestWake_abgeschlossenes_ticket_weckt_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Fertig")
	c.PatchTicket(tid, map[string]any{"status": "done"})
	c.ClearLog()
	mark := c.Mark()
	c.OK("comment", tid, "--from", "zap", "@ada @orchestrator")
	c.Equal(0, len(c.HCCalls("")))
	c.Equal([]string{"unterdrückt: abgeschlossen", "unterdrückt: abgeschlossen"},
		wakeTicketTexts(c.WakeSince(mark, tid)))
}

func TestWake_pause_beendet_sessions_und_sperrt_das_wecken(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Pause", "zap")
	c.PatchTicket(tid, map[string]any{"status": "doing"})
	session := "heddle-zap-" + strings.ToLower(tid)
	c.SetLive(map[string]string{session: "t5"})
	c.ClearLog()

	result := c.OK("pause")
	c.Contains(result.Stdout, "Fabric pausiert")
	foundKill := false
	for _, call := range c.HCCalls("kill") {
		if len(call) > 1 && call[1] == session {
			foundKill = true
		}
	}
	c.True(foundKill, "Session nicht beendet")
	c.True(acceptance.Bool(c.Index(), "paused"), "nicht pausiert")

	c.SetLive(map[string]string{})
	c.ClearLog()
	mark := c.Mark()
	c.OK("comment", tid, "--from", "mensch", "@zap bitte weiter")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(c.HCCalls("send")))
	c.Equal([]string{"unterdrückt: pausiert"}, wakeTicketTexts(c.WakeSince(mark, tid)))
	c.Contains(c.OK("tick").Stdout, "Wächter aus")

	resumed := c.OK("resume")
	c.Contains(resumed.Stdout, "Fabric läuft")
	c.False(acceptance.Bool(c.Index(), "paused"), "noch pausiert")
	agent := "zap-" + strings.ToLower(tid)
	var runs []string
	for _, call := range c.HCCalls("run") {
		text := strings.Join(call, " ")
		if strings.Contains(text, agent) {
			runs = append(runs, text)
		}
	}
	c.Equal(1, len(runs))
	c.Contains(runs[0], "bitte weiter")
	c.ClearLog()
	c.OK("resume")
	for _, call := range c.HCCalls("run") {
		c.False(strings.Contains(strings.Join(call, " "), agent),
			"zweites resume weckt erneut")
	}
}

func TestWake_pingpong_bremse_und_eine_orchestrator_nachricht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Ping")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1", "heddle-orchestrator": "t0"})
	at := now() - 1000
	seeds := make([]acceptance.EventSeed, 0, 9)
	for range 9 {
		seeds = append(seeds, acceptance.EventSeed{
			At: at, Kind: "wake", Ticket: tid, Actor: "zap", Target: "ada", Text: "geweckt",
		})
	}
	c.AddEvents(seeds)
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@ada nochmal")
	c.Contains(result.Stdout, "unterdrückt: ping-pong")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t0", sends[0][1])
	wakes := c.WakeEvents(tid)
	c.Equal("unterdrückt: ping-pong", wakes[len(wakes)-1].Text)
	var attention []map[string]any
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		if acceptance.Str(row, "kind") == "attention" {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.ClearLog()
	c.OK("comment", tid, "--from", "zap", "@ada wieder")
	c.Equal(0, len(c.HCCalls("send")))
}

func TestWake_orchestrator_laeuft(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Orch")
	c.SetLive(map[string]string{"heddle-orchestrator": "t0"})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator bitte")
	c.Contains(result.Stdout, "geweckt")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t0", sends[0][1])
	c.Contains(sends[0][2], "Ticket "+tid)
	wakes := c.WakeEvents(tid)
	c.Equal("geweckt", wakes[len(wakes)-1].Text)
}

func TestWake_orchestrator_wird_gestartet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Orch-Start")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@orchestrator")
	c.Contains(result.Stdout, "gestartet")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	text := strings.Join(runs[0], " ")
	c.Contains(text, "heddle-herdr-app-orchestrator")
	c.Contains(text, "heddle.role=orchestrator")
	c.Contains(text, "heddle.team=herdr-app")
	agentsMD := filepath.Join(c.FakeHome, ".herdr", "fabric-orchestrator", "herdr-app", "AGENTS.md")
	c.Contains(c.ReadFile(agentsMD), "Orchestrator-Rolle")
	wakes := c.WakeEvents(tid)
	c.Equal("gestartet", wakes[len(wakes)-1].Text)
}

func TestWake_agent_wird_geweckt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Weck")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5"})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@zap weiter")
	c.Contains(result.Stdout, "geweckt")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t5", sends[0][1])
	c.Contains(sends[0][2], "hat dich erwähnt")
	c.Contains(sends[0][2], "heddle show "+tid)
	c.Contains(sends[0][2], "heddle comment "+tid+" --from zap")
}

func TestWake_agent_wird_im_worktree_gestartet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, worktree := wakeWorktreeTicket(c, "Start", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "gestartet")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	args := runs[0]
	c.Equal("heddle-herdr-app-zap-t-1", argumentAfter(args, "--name"))
	c.Equal(worktree, argumentAfter(args, "--cwd"))
	c.True(contains(args, "heddle.agent=zap"), "agent-Label fehlt")
	c.True(contains(args, "heddle.ticket="+tid), "ticket-Label fehlt")
	prompt := args[len(args)-1]
	c.Contains(prompt, "# Ticket "+tid+": Start")
	c.Contains(prompt, "Zap-Rolle")
	c.Contains(prompt, "# "+tid+" Start")
	sessions := acceptance.List(c.Ticket(tid), "sessions")
	c.Equal(1, len(sessions))
	c.Equal("zap", acceptance.Str(sessions[0], "agent"))
	c.Equal("t900", acceptance.Str(sessions[0], "terminal"))
	wakes := c.WakeEvents(tid)
	c.Equal("gestartet", wakes[len(wakes)-1].Text)
}

func TestWake_prueferin_wird_gestartet_und_vermerkt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Prüfung", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@ada bitte prüfen")
	c.Contains(result.Stdout, "gestartet")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	args := runs[0]
	c.Equal("heddle-herdr-app-ada-t-1", argumentAfter(args, "--name"))
	c.True(contains(args, "heddle.agent=ada"), "agent-Label fehlt")
	c.True(contains(args, "heddle.ticket="+tid), "ticket-Label fehlt")
	sessions := acceptance.Objs(c.Ticket(tid), "sessions")
	c.Equal(1, len(sessions))
	c.Equal("ada", acceptance.Str(sessions[0], "agent"))
	c.Equal("heddle-herdr-app-ada-t-1", acceptance.Str(sessions[0], "name"))
	c.Contains(c.OK("show", tid).Stdout, "heddle-herdr-app-ada-t-1")
}

func TestWake_laufende_prueferin_wird_nachgetragen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Nachtrag", "zap")
	c.SetLive(map[string]string{"heddle-herdr-app-ada-t-1": "t1"})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@ada bitte prüfen")
	c.Contains(result.Stdout, "geweckt")
	c.Equal(0, len(c.HCCalls("run")))
	sessions := acceptance.Objs(c.Ticket(tid), "sessions")
	c.Equal(1, len(sessions))
	c.Equal("ada", acceptance.Str(sessions[0], "agent"))
	c.Equal("t1", acceptance.Str(sessions[0], "terminal"))
	c.Equal("heddle-herdr-app-ada-t-1", acceptance.Str(sessions[0], "name"))
	c.Contains(c.OK("show", tid).Stdout, "heddle-herdr-app-ada-t-1")
}

func TestWake_agent_start_ohne_fenster_meldet_seitenleiste(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Start", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HERDR_APP_FAIL": "1"},
		"comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "gestartet")
	c.Contains(result.Stdout, "Herdr-Seitenleiste")
	c.Contains(result.Stdout, "kein Fenster")
	wakes := c.WakeEvents(tid)
	c.Equal("gestartet", wakes[len(wakes)-1].Text)
	c.Equal("t900", acceptance.Str(acceptance.List(c.Ticket(tid), "sessions")[0], "terminal"))
}

func TestWake_ohne_worktree_geht_an_den_orchestrator(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Ohne")
	c.SetLive(map[string]string{"heddle-orchestrator": "t0"})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "zap", "@ada bitte")
	c.Contains(result.Stdout, "an orchestrator")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t0", sends[0][1])
	c.Contains(sends[0][2], "keinen Worktree")
	wakes := c.WakeEvents(tid)
	c.Equal("an orchestrator", wakes[len(wakes)-1].Text)
}

func TestWake_unbekannter_name_wird_still_ignoriert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Unbekannt")
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "zap", "@niemand hallo")
	c.Equal("", result.Stdout)
	c.Equal(0, len(c.HCCalls("")))
	c.Equal(0, len(c.WakeSince(mark, "")))
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal([]any{}, acceptance.List(comments[len(comments)-1], "mentions"))
}

func TestWake_erklaertext_weckt_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Tipp")
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "orchestrator",
		"Tipp: @name weckt, @a filtert")
	c.Equal("", result.Stdout)
	c.Equal(0, len(c.HCCalls("")))
	c.Equal(0, len(c.WakeSince(mark, "")))
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal([]any{}, acceptance.List(comments[len(comments)-1], "mentions"))
}

func TestWake_bekannte_namen_auch_gross_klein(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Namen")
	c.SetLive(map[string]string{
		"heddle-ada-t-1": "t1", "heddle-zap-t-1": "t5", "heddle-orchestrator": "t0",
	})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@ZAP @Ada @Orchestrator")
	c.Contains(result.Stdout, "@zap: geweckt")
	c.Contains(result.Stdout, "@ada: geweckt")
	c.Contains(result.Stdout, "@orchestrator: geweckt")
	c.Equal(3, len(c.HCCalls("send")))
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal([]any{"zap", "ada", "orchestrator"}, acceptance.List(comments[len(comments)-1], "mentions"))
	result = c.OK("comment", tid, "--from", "zap", "@MENSCH bitte")
	c.Contains(result.Stdout, "@mensch: unterdrückt: mensch")
	c.Contains(strings.Join(acceptance.Strs(c.Ticket(tid), "waiting"), ","), "mensch")
}

func TestWake_email_ist_keine_erwaehnung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Mail")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5", "heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "mensch",
		"Mail an a@b.de, thilo@zap.de und a@ada.de")
	c.Equal("", result.Stdout)
	c.Equal(0, len(c.HCCalls("")))
	c.Equal(0, len(c.WakeSince(mark, "")))
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal([]any{}, acceptance.List(comments[len(comments)-1], "mentions"))
}

func TestWake_doppelte_erwaehnung_weckt_einmal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Doppelt")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()
	c.OK("comment", tid, "--from", "zap", "@ada und @ADA nochmal")
	c.Equal(1, len(c.HCCalls("send")))
	c.Equal(1, len(c.WakeSince(mark, tid)))
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal([]any{"ada"}, acceptance.List(comments[len(comments)-1], "mentions"))
}

func TestWake_voll_verhindert_start(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteRoster(map[string]any{"max_sessions": 1})
	tid, _ := wakeWorktreeTicket(c, "Voll", "zap")
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": "heddle-ada-t-9", "state": "live", "status": "working"},
	})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "unterdrückt: voll")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(acceptance.List(c.Ticket(tid), "sessions")))
	var attention []map[string]any
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		if acceptance.Str(row, "kind") == "attention" {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.Equal(tid, acceptance.Str(attention[0], "ticket"))
	c.Contains(acceptance.Str(attention[0], "text"), "voll")
	c.Contains(acceptance.Str(attention[0], "text"), "zap")
}

func TestWake_untätige_session_blockiert_wecken_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteRoster(map[string]any{"max_sessions": 1})
	tid, _ := wakeWorktreeTicket(c, "Weck", "zap")
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": "heddle-ada-t-9", "state": "live", "status": "idle"},
	})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "gestartet")
	c.Equal(1, len(c.HCCalls("run")))
	wakes := c.WakeEvents(tid)
	c.Equal("gestartet", wakes[len(wakes)-1].Text)
}

func TestWake_session_eines_abgeschlossenen_tickets_blockiert_wecken_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteRoster(map[string]any{"max_sessions": 1})
	old := c.New("Alt")
	c.PatchTicket(old, map[string]any{
		"status": "done",
		"sessions": []any{map[string]any{
			"agent": "ada", "name": "heddle-ada-t-9", "terminal": "t9", "started_at": 1,
		}},
	})
	tid, _ := wakeWorktreeTicket(c, "Weck", "zap")
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": "heddle-ada-t-9", "state": "live", "status": "working"},
	})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "gestartet")
	c.Equal(1, len(c.HCCalls("run")))
	wakes := c.WakeEvents(tid)
	c.Equal("gestartet", wakes[len(wakes)-1].Text)
}

func TestWake_send_fallback_mit_force(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Force")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	marker := c.Path("send-failed")
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HC_SEND_FAIL_ONCE": marker},
		"comment", tid, "--from", "zap", "@ada")
	c.Contains(result.Stdout, "geweckt")
	sends := c.HCCalls("send")
	c.Equal(2, len(sends))
	c.False(contains(sends[0], "--force"), "erster send mit --force")
	c.True(contains(sends[1], "--force"), "zweiter send ohne --force")
}

func TestWake_mensch_bei_merge_konflikt_weckt_zur_nacharbeit(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "vom branch\n")
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert aenderung.txt")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "ada", "@mensch bitte abnehmen")
	c.Contains(result.Stdout, "Merge-Konflikt mit main")
	ticket := c.Ticket(tid)
	c.NotContains(strings.Join(acceptance.Strs(ticket, "waiting"), ","), "mensch")
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		c.NotEqual("question", acceptance.Str(row, "kind"))
	}
	comments := acceptance.Objs(ticket, "comments")
	comment := acceptance.Str(comments[len(comments)-1], "text")
	c.Contains(comment, "@zap")
	c.Contains(comment, "aenderung.txt")
	c.Contains(comment, "einmergen")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
	wakes := c.WakeSince(mark, tid)
	c.Equal([]string{"zap"}, []string{wakes[len(wakes)-1].Target})
	c.Equal("geweckt", wakes[len(wakes)-1].Text)
}

func TestWake_mensch_als_autor_loest_bei_konflikt_nacharbeit_aus(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "vom branch\n")
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert aenderung.txt")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("comment", tid, "--from", "mensch", "@mensch bitte ansehen")
	c.Contains(result.Stdout, "Merge-Konflikt mit main")
	ticket := c.Ticket(tid)
	c.NotContains(strings.Join(acceptance.Strs(ticket, "waiting"), ","), "mensch")
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		c.NotEqual("question", acceptance.Str(row, "kind"))
	}
	comments := acceptance.Objs(ticket, "comments")
	comment := acceptance.Str(comments[len(comments)-1], "text")
	c.Contains(comment, "@zap")
	c.Contains(comment, "aenderung.txt")
	c.Contains(comment, "einmergen")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
	wakes := c.WakeSince(mark, tid)
	c.Equal([]string{"zap"}, []string{wakes[len(wakes)-1].Target})
	c.Equal("geweckt", wakes[len(wakes)-1].Text)

	count := len(acceptance.List(c.Ticket(tid), "comments"))
	c.ClearLog()
	mark = c.Mark()
	result = c.OK("comment", tid, "--from", "mensch", "--no-wake", "@mensch nochmal")
	c.NotContains(result.Stdout, "Merge-Konflikt")
	c.Equal(0, len(c.HCCalls("send")))
	c.Equal(count+1, len(acceptance.List(c.Ticket(tid), "comments")))
	c.Equal(0, len(c.WakeSince(mark, tid)))
}

func TestWake_mensch_ohne_konflikt_kommt_in_waiting(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	result := c.OK("comment", tid, "--from", "zap", "@mensch bitte")
	c.Contains(result.Stdout, "unterdrückt: mensch")
	c.Contains(strings.Join(acceptance.Strs(c.Ticket(tid), "waiting"), ","), "mensch")
	found := false
	for _, row := range acceptance.Objs(c.Index(), "inbox") {
		if acceptance.Str(row, "kind") == "question" {
			found = true
		}
	}
	c.True(found, "keine Frage in der Inbox")
}

func wakeFailCounter(c *acceptance.Case, count int) string {
	c.T.Helper()
	path := c.Path("run-fails")
	c.WriteFile(path, strconv.Itoa(count))
	return path
}

func TestWake_startfehler_nennt_grund(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Startfehler", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	env := map[string]string{"HC_RUN_FAIL": "1", "HEDDLE_WAKE_RETRY_DELAY": "0"}
	result := c.OKEnv(env, "comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "start fehlgeschlagen")
	c.Contains(result.Stdout, "hc run:")
	c.NotContains(result.Stdout, "hc run: hc run:")
	wakeWait(c, func() bool { return len(wakeStartFailures(c, tid, "")) >= 2 })
	first := wakeStartFailures(c, tid, "")[0]
	c.Equal(wakeFirstFailed, first.Text)
	c.Contains(first.Reason, "hc run:")
	c.NotContains(first.Reason, "hc run: hc run:")
	c.True(wakeAnyComment(c, tid, func(text string) bool {
		return strings.Contains(text, "hc run:") && strings.Contains(text, "Zweiter Versuch")
	}), "Kommentar mit hc run: und Zweiter Versuch fehlt")
	c.False(wakeAnyComment(c, tid, func(text string) bool {
		return strings.Contains(text, "hc run: hc run:")
	}), "doppeltes hc run: im Kommentar")
}

func TestWake_zweiter_versuch_gelingt_genau_einmal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Wiederholung", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	env := map[string]string{
		"HC_RUN_FAIL_TIMES":       wakeFailCounter(c, 1),
		"HEDDLE_WAKE_RETRY_DELAY": "0",
	}
	c.OKEnv(env, "comment", tid, "--from", "mensch", "@zap los")
	c.Equal(0, len(c.Attention()))
	wakeWait(c, func() bool {
		found := false
		for _, row := range c.WakeEvents(tid) {
			if row.Text == wakeRetryEvent {
				found = true
			}
		}
		return found && len(acceptance.List(c.Ticket(tid), "sessions")) > 0
	})
	failures := wakeStartFailures(c, tid, "")
	c.Equal(1, len(failures))
	c.Equal(wakeFirstFailed, failures[0].Text)
	c.Contains(failures[0].Reason, "hc run:")
	c.NotContains(failures[0].Reason, "hc run: hc run:")
	var retry []acceptance.Event
	for _, row := range c.WakeEvents(tid) {
		if row.Text == wakeRetryEvent {
			retry = append(retry, row)
		}
	}
	c.Equal(1, len(retry))
	c.Equal("zap", retry[0].Target)
	c.Equal("gestartet", retry[0].Reason)
	c.Equal(2, len(c.HCCalls("run")))
	c.True(wakeAnyComment(c, tid, func(text string) bool {
		return strings.Contains(text, wakeRetryEvent)
	}), "Erfolgskommentar fehlt")
	sessions := acceptance.List(c.Ticket(tid), "sessions")
	c.Equal(1, len(sessions))
	c.Equal("zap", acceptance.Str(sessions[0], "agent"))
	c.Equal(0, len(c.Attention()))
	time.Sleep(300 * time.Millisecond)
	c.Equal(2, len(c.HCCalls("run")))
}

func TestWake_kein_attention_waehrend_der_pause(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Pause", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	env := map[string]string{
		"HC_RUN_FAIL_TIMES":       wakeFailCounter(c, 1),
		"HEDDLE_WAKE_RETRY_DELAY": "2",
	}
	c.OKEnv(env, "comment", tid, "--from", "mensch", "@zap los")
	c.Equal(0, len(c.Attention()))
	c.Equal(1, len(c.HCCalls("run")))
	first := wakeStartFailures(c, tid, "")
	c.Equal([]string{wakeFirstFailed}, wakeTicketTexts(first))
	c.Contains(first[0].Reason, "hc run:")
	c.NotContains(first[0].Reason, "hc run: hc run:")
	wakeWait(c, func() bool {
		for _, row := range c.WakeEvents(tid) {
			if row.Text == wakeRetryEvent {
				return true
			}
		}
		return false
	})
	c.Equal(0, len(c.Attention()))
	c.Equal(2, len(c.HCCalls("run")))
}

func TestWake_zweiter_fehlschlag_legt_attention_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid, _ := wakeWorktreeTicket(c, "Dauerfehler", "zap")
	c.SetLive(map[string]string{})
	c.ClearLog()
	env := map[string]string{"HC_RUN_FAIL": "1", "HEDDLE_WAKE_RETRY_DELAY": "0"}
	result := c.OKEnv(env, "comment", tid, "--from", "mensch", "@zap los")
	c.Contains(result.Stdout, "start fehlgeschlagen")
	wakeWait(c, func() bool {
		return len(wakeStartFailures(c, tid, "")) >= 2 &&
			wakeAnyComment(c, tid, func(text string) bool {
				return strings.Contains(text, "endgültig")
			}) &&
			len(wakeAttentionFor(c, tid)) == 1
	})
	failures := wakeStartFailures(c, tid, "")
	c.Equal(2, len(failures))
	c.Equal([]string{wakeFirstFailed, wakeStartFailed}, wakeTicketTexts(failures))
	for _, row := range failures {
		c.Contains(row.Reason, "hc run:")
		c.NotContains(row.Reason, "hc run: hc run:")
	}
	c.Equal(2, len(c.HCCalls("run")))
	var attention []map[string]any
	for _, row := range c.Attention() {
		if acceptance.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.Equal("zap", acceptance.Str(attention[0], "agent"))
	c.Contains(acceptance.Str(attention[0], "reason"), "hc run:")
	c.NotContains(acceptance.Str(attention[0], "reason"), "hc run: hc run:")
	c.Contains(acceptance.Str(attention[0], "text"), "Start fehlgeschlagen: zap")
	c.Contains(acceptance.Str(attention[0], "text"), "hc run:")
	c.NotContains(acceptance.Str(attention[0], "text"), "hc run: hc run:")
	c.True(wakeAnyComment(c, tid, func(text string) bool {
		return strings.Contains(text, "endgültig")
	}), "endgültig-Kommentar fehlt")
}

func TestWake_orchestrator_startfehler_legt_attention_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Orch-Fehler")
	c.SetLive(map[string]string{})
	c.ClearLog()
	env := map[string]string{"HC_RUN_FAIL": "1", "HEDDLE_WAKE_RETRY_DELAY": "0"}
	c.OKEnv(env, "comment", tid, "--from", "zap", "@orchestrator bitte")
	wakeWait(c, func() bool {
		return len(wakeStartFailures(c, tid, "orchestrator")) >= 2 &&
			wakeAnyComment(c, tid, func(text string) bool {
				return strings.Contains(text, "endgültig")
			}) &&
			len(wakeAttentionFor(c, tid)) == 1
	})
	failures := wakeStartFailures(c, tid, "orchestrator")
	c.Equal(2, len(failures))
	c.Equal([]string{wakeFirstFailed, wakeStartFailed}, wakeTicketTexts(failures))
	for _, row := range failures {
		c.Contains(row.Reason, "hc run:")
		c.NotContains(row.Reason, "hc run: hc run:")
	}
	c.Equal(2, len(c.HCCalls("run")))
	var attention []map[string]any
	for _, row := range c.Attention() {
		if acceptance.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.Equal("orchestrator", acceptance.Str(attention[0], "agent"))
	c.Contains(acceptance.Str(attention[0], "reason"), "hc run:")
	c.NotContains(acceptance.Str(attention[0], "reason"), "hc run: hc run:")
	c.Contains(acceptance.Str(attention[0], "text"), "Start fehlgeschlagen: orchestrator")
}

func TestWake_attention_verschwindet_nach_erneutem_start(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Wieder da")
	at := now()
	c.AddEvents([]acceptance.EventSeed{{
		At: at, Kind: "wake", Ticket: tid, Actor: "mensch", Target: "zap",
		Text: "unterdrückt: start fehlgeschlagen", Reason: "hc run: kaputt",
	}})
	c.OK("index")
	var attention []map[string]any
	for _, row := range c.Attention() {
		if acceptance.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.Equal("zap", acceptance.Str(attention[0], "agent"))
	c.Contains(acceptance.Str(attention[0], "reason"), "hc run: kaputt")
	c.Contains(acceptance.Str(attention[0], "text"), "Start fehlgeschlagen: zap")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5"})
	result := c.OK("wake", tid, "zap", "--from", "mensch", "wieder")
	c.Contains(result.Stdout, "geweckt")
	attention = nil
	for _, row := range c.Attention() {
		if acceptance.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(0, len(attention))
}
