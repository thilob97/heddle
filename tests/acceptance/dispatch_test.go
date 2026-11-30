package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

const dispatchBody = "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n"

// dispatchLabel liest den Wert `key=…` aus einer hc-argv-Liste.
func dispatchLabel(c *acceptance.Case, args []string, key string) string {
	c.T.Helper()
	prefix := key + "="
	for _, part := range args {
		if strings.HasPrefix(part, prefix) {
			return part[len(prefix):]
		}
	}
	c.T.Fatalf("%s fehlt in %v", key, args)
	return ""
}

// dispatchPreparedTicket legt ein zuweisbares Ticket mit Repo und Kriterien an.
func dispatchPreparedTicket(c *acceptance.Case, repo, title string) string {
	c.T.Helper()
	c.OwnRepo(repo)
	tid := c.New(title)
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--repo", repo, "--body", dispatchBody, "--from", "mensch")
	return tid
}

func TestDispatch_dispatch_verlangt_repo(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Ohne Repo")
	c.PatchTicket(tid, map[string]any{"repo": nil})
	result := c.Run("dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "kein Agent")
	c.OK("assign", tid, "zap", "--from", "mensch")
	result = c.Run("dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "kein Repo")
}

func TestDispatch_dispatch_verlangt_abnahmekriterien(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.New("Ohne Kriterien")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--repo", repo, "--body", "## Ziel\nNur ein Ziel.\n", "--from", "mensch")
	result := c.Run("dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Abnahmekriterien")
	c.True(acceptance.Get(c.Ticket(tid), "worktree") == nil, "Worktree gesetzt")
}

func TestDispatch_dispatch_verlangt_freie_blocker(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	first := dispatchPreparedTicket(c, repo, "Erstes")
	second := c.New("Zweites")
	c.OK("assign", second, "zap", "--from", "mensch")
	c.OK("edit", second, "--repo", repo, "--body", dispatchBody, "--from", "mensch")
	c.OK("link", second, "--blocked-by", first, "--from", "mensch")
	result := c.Run("dispatch", second, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "blockiert durch "+first)
}

func TestDispatch_dispatch_legt_branch_und_worktree_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	baseHead := c.GitOut(repo, "rev-parse", "HEAD")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stdout, "verteilt")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal("zap", acceptance.Str(ticket, "assignee"))
	c.Equal("main", acceptance.Str(ticket, "base"))
	c.Equal("heddle/T-1-kurzer-titel", acceptance.Str(ticket, "branch"))
	expected := filepath.Join(c.FakeHome, ".herdr", "worktrees", "repo",
		"heddle-T-1-kurzer-titel")
	c.Equal(expected, acceptance.Str(ticket, "worktree"))
	c.True(acceptance.Exists(expected), "Worktree fehlt")
	c.Equal("heddle/T-1-kurzer-titel",
		c.GitOut(expected, "rev-parse", "--abbrev-ref", "HEAD"))
	c.Equal(baseHead, c.GitOut(expected, "rev-parse", "HEAD"))
	sessions := acceptance.List(ticket, "sessions")
	c.Equal(1, len(sessions))
	c.Equal("t900", acceptance.Str(sessions[0], "terminal"))
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	args := runs[0]
	c.Equal("heddle-herdr-app-zap-t-1", argumentAfter(args, "--name"))
	c.Equal(expected, argumentAfter(args, "--cwd"))
	c.True(contains(args, "heddle.agent=zap"), "--label fehlt")
	c.True(contains(args, "heddle.ticket="+tid), "--ticket fehlt")
	c.True(contains(args, "--no-parent"), "--no-parent fehlt")
	c.True(contains(args, "--outlive-parent"), "--outlive-parent fehlt")
	dispatched := eventsOfKind(c.Events(), "dispatch")
	c.Equal(1, len(dispatched))
	c.Equal("zap", dispatched[0].Target)
}

func TestDispatch_dispatch_gibt_dem_agenten_einen_tab_im_fabric_space(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.SetLive(map[string]string{})
	c.ClearLog()
	c.ClearHerdrLog()
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.NotContains(result.Stdout, "Seitenleiste")
	args := c.HCCalls("run")[0]
	c.Equal("sp-fabric", dispatchLabel(c, args, "herdr.space"))
	tab := dispatchLabel(c, args, "herdr.tab")
	c.True(strings.HasPrefix(tab, "tb"), "Tab: %s", tab)
	var renames [][]string
	for _, call := range c.HerdrCalls("do") {
		if len(call) > 1 && call[1] == "tab.rename" {
			renames = append(renames, call)
		}
	}
	c.Equal(1, len(renames))
	c.Equal(tab, argumentAfter(renames[0], "--id"))
	c.Equal(tid, argumentAfter(renames[0], "--name"))
	kinds := map[string]bool{}
	for _, call := range c.HerdrCalls("do") {
		if len(call) > 1 {
			kinds[call[1]] = true
		}
	}
	c.Equal(map[string]bool{"tab.rename": true}, kinds)
	for _, call := range c.HerdrCalls("") {
		c.False(contains(call, "--focus"), "Fokuswechsel in %v", call)
	}
}

