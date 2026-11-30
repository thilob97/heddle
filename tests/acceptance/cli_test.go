package acceptance_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

func TestCli_help_listet_alle_befehle(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("--help")
	for _, command := range []string{
		"new", "list", "show", "diff", "edit", "status", "assign", "link", "comment",
		"attach", "dispatch", "verify", "verdict", "handover", "accept",
		"reject", "drop", "wake", "orchestrator", "agents", "inbox", "index",
	} {
		c.Contains(result.Stdout, command)
	}
	c.Contains(result.Stdout, "Ticket aus einem Satz anlegen")
	c.Contains(result.Stdout, "Abnahme")
	c.Contains(result.Stdout, "Abhängigkeiten")
}

func TestCli_fab_laeuft_ueber_symlink(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	link := c.Path("heddle-link")
	if runtime.GOOS == "windows" {
		link += ".exe"
	}
	c.Symlink(acceptance.HeddleBin, link)
	result := c.Exec(link, nil, c.Tmp, "--help").OK(t)
	c.Contains(result.Stdout, "BEFEHL")
}

func TestCli_new_speichert_repo_titel_und_kommentar(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	sentence := "Ein " + strings.Repeat("sehr ", 30) + "langer Satz"
	result := c.OK("new", sentence, "--repo", repo)
	tid := strings.TrimSpace(result.Stdout)
	c.Equal("T-1", tid)
	ticket := c.Ticket(tid)
	c.Equal(realPath(t, repo), acceptance.Str(ticket, "repo"))
	c.True(len(acceptance.Str(ticket, "title")) <= 80, "Titel zu lang")
	c.True(strings.HasPrefix(acceptance.Str(ticket, "body"), "## Auftrag\n"), "Body: %q", acceptance.Str(ticket, "body"))
	c.Equal("draft", acceptance.Str(ticket, "status"))
	c.Equal("mensch", acceptance.Str(ticket, "created_by"))
	c.Equal("mensch", acceptance.Str(ticket, "comments", 0, "author"))
	c.Contains(acceptance.Str(ticket, "comments", 0, "text"), "@orchestrator")
}

func TestCli_list_status_und_json(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	first := c.New("Erstes")
	second := c.New("Zweites")
	c.OK("status", first, "todo", "--from", "mensch")
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("list", "--json"))
	c.Equal([]any{first, second}, ids(rows))
	c.Equal("todo", acceptance.Str(rows[0], "status"))
	drafts := acceptance.DecodeJSON[[]map[string]any](c, c.OK("list", "--status", "draft", "--json"))
	c.Equal([]any{second}, ids(drafts))
	c.Contains(c.OK("list").Stdout, first)
	result := c.Fail("list", "--status", "quatsch")
	c.Contains(result.Stderr, "Unbekannter Status")
}

func TestCli_show_json_und_text(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Zeigen")
	data := acceptance.DecodeJSON[map[string]any](c, c.OK("show", tid, "--json"))
	c.Equal(tid, acceptance.Str(data, "id"))
	c.True(acceptance.Get(data, "comments") != nil, "comments fehlt")
	c.True(acceptance.Get(data, "sessions") != nil, "sessions fehlt")
	text := c.OK("show", tid).Stdout
	c.Contains(text, "# "+tid+" Zeigen")
	c.Contains(text, "## Verlauf")
}

func TestCli_edit_body_file_und_fehler(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Bearbeiten")
	path := c.Path("body.md")
	c.WriteFile(path, "## Ziel\nneu\n")
	c.OK("edit", tid, "--body-file", path, "--from", "mensch")
	c.Equal("## Ziel\nneu\n", acceptance.Str(c.Ticket(tid), "body"))
	c.Contains(c.Fail("edit", tid, "--from", "mensch").Stderr, "Nichts zu ändern")
	c.Contains(c.Fail("edit", tid, "--body-file", c.Path("fehlt.md"), "--from", "mensch").Stderr,
		"nicht lesbar")
}

