package acceptance_test

import (
	"encoding/json"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

const routeBody = "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n"

// routeAddTeam legt ein zweites Team samt Repo an.
func routeAddTeam(t *testing.T, c *acc.Case, name string, members []map[string]any, reviewer string, limit int) string {
	t.Helper()
	if members == nil {
		members = []map[string]any{{"blueprint": "zap"}}
	}
	repo := c.MakeRepo(name)
	payload, err := json.Marshal(members)
	if err != nil {
		t.Fatal(err)
	}
	argv, err := json.Marshal([]string{"true"})
	if err != nil {
		t.Fatal(err)
	}
	c.OK("team", "add", name, "--repo", repo, "--members-json", string(payload),
		"--reviewer", reviewer, "--max-sessions", itoa(limit),
		"--orchestrator-argv-json", string(argv), "--from", "mensch")
	return repo
}

// routeNewIn legt ein Ticket im Repo an und setzt den Body.
func routeNewIn(t *testing.T, c *acc.Case, repo, sentence, body string) string {
	t.Helper()
	result := c.OK("new", sentence, "--repo", repo)
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	tid := strings.TrimSpace(lines[len(lines)-1])
	c.OK("edit", tid, "--body", body, "--from", "mensch")
	return tid
}

func TestRouting_orchestrator_wird_nach_team_geroutet(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", nil, "zap", 2)
	tid := routeNewIn(t, c, repo, "Zweit", routeBody)
	c.SetLive(map[string]string{
		"heddle-herdr-app-orchestrator": "th",
		"heddle-zweit-orchestrator":     "tz",
	})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@orchestrator bitte")
	c.Contains(result.Stdout, "geweckt")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("tz", sends[0][1])
}

func TestRouting_ticket_anderen_teams_weckt_dieses_terminal_nicht(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	routeAddTeam(t, c, "zweit", nil, "zap", 2)
	tid := c.New("Herdr")
	c.SetLive(map[string]string{
		"heddle-herdr-app-orchestrator": "th",
		"heddle-zweit-orchestrator":     "tz",
	})
	c.ClearLog()
	c.OK("comment", tid, "--from", "mensch", "@orchestrator bitte")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("th", sends[0][1])
}

func TestRouting_fremder_orchestrator_wird_nicht_geweckt_sondern_gestartet(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	routeAddTeam(t, c, "zweit", nil, "zap", 2)
	tid := c.New("Herdr")
	c.SetLive(map[string]string{"heddle-zweit-orchestrator": "tz"})
	c.ClearLog()
	result := c.OK("comment", tid, "--from", "mensch", "@orchestrator bitte")
	c.Contains(result.Stdout, "gestartet")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t900", sends[0][1])
	c.Contains(sends[0][2], "heddle comment "+tid+" --from orchestrator")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Contains(strings.Join(runs[0], " "), "heddle-herdr-app-orchestrator")
}

func TestRouting_fab_new_lehnt_repo_ohne_team_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("fremd")
	result := c.Fail("new", "Ohne Team", "--repo", repo)
	c.Contains(result.Stderr, "gehört keinem Team")
	c.Contains(result.Stderr, "heddle team edit")
}

func TestRouting_dispatch_nutzt_teamname_und_uebersteuerungen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", []map[string]any{
		{"blueprint": "zap", "model": "m2", "max_cost": 7},
		{"blueprint": "ada"},
	}, "ada", 2)
	tid := routeNewIn(t, c, repo, "Zweit", routeBody)
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.ClearLog()
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stdout, "verteilt")
	args := c.HCCalls("run")[0]
	c.Equal("heddle-zweit-zap-t-1", argumentAfter(args, "--name"))
	c.True(contains(args, "heddle.team=zweit"), "Team-Label fehlt: %v", args)
	c.True(contains(args, "--model=m2"), "model fehlt: %v", args)
	c.True(contains(args, "--max-cost=7"), "max-cost fehlt: %v", args)
	c.Equal("heddle-zweit-zap-t-1", acc.Str(c.Ticket(tid), "sessions", 0, "name"))
}

func TestRouting_dispatch_lehnt_agent_ausserhalb_des_teams_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", nil, "zap", 2)
	tid := routeNewIn(t, c, repo, "Zweit", routeBody)
	result := c.Fail("dispatch", tid, "--agent", "ada", "--from", "mensch")
	c.Contains(result.Stderr, "gehört nicht zu Team zweit")
	c.True(acc.Get(c.Ticket(tid), "worktree") == nil, "worktree gesetzt")
}