func TestDispatch_erster_agent_legt_den_fabric_space_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.SetLive(map[string]string{})
	c.SetSpaces([]map[string]any{})
	c.ClearLog()
	c.ClearHerdrLog()
	c.OK("dispatch", tid, "--from", "mensch")
	args := c.HCCalls("run")[0]
	space := dispatchLabel(c, args, "herdr.space")
	c.True(strings.HasPrefix(space, "sp"), "Space: %s", space)
	tab := dispatchLabel(c, args, "herdr.tab")
	renames := map[string][]string{}
	for _, call := range c.HerdrCalls("do") {
		if len(call) > 1 {
			renames[call[1]] = call
		}
	}
	c.Equal("Fabric", renames["space.rename"][len(renames["space.rename"])-1])
	c.Equal(space, argumentAfter(renames["space.rename"], "--id"))
	c.Equal(tid, renames["tab.rename"][len(renames["tab.rename"])-1])
	c.Equal(tab, argumentAfter(renames["tab.rename"], "--id"))
	c.Equal(space, c.Meta("herdr_space"))
}

func TestDispatch_dispatch_ohne_herdr_fenster_startet_agenten_trotzdem(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HERDR_APP_FAIL": "1"}, "dispatch", tid, "--from", "mensch")
	c.Contains(result.Stdout, "verteilt")
	c.Contains(result.Stdout, "Herdr-Seitenleiste")
	c.Contains(result.Stdout, "kein Fenster")
	args := c.HCCalls("run")[0]
	c.True(contains(args, "heddle.agent=zap"), "Agent-Label fehlt")
	for _, part := range args {
		c.False(strings.HasPrefix(part, "herdr."), "herdr-Label: %s", part)
	}
	c.Equal("t900", acceptance.Str(acceptance.List(c.Ticket(tid), "sessions")[0], "terminal"))
	dispatched := eventsOfKind(c.Events(), "dispatch")
	c.Contains(dispatched[len(dispatched)-1].Text, "Herdr-Seitenleiste")
}

func TestDispatch_laufender_agent_wird_geweckt_statt_gestartet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.OK("dispatch", tid, "--from", "mensch")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.ClearHerdrLog()
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stdout, "läuft schon")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal(0, len(c.HerdrCalls("")))
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
}

func TestDispatch_max_sessions_verhindert_dispatch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.SetLive(map[string]string{
		"heddle-ada-t-1": "t1", "heddle-ada-t-2": "t2",
		"heddle-ada-t-3": "t3", "heddle-ada-t-4": "t4",
	})
	result := c.Run("dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "unterdrückt: voll")
	c.True(acceptance.Get(c.Ticket(tid), "worktree") == nil, "Worktree gesetzt")
}