func TestCli_status_done_ist_verboten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Status")
	c.Contains(c.Fail("status", tid, "done", "--from", "mensch").Stderr, "nur über heddle accept")
	c.Contains(c.Fail("status", tid, "quatsch", "--from", "mensch").Stderr, "Unbekannter Status")
}

func TestCli_status_dropped_ist_verboten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Verwerfen")
	result := c.Fail("status", tid, "dropped", "--from", "mensch")
	c.Contains(result.Stderr, "heddle drop "+tid)
	c.Equal("draft", acceptance.Str(c.Ticket(tid), "status"))
	for _, row := range c.Events() {
		c.True(row.Kind != "status", "unerwartetes Status-Ereignis")
	}
}

func TestCli_assign_prueft_den_roster(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Zu")
	c.Contains(c.Fail("assign", tid, "fremd", "--from", "mensch").Stderr,
		"gehört nicht zu Team herdr-app")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.Equal("zap", acceptance.Str(c.Ticket(tid), "assignee"))
	assigned := eventsOfKind(c.Events(), "assigned")
	c.True(len(assigned) > 0, "assigned fehlt")
	c.Equal("zap", assigned[len(assigned)-1].Target)
}

func TestCli_link_ohne_zyklen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	first := c.New("A")
	second := c.New("B")
	c.OK("link", first, "--blocked-by", second, "--from", "mensch")
	c.Equal([]any{second}, acceptance.List(c.Ticket(first), "blocked_by"))
	c.Contains(c.Fail("link", second, "--blocked-by", first, "--from", "mensch").Stderr, "Zyklus")
	c.Equal([]any{}, acceptance.List(c.Ticket(second), "blocked_by"))
	c.Contains(c.Fail("link", first, "--blocked-by", first, "--from", "mensch").Stderr, "auf sich selbst")
}

func TestCli_fehler_sind_deutsch_und_brechen_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.Fail("show", "T-99")
	c.True(strings.HasPrefix(result.Stderr, "Fehler:"), "stderr: %s", result.Stderr)
	c.Contains(result.Stderr, "gibt es nicht")
	c.Contains(c.Fail("show", "quatsch").Stderr, "Ungültige Ticket-ID")
	c.Contains(c.Fail("comment", "T-1", "--from", "mensch").Stderr, "Fehler:")
}

func TestCli_orchestrator_start_status_stop(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetLive(map[string]string{})
	c.Contains(c.OK("orchestrator", "status").Stdout, "läuft nicht")
	c.ClearLog()
	c.OK("orchestrator", "start")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Contains(strings.Join(runs[0], " "), "heddle-herdr-app-orchestrator")
	agents := filepath.Join(c.FakeHome, ".herdr", "fabric-orchestrator", "herdr-app", "AGENTS.md")
	c.Contains(c.ReadFile(agents), "Orchestrator-Rolle")
	c.SetLive(map[string]string{"heddle-orchestrator": "t0"})
	result := c.Fail("orchestrator", "start")
	c.Contains(result.Stderr, "läuft schon")
	c.Contains(c.OK("orchestrator", "status").Stdout, "läuft (t0)")
	c.ClearLog()
	c.OK("orchestrator", "stop")
	c.True(len(c.HCCalls("kill")) > 0, "kill fehlt")
}

func TestCli_orchestrator_start_haengt_ihn_in_den_fabric_space(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetLive(map[string]string{})
	c.ClearLog()
	c.ClearHerdrLog()
	c.OK("orchestrator", "start")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	labels := map[string]string{}
	for _, part := range runs[0] {
		if strings.HasPrefix(part, "herdr.") {
			key, value, _ := strings.Cut(part, "=")
			labels[key] = value
		}
	}
	c.Equal("sp-fabric", labels["herdr.space"])
	c.True(strings.HasPrefix(labels["herdr.tab"], "tb"), "Tab: %q", labels["herdr.tab"])
	renames := c.HerdrCalls("do")
	c.Equal(1, len(renames))
	c.Equal("tab.rename", renames[0][1])
	c.Equal(labels["herdr.tab"], argumentAfter(renames[0], "--id"))
	c.Equal("Orchestrator", argumentAfter(renames[0], "--name"))
}