func TestRouting_team_limit_unterdrueckt_start(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", nil, "zap", 2)
	tid := routeNewIn(t, c, repo, "Zweit", routeBody)
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.SetTerminals([]map[string]any{
		{"address": "t8", "name": "heddle-zweit-zap-t-8", "state": "live", "status": "working"},
		{"address": "t9", "name": "heddle-zweit-zap-t-9", "state": "live", "status": "blocked"},
	})
	result := c.Fail("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stderr, "unterdrückt: voll")
	c.True(acc.Get(c.Ticket(tid), "worktree") == nil, "worktree gesetzt")
}

func TestRouting_globales_limit_unterdrueckt_start(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", nil, "zap", 4)
	tid := routeNewIn(t, c, repo, "Zweit", routeBody)
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("settings", "set", "max_sessions_total", "1", "--from", "mensch")
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": "heddle-herdr-app-ada-t-9", "state": "live", "status": "working"},
	})
	result := c.Fail("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stderr, "unterdrückt: voll")
	c.True(acc.Get(c.Ticket(tid), "worktree") == nil, "worktree gesetzt")
}

func TestRouting_orchestrator_befehle_wirken_nur_auf_das_team(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	routeAddTeam(t, c, "zweit", nil, "zap", 2)
	c.SetLive(map[string]string{
		"heddle-herdr-app-orchestrator": "th",
		"heddle-zweit-orchestrator":     "tz",
	})
	c.ClearLog()
	result := c.OK("orchestrator", "stop", "zweit")
	c.Contains(result.Stdout, "zweit beendet")
	kills := c.HCCalls("kill")
	c.Equal(1, len(kills))
	c.Equal("heddle-zweit-orchestrator", kills[0][1])
	c.Contains(c.OK("orchestrator", "status", "herdr-app").Stdout, "läuft (th)")
	c.SetLive(map[string]string{"heddle-herdr-app-orchestrator": "th"})
	c.Contains(c.OK("orchestrator", "status", "zweit").Stdout, "läuft nicht")
	c.ClearLog()
	result = c.OK("orchestrator", "start", "zweit")
	c.Contains(result.Stdout, "heddle-zweit-orchestrator")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Contains(strings.Join(runs[0], " "), "heddle-zweit-orchestrator")
	c.NotContains(strings.Join(runs[0], " "), "heddle-herdr-app-orchestrator")
}

func TestRouting_list_und_inbox_filtern_nach_team(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := routeAddTeam(t, c, "zweit", nil, "zap", 2)
	zweit := routeNewIn(t, c, repo, "Zweit", routeBody)
	herdr := c.New("Herdr")
	for _, tid := range []string{zweit, herdr} {
		c.OK("status", tid, "review", "--from", "mensch")
	}
	rows := acc.DecodeJSON[[]map[string]any](c,
		c.OK("list", "--team", "zweit", "--json"))
	c.Equal([]any{zweit}, ids(rows))
	everything := acc.DecodeJSON[[]map[string]any](c, c.OK("list", "--json"))
	c.Equal(map[string]bool{zweit: true, herdr: true}, routeIDSet(everything))

	inbox := acc.DecodeJSON[[]map[string]any](c,
		c.OK("inbox", "--team", "zweit", "--json"))
	c.Equal([]any{zweit}, routeTicketsOf(inbox))
	all := acc.DecodeJSON[[]map[string]any](c, c.OK("inbox", "--json"))
	c.Equal(map[string]bool{zweit: true, herdr: true}, routeTicketSet(all))
}

func TestRouting_alte_agenten_terminale_werden_weiter_geweckt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Alt")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body", routeBody, "--from", "mensch")
	c.SetLive(map[string]string{})
	c.OK("dispatch", tid, "--from", "mensch")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stdout, "läuft schon (heddle-zap-t-1)")
	c.Equal(0, len(c.HCCalls("run")))
	c.Equal("t7", c.HCCalls("send")[0][1])
}

// routeIDSet macht IDs aus JSON-Zeilen zu einer Menge.
func routeIDSet(rows []map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, row := range rows {
		out[acc.Str(row, "id")] = true
	}
	return out
}

// routeTicketsOf liefert die Ticket-Felder der Inbox-Zeilen.
func routeTicketsOf(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, acc.Str(row, "ticket"))
	}
	return out
}

// routeTicketSet macht Ticket-IDs einer Inbox zu einer Menge.
func routeTicketSet(rows []map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, row := range rows {
		out[acc.Str(row, "ticket")] = true
	}
	return out
}