func TestDispatch_max_sessions_ignoriert_untätige_sessions(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.WriteRoster(map[string]any{"max_sessions": 2})
	c.SetTerminals([]map[string]any{
		{"address": "t1", "name": "heddle-ada-t-1", "state": "live", "status": "working"},
		{"address": "t2", "name": "heddle-ada-t-2", "state": "live", "status": "idle"},
	})
	c.ClearLog()
	c.OK("dispatch", tid, "--from", "mensch")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestDispatch_max_sessions_ignoriert_sessions_abgeschlossener_tickets(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	old := c.New("Alt")
	c.PatchTicket(old, map[string]any{
		"status": "done",
		"sessions": []any{map[string]any{
			"agent": "ada", "name": "heddle-ada-t-1", "terminal": "t1", "started_at": 1,
		}},
	})
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.WriteRoster(map[string]any{"max_sessions": 1})
	c.SetTerminals([]map[string]any{
		{"address": "t1", "name": "heddle-ada-t-1", "state": "live", "status": "working"},
	})
	c.ClearLog()
	c.OK("dispatch", tid, "--from", "mensch")
	c.Equal(1, len(c.HCCalls("run")))
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestDispatch_max_sessions_wartende_sessions_sind_aktiv(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	c.WriteRoster(map[string]any{"max_sessions": 2})
	c.SetTerminals([]map[string]any{
		{"address": "t1", "name": "heddle-ada-t-1", "state": "live", "status": "working"},
		{"address": "t2", "name": "heddle-ada-t-2", "state": "live", "status": "blocked"},
	})
	result := c.Run("dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "unterdrückt: voll")
	c.True(acceptance.Get(c.Ticket(tid), "worktree") == nil, "Worktree gesetzt")
}

func TestDispatch_dispatch_meldet_startfehler_und_behaelt_worktree(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := dispatchPreparedTicket(c, repo, "Kurzer Titel")
	result := c.RunEnv(map[string]string{"HC_RUN_FAIL": "1"}, "dispatch", tid, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "nicht gestartet")
	ticket := c.Ticket(tid)
	c.True(acceptance.Exists(acceptance.Str(ticket, "worktree")), "Worktree fehlt")
	c.Equal("draft", acceptance.Str(ticket, "status"))
	c.Equal(0, len(acceptance.List(ticket, "sessions")))
	c.OK("dispatch", tid, "--from", "mensch")
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal(1, len(acceptance.List(c.Ticket(tid), "sessions")))
}

// ---------------------------------------------------------------- Autostart

// dispatchReady legt ein Ticket mit Repo, Agent, Kriterien, Status und Blockern an.
func dispatchReady(c *acceptance.Case, repo, title string, blockers []string, status, body string) string {
	c.T.Helper()
	tid := c.New(title)
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--repo", repo, "--body", body, "--from", "mensch")
	if status != "" {
		c.OK("status", tid, status, "--from", "mensch")
	}
	if len(blockers) > 0 {
		args := []string{"link", tid, "--blocked-by"}
		args = append(args, blockers...)
		args = append(args, "--from", "mensch")
		c.OK(args...)
	}
	return tid
}

func TestDispatch_accept_startet_das_entblockte_ticket(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	follow := dispatchReady(c, repo, "Danach", []string{blocker}, "todo", dispatchBody)
	c.ClearLog()
	result := c.OK("accept", blocker)
	c.Contains(result.Stdout, follow)
	c.Contains(result.Stdout, "automatisch")
	ticket := c.Ticket(follow)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal("heddle/"+follow+"-danach", acceptance.Str(ticket, "branch"))
	c.True(acceptance.Exists(acceptance.Str(ticket, "worktree")), "Worktree fehlt")
	c.Equal(1, len(acceptance.List(ticket, "sessions")))
	var dispatched []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "dispatch" && row.Ticket == follow {
			dispatched = append(dispatched, row)
		}
	}
	c.Equal("zap", dispatched[len(dispatched)-1].Target)
}

func TestDispatch_weiterer_offener_blocker_verhindert_den_start(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	other := c.New("Noch offen")
	follow := dispatchReady(c, repo, "Danach", []string{blocker, other}, "todo", dispatchBody)
	result := c.OK("accept", blocker)
	c.NotContains(result.Stdout, "Danach")
	ticket := c.Ticket(follow)
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "worktree") == nil, "Worktree gesetzt")
	for _, row := range c.Events() {
		c.False(row.Kind == "dispatch" && row.Ticket == follow, "Dispatch trotz Blocker")
	}
}

func TestDispatch_draft_und_unvollstaendige_tickets_bleiben_liegen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	draft := dispatchReady(c, repo, "Entwurf", []string{blocker}, "draft", dispatchBody)
	noAgent := c.New("Ohne Agent")
	c.OK("edit", noAgent, "--repo", repo, "--body", dispatchBody, "--from", "mensch")
	c.OK("status", noAgent, "todo", "--from", "mensch")
	c.OK("link", noAgent, "--blocked-by", blocker, "--from", "mensch")
	noRepo := c.New("Ohne Repo")
	c.OK("assign", noRepo, "zap", "--from", "mensch")
	c.OK("edit", noRepo, "--body", dispatchBody, "--from", "mensch")
	c.OK("status", noRepo, "todo", "--from", "mensch")
	c.OK("link", noRepo, "--blocked-by", blocker, "--from", "mensch")
	c.PatchTicket(noRepo, map[string]any{"repo": nil})
	noCriteria := c.New("Ohne Kriterien")
	c.OK("assign", noCriteria, "zap", "--from", "mensch")
	c.OK("edit", noCriteria, "--repo", repo, "--body", "## Ziel\nNur ein Ziel.\n", "--from", "mensch")
	c.OK("status", noCriteria, "todo", "--from", "mensch")
	c.OK("link", noCriteria, "--blocked-by", blocker, "--from", "mensch")
	mark := c.Mark()
	c.OK("accept", blocker)
	expected := map[string]string{
		draft: "draft", noAgent: "todo", noRepo: "todo", noCriteria: "todo",
	}
	for tid, status := range expected {
		c.Equal(status, acceptance.Str(c.Ticket(tid), "status"))
		c.True(acceptance.Get(c.Ticket(tid), "worktree") == nil, "Worktree bei %s", tid)
	}
	notes := map[string]string{}
	for _, row := range c.EventsSince(mark, "dispatch") {
		notes[row.Ticket] = row.Text
	}
	c.Contains(notes[draft], "Status draft")
	c.Contains(notes[noAgent], "kein Zuständiger")
	c.Contains(notes[noRepo], "kein Repo")
	c.Contains(notes[noCriteria], "keine Abnahmekriterien")
}