func TestCli_orchestrator_start_meldet_seitenleiste_im_ereignis(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetLive(map[string]string{})
	c.ClearLog()
	result := c.OKEnv(map[string]string{"HERDR_APP_FAIL": "1"}, "orchestrator", "start")
	c.Contains(result.Stdout, "Herdr-Seitenleiste")
	starts := eventsOfKind(c.Events(), "orchestrator")
	c.True(len(starts) > 0, "orchestrator-Ereignis fehlt")
	text := starts[len(starts)-1].Text
	c.Equal("gestartet", strings.SplitN(text, " (", 2)[0])
	c.Contains(text, "Herdr-Seitenleiste")
}

func TestCli_agents_json_und_text(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.New("Team")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5"})
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	c.Equal(4, acceptance.Int(payload, "max_sessions"))
	c.Equal("ada", acceptance.Str(payload, "reviewer"))
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(payload, "agents")))
	found := false
	for _, row := range acceptance.Objs(payload, "sessions") {
		if acceptance.Str(row, "name") == "heddle-zap-t-1" {
			found = true
		}
	}
	c.True(found, "Session fehlt")
	text := c.OK("agents").Stdout
	c.Contains(text, "zap")
	c.Contains(text, "heddle-zap-t-1")
}

func TestCli_agents_zeigt_untätige_sessions(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Team")
	c.PatchTicket(tid, map[string]any{
		"sessions": []any{map[string]any{
			"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t5", "started_at": 1,
		}},
	})
	c.SetTerminals([]map[string]any{
		{"address": "t5", "name": "heddle-zap-t-1", "state": "live", "status": "idle"},
	})
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	var row map[string]any
	for _, item := range acceptance.Objs(payload, "sessions") {
		if acceptance.Str(item, "name") == "heddle-zap-t-1" {
			row = item
		}
	}
	c.Equal("idle", acceptance.Str(row, "status"))
	c.Contains(c.OK("agents").Stdout, "heddle-zap-t-1 (t5, T-1, idle)")
}

func TestCli_agents_fuehrt_session_je_terminal_zusammen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Team")
	c.PatchTicket(tid, map[string]any{
		"sessions": []any{
			map[string]any{"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t3", "started_at": 1},
			map[string]any{"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t4", "started_at": 2},
		},
	})
	c.SetLive(map[string]string{"heddle-zap-t-1": "t4"})
	text := c.OK("agents").Stdout
	c.Equal(1, strings.Count(text, "heddle-zap-t-1"))
	c.Contains(text, "t4")
	c.NotContains(text, "t3")
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	var rows []map[string]any
	for _, row := range acceptance.Objs(payload, "sessions") {
		if acceptance.Str(row, "name") == "heddle-zap-t-1" {
			rows = append(rows, row)
		}
	}
	c.Equal(1, len(rows))
	c.Equal("t4", acceptance.Str(rows[0], "terminal"))
	var zap map[string]any
	for _, row := range acceptance.Objs(payload, "agents") {
		if acceptance.Str(row, "name") == "zap" {
			zap = row
		}
	}
	c.Equal([]any{"heddle-zap-t-1"}, names(acceptance.Objs(zap, "running")))
}

func TestCli_agents_zeigt_beendete_session_als_beendet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Team")
	c.PatchTicket(tid, map[string]any{
		"sessions": []any{map[string]any{
			"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t6", "started_at": 1,
		}},
	})
	c.SetLive(map[string]string{})
	text := c.OK("agents").Stdout
	c.Contains(text, "heddle-zap-t-1")
	c.Contains(text, "· beendet")
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	c.Equal([]any{}, acceptance.List(payload, "sessions"))
}