func TestDispatch_voller_platz_bricht_die_abnahme_nicht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	follow := dispatchReady(c, repo, "Danach", []string{blocker}, "todo", dispatchBody)
	c.WriteRoster(map[string]any{"max_sessions": 1})
	c.SetTerminals([]map[string]any{
		{"address": "t1", "name": "heddle-ada-t-1", "state": "live", "status": "working"},
	})
	mark := c.Mark()
	result := c.OK("accept", blocker)
	c.Contains(result.Stdout, "angenommen")
	c.Contains(result.Stderr, "unterdrückt: voll")
	ticket := c.Ticket(follow)
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "worktree") == nil, "Worktree gesetzt")
	var notes []string
	for _, row := range c.EventsSince(mark, "dispatch") {
		if row.Ticket == follow {
			notes = append(notes, row.Text)
		}
	}
	found := false
	for _, text := range notes {
		if strings.Contains(text, "unterdrückt: voll") {
			found = true
		}
	}
	c.True(found, "Notiz fehlt: %v", notes)
}

func TestDispatch_startfehler_bricht_die_abnahme_nicht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	follow := dispatchReady(c, repo, "Danach", []string{blocker}, "todo", dispatchBody)
	mark := c.Mark()
	result := c.OKEnv(map[string]string{"HC_RUN_FAIL": "1"}, "accept", blocker)
	c.Contains(result.Stdout, "angenommen")
	c.Contains(result.Stderr, "nicht gestartet")
	ticket := c.Ticket(follow)
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.True(acceptance.Exists(acceptance.Str(ticket, "worktree")), "Worktree fehlt")
	var notes []string
	for _, row := range c.EventsSince(mark, "dispatch") {
		if row.Ticket == follow {
			notes = append(notes, row.Text)
		}
	}
	found := false
	for _, text := range notes {
		if strings.Contains(text, "nicht gestartet") {
			found = true
		}
	}
	c.True(found, "Notiz fehlt: %v", notes)
}

func TestDispatch_link_remove_startet_nach_der_letzten_blockade(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.DefaultRepo()
	blocker := c.New("Blocker")
	follow := dispatchReady(c, repo, "Frei", []string{blocker}, "todo", dispatchBody)
	c.OK("link", follow, "--remove", blocker, "--from", "mensch")
	ticket := c.Ticket(follow)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.True(acceptance.Exists(acceptance.Str(ticket, "worktree")), "Worktree fehlt")
}

func TestDispatch_link_remove_startet_trotz_erledigtem_blocker_im_blocked_by(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := c.ReviewTicket("Kurzer Titel")
	other := c.New("Noch offen")
	follow := dispatchReady(c, repo, "Frei", []string{blocker, other}, "todo", dispatchBody)
	c.OK("accept", blocker)
	c.Equal("todo", acceptance.Str(c.Ticket(follow), "status"))
	c.True(acceptance.Get(c.Ticket(follow), "worktree") == nil, "Worktree gesetzt")
	c.OK("link", follow, "--remove", other, "--from", "mensch")
	ticket := c.Ticket(follow)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.True(acceptance.Exists(acceptance.Str(ticket, "worktree")), "Worktree fehlt")
}

func TestDispatch_link_remove_mit_weiterem_blocker_startet_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.DefaultRepo()
	first := c.New("Erster")
	second := c.New("Zweiter")
	follow := dispatchReady(c, repo, "Frei", []string{first, second}, "todo", dispatchBody)
	c.OK("link", follow, "--remove", first, "--from", "mensch")
	ticket := c.Ticket(follow)
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "worktree") == nil, "Worktree gesetzt")
}