func TestCli_inbox_json_und_index(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Inbox")
	c.OK("comment", tid, "--from", "zap", "@mensch bitte")
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("inbox", "--json"))
	found := false
	for _, row := range rows {
		if acceptance.Str(row, "kind") == "question" {
			found = true
		}
	}
	c.True(found, "question fehlt")
	c.Contains(c.OK("index").Stdout, "heddle.db/read_models")
	c.True(c.Index() != nil, "Index-Lesemodell fehlt")
}

func TestCli_kommentar_gibt_zeile_pro_name(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Namen")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	result := c.OK("comment", tid, "--from", "zap", "@ada @unbekannt @zap selbst")
	var lines []string
	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.HasPrefix(line, "@") {
			lines = append(lines, line)
		}
	}
	c.Equal([]string{"@ada: geweckt", "@zap: kein Wecken: du bist der Autor"}, lines)
}

func TestCli_wake_von_hand_nutzt_die_regeln(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Hand")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	result := c.OK("wake", tid, "ada", "--from", "zap", "bitte prüfen")
	c.Contains(result.Stdout, "geweckt")
	sends := c.HCCalls("send")
	c.True(len(sends) > 0, "send fehlt")
	c.Equal("t1", sends[len(sends)-1][1])
	c.Contains(sends[len(sends)-1][2], "bitte prüfen")
	c.Contains(c.OK("wake", tid, "zap", "--from", "zap", "selbst").Stdout, "kein Wecken")
}

// -- T-17: Blaupausen und Teams

func TestCli_hilfe_nennt_blueprint_und_team(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("--help")
	c.Contains(result.Stdout, "blueprint")
	c.Contains(result.Stdout, "team")
}

func TestCli_blueprint_anlegen_aendern_und_entfernen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	prompt := filepath.Join(c.RosterDir, "prompts", "neo.md")
	result := c.OK("blueprint", "add", "neo",
		"--role", "umsetzer",
		"--color", "c3",
		"--argv-json", `["omp", "--model", "m1"]`,
		"--prompt-text", "Neue Rolle\n",
		"--from", "mensch")
	c.Contains(result.Stdout, "Blaupause „neo“ angelegt")
	c.Contains(result.Stdout, "Rolle umsetzer")
	c.Contains(result.Stdout, "Farbe c3")
	c.Contains(result.Stdout, "Prompt prompts/neo.md")
	text, found := c.PromptGet("prompts/neo.md")
	c.True(found, "Prompt fehlt")
	c.Equal("Neue Rolle\n", text)
	c.False(acceptance.Exists(prompt), "Prompt-Datei wurde angelegt")
	rows := blueprintRows(c)
	c.Equal("umsetzer", acceptance.Str(rows["neo"], "role"))
	c.Equal("c3", acceptance.Str(rows["neo"], "color"))
	c.Equal([]any{"omp", "--model", "m1"}, acceptance.List(rows["neo"], "argv"))
	c.Contains(c.OK("blueprint", "list").Stdout, "neo")

	result = c.OK("blueprint", "edit", "neo",
		"--rename", "nova",
		"--role", "pruefer",
		"--argv-json", `["true"]`,
		"--from", "mensch")
	c.Contains(result.Stdout, "Blaupause")
	c.Contains(result.Stdout, "geändert")
	c.Contains(result.Stdout, "pruefer")
	c.Contains(result.Stdout, "nova")
	rows = blueprintRows(c)
	c.True(rows["neo"] == nil, "neo blieb")
	c.Equal("pruefer", acceptance.Str(rows["nova"], "role"))
	c.Equal([]any{"true"}, acceptance.List(rows["nova"], "argv"))
	if text, found := c.PromptGet("prompts/neo.md"); found {
		c.Equal("", text)
		t.Fatalf("Prompt neo blieb")
	}
	text, found = c.PromptGet("prompts/nova.md")
	c.True(found, "Prompt nova fehlt")
	c.Equal("Neue Rolle\n", text)
	c.False(acceptance.Exists(prompt), "Prompt-Datei neo wurde angelegt")
	c.False(acceptance.Exists(filepath.Join(c.RosterDir, "prompts", "nova.md")),
		"Prompt-Datei nova wurde angelegt")

	result = c.OK("blueprint", "rm", "nova", "--from", "mensch")
	c.Contains(result.Stdout, "Blaupause „nova“ entfernt; Prompt prompts/nova.md bleibt erhalten")
	c.True(blueprintRows(c)["nova"] == nil, "nova blieb")
	text, found = c.PromptGet("prompts/nova.md")
	c.True(found, "Prompt nova fehlt")
	c.Equal("Neue Rolle\n", text)
	c.False(acceptance.Exists(filepath.Join(c.RosterDir, "prompts", "nova.md")),
		"Prompt-Datei nova wurde angelegt")
	c.Contains(c.Fail("blueprint", "rm", "zap", "--from", "mensch").Stderr, "herdr-app")
}

func TestCli_team_anlegen_aendern_und_entfernen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("zweit")
	members := `[{"blueprint": "zap", "model": "m2", "max_cost": 5}, {"blueprint": "ada"}]`
	result := c.OK("team", "add", "zweit",
		"--repo", repo,
		"--members-json", members,
		"--reviewer", "ada",
		"--max-sessions", "3",
		"--orchestrator-argv-json", `["true"]`,
		"--from", "mensch")
	c.Contains(result.Stdout, "Team „zweit“ angelegt")
	c.Contains(result.Stdout, "1 Repo(s)")
	c.Contains(result.Stdout, "Mitglieder zap, ada")
	c.Contains(result.Stdout, "Prüfer ada")
	c.Contains(result.Stdout, "max_sessions 3")
	rows := teamRows(c)
	c.Equal([]any{realPath(t, repo)}, acceptance.List(rows["zweit"], "repos"))
	c.Equal("ada", acceptance.Str(rows["zweit"], "reviewer"))
	c.Equal(3, acceptance.Int(rows["zweit"], "max_sessions"))
	c.Equal([]any{"zap", "ada"}, blueprintNames(acceptance.Objs(rows["zweit"], "members")))
	expanded := map[string]map[string]any{}
	for _, item := range acceptance.Objs(rows["zweit"], "agents") {
		expanded[acceptance.Str(item, "name")] = item
	}
	c.True(contains(acceptance.Strs(expanded["zap"], "argv"), "--model=m2"), "model fehlt: %v", acceptance.Strs(expanded["zap"], "argv"))
	c.True(contains(acceptance.Strs(expanded["zap"], "argv"), "--max-cost=5"), "max-cost fehlt")
	text := c.OK("team", "list").Stdout
	c.Contains(text, "zweit")
	c.Contains(text, "Prüfer ada")
	c.Contains(text, realPath(t, repo))
	c.Contains(text, "Mitglieder zap, ada")
	c.Contains(text, "Übersteuerungen zap: model=m2, max-cost=5")

	result = c.Fail("team", "add", "kollision",
		"--repo", repo,
		"--members-json", `[{"blueprint": "zap"}]`,
		"--reviewer", "zap",
		"--from", "mensch")
	c.Contains(result.Stderr, "zweit")

	other := c.MakeRepo("drittes")
	result = c.Fail("team", "add", "schlecht",
		"--repo", other,
		"--members-json", `[{"blueprint": "zap"}]`,
		"--reviewer", "ada",
		"--from", "mensch")
	c.Contains(result.Stderr, "Prüfer")

	result = c.OK("team", "edit", "zweit",
		"--max-sessions", "5",
		"--members-json", `[{"blueprint": "zap"}, {"blueprint": "ada"}]`,
		"--from", "mensch")
	c.Contains(result.Stdout, "Team")
	c.Contains(result.Stdout, "geändert")
	c.Contains(result.Stdout, "max_sessions 3 → 5")
	rows = teamRows(c)
	c.Equal(5, acceptance.Int(rows["zweit"], "max_sessions"))
	expanded = map[string]map[string]any{}
	for _, item := range acceptance.Objs(rows["zweit"], "agents") {
		expanded[acceptance.Str(item, "name")] = item
	}
	c.Equal([]any{"true"}, acceptance.List(expanded["zap"], "argv"))

	c.Contains(c.OK("team", "rm", "zweit", "--from", "mensch").Stdout, "Team „zweit“ entfernt")
	c.True(teamRows(c)["zweit"] == nil, "zweit blieb")
	c.True(teamRows(c)["herdr-app"] != nil, "herdr-app fehlt")

	agents := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(agents, "agents")))
	roster := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal("herdr-app", acceptance.Str(roster, "team"))
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(roster, "agents")))
}

func TestCli_settings_set_max_sessions_total(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("settings", "set", "max_sessions_total", "12", "--from", "mensch")
	c.Regex(`max_sessions_total: .* → 12`, result.Stdout)
	roster := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal(12, acceptance.Int(roster, "max_sessions_total"))
}

// -- T-24: Mitglieder aller Teams

func twoTeamRoster(t *testing.T, c *acceptance.Case) (repo1, repo2 string) {
	t.Helper()
	repo1 = realPath(t, c.MakeRepo("repo1"))
	repo2 = realPath(t, c.MakeRepo("repo2"))
	c.WriteRoster(map[string]any{
		"blueprints": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": []any{"true"}},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
				"prompt": "prompts/ada.md", "argv": []any{"true"}},
			map[string]any{"name": "bob", "role": "umsetzer", "color": "c3",
				"prompt": "prompts/bob.md", "argv": []any{"true"}},
		},
		"teams": []any{
			map[string]any{
				"name":         "herdr-app",
				"repos":        []any{repo1},
				"members":      []any{map[string]any{"blueprint": "zap"}},
				"orchestrator": map[string]any{"argv": []any{"true"}, "prompt": "prompts/orchestrator.md"},
				"reviewer":     "zap",
				"max_sessions": 4,
			},
			map[string]any{
				"name":         "zwei",
				"repos":        []any{repo2},
				"members":      []any{map[string]any{"blueprint": "bob"}, map[string]any{"blueprint": "ada"}},
				"orchestrator": map[string]any{"argv": []any{"true"}, "prompt": "prompts/orchestrator.md"},
				"reviewer":     "ada",
				"max_sessions": 4,
			},
		},
	})
	return repo1, repo2
}

func TestCli_assign_prueft_das_team_des_tickets(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, repo2 := twoTeamRoster(t, c)
	tid := strings.TrimSpace(c.OK("new", "Ticket im zweiten Team", "--repo", repo2, "--no-wake").Stdout)
	c.OK("assign", tid, "bob", "--from", "mensch")
	c.Equal("bob", acceptance.Str(c.Ticket(tid), "assignee"))
	result := c.Fail("assign", tid, "zap", "--from", "mensch")
	c.Contains(result.Stderr, "Team zwei")
	c.Equal("bob", acceptance.Str(c.Ticket(tid), "assignee"))
}

func TestCli_agents_json_und_text_nennen_alle_teams(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, repo2 := twoTeamRoster(t, c)
	c.OK("new", "Ticket im zweiten Team", "--repo", repo2, "--no-wake")
	rows := map[string]map[string]any{}
	for _, row := range acceptance.Objs(acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json")), "agents") {
		rows[acceptance.Str(row, "name")] = row
	}
	c.True(rows["bob"] != nil, "bob fehlt")
	c.Equal([]any{"zwei"}, acceptance.List(rows["bob"], "teams"))
	c.Equal([]any{"herdr-app"}, acceptance.List(rows["zap"], "teams"))
	c.Contains(c.OK("agents").Stdout, "Teams: zwei")
}

func TestCli_agents_running_bleibt_beim_eigenen_agenten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, repo2 := twoTeamRoster(t, c)
	c.OK("new", "Ticket im zweiten Team", "--repo", repo2, "--no-wake")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5", "heddle-zwei-bob-t-2": "t6"})
	rows := map[string]map[string]any{}
	for _, row := range acceptance.Objs(acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json")), "agents") {
		rows[acceptance.Str(row, "name")] = row
	}
	c.Equal([]any{"heddle-zap-t-1"}, names(acceptance.Objs(rows["zap"], "running")))
	c.Equal([]any{"heddle-zwei-bob-t-2"}, names(acceptance.Objs(rows["bob"], "running")))
	c.Equal([]any{}, acceptance.List(rows["ada"], "running"))
}

func TestCli_verdict_mit_altem_head_bucht_nicht_auf_neuen_head(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	old := c.GitOut(worktree, "rev-parse", "HEAD")
	c.CommitIn(worktree, "nachher.txt", "neu\n")
	result := c.Fail("verdict", tid, "pass", "--from", "ada", "--head", old, "alter Stand")
	c.Contains(result.Stderr, "neuer Commit")
	c.Contains(result.Stderr, old[:7])
	c.True(acceptance.Get(c.Ticket(tid), "verdict") == nil, "Urteil wurde gebucht")
	fresh := c.GitOut(worktree, "rev-parse", "HEAD")
	c.OK("verdict", tid, "pass", "--from", "ada", "--head", fresh, "neuer Stand")
	c.Equal(fresh, acceptance.Str(c.Ticket(tid), "verdict", "head"))
}

func TestCli_accept_verweigert_urteil_auf_altem_head(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	old := c.GitOut(worktree, "rev-parse", "HEAD")
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.CommitIn(worktree, "nachher.txt", "neu\n")
	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "Urteil gilt für HEAD "+old[:7])
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal(old, acceptance.Str(ticket, "verdict", "head"))
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
}

func TestCli_katalog_enthaelt_alle_oeffentlichen_befehle(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	catalog := acceptance.DecodeJSON[[]map[string]any](c, c.OK("commands", "--json"))
	paths := map[string]bool{}
	for _, entry := range catalog {
		parts := acceptance.Strs(entry, "path")
		paths[strings.Join(parts, " ")] = true
		if len(parts) == 0 {
			t.Fatalf("leerer Pfad")
		}
		c.True(acceptance.Str(entry, "help") != "", "Hilfe fehlt für %v", parts)
	}
	c.True(paths["new"], "new fehlt")
	c.True(paths["team add"], "team add fehlt")
	c.False(paths["autopilot run"], "interne Aktion fehlt")
}

// ------------------------------------------------------------- Kleinkram

func ids(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, acceptance.Str(row, "id"))
	}
	return out
}

func names(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, acceptance.Str(row, "name"))
	}
	return out
}

func blueprintNames(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, acceptance.Str(row, "blueprint"))
	}
	return out
}

func eventsOfKind(rows []acceptance.Event, kind string) []acceptance.Event {
	out := []acceptance.Event{}
	for _, row := range rows {
		if row.Kind == kind {
			out = append(out, row)
		}
	}
	return out
}

func argumentAfter(args []string, flag string) string {
	for index, arg := range args {
		if arg == flag && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

func blueprintRows(c *acceptance.Case) map[string]map[string]any {
	rows := map[string]map[string]any{}
	c.T.Helper()
	for _, row := range acceptance.DecodeJSON[[]map[string]any](c, c.OK("blueprint", "list", "--json")) {
		rows[acceptance.Str(row, "name")] = row
	}
	return rows
}

func teamRows(c *acceptance.Case) map[string]map[string]any {
	rows := map[string]map[string]any{}
	c.T.Helper()
	for _, row := range acceptance.DecodeJSON[[]map[string]any](c, c.OK("team", "list", "--json")) {
		rows[acceptance.Str(row, "name")] = row
	}
	return rows
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	absolute, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("Pfad %s: %v", path, err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return absolute
	}
	return resolved
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
