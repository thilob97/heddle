package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// ctxProject setzt den Projekt-Steckbrief eines Repos.
func ctxProject(c *acc.Case, repo, text string) {
	c.T.Helper()
	c.OK("repo", "set", repo, "project", "--text", text, "--from", "mensch")
}

// ctxBriefFile legt den Team-Brief aus einer Datei ab.
func ctxBrief(c *acc.Case, text string) {
	c.T.Helper()
	path := filepath.Join(c.Tmp, "brief.md")
	c.WriteFile(path, text)
	c.OK("team", "edit", "herdr-app", "--brief-file", path, "--from", "mensch")
}

func ctxLimit(c *acc.Case, value int) {
	c.T.Helper()
	c.OK("settings", "set", "context_limit", itoa(value), "--from", "mensch")
}

// ctxText liest den Text aus `context --json`.
func ctxText(c *acc.Case, args ...string) string {
	c.T.Helper()
	payload := acc.DecodeJSON[map[string]any](c, c.OK(append(args, "--json")...))
	return acc.Str(payload, "text")
}

func ctxTeamText(c *acc.Case) string {
	c.T.Helper()
	return ctxText(c, "context", "--team", "herdr-app")
}

// ctxAgentStartPrompt liefert den Startprompt des Agentenlaufs von zap.
func ctxAgentStartPrompt(c *acc.Case) string {
	c.T.Helper()
	for _, call := range c.HCCalls("run") {
		if contains(call, "heddle.agent=zap") {
			return call[len(call)-1]
		}
	}
	c.T.Fatalf("Agentenlauf fehlt: %v", c.HCCalls("run"))
	return ""
}

func TestContext_repo_set_project_und_show_meldet_steckbrief(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	data := acc.DecodeJSON[map[string]any](c, c.OK("repo", "show", repo, "--json"))
	c.Equal(false, acc.Bool(acc.Obj(data, "project"), "exists"))
	c.True(acc.Get(data, "project", "text") == nil, "project.text gesetzt")
	c.Contains(acc.Str(data, "project_template"), "## Zweck")
	shown := c.OK("repo", "show", repo).Stdout
	c.Contains(shown, "Steckbrief: fehlt")
	c.Contains(shown, "Vorlage für den Steckbrief")

	text := "# Steckbrief\n\nZweck: Testprojekt.\n"
	ctxProject(c, repo, text)
	target := filepath.Join(repo, ".fabric", "project.md")
	c.AssertMode(target, 0o644)
	c.Equal(text, c.ReadFile(target))
	data = acc.DecodeJSON[map[string]any](c, c.OK("repo", "show", repo, "--json"))
	c.True(acc.Bool(acc.Obj(data, "project"), "exists"), "project.exists falsch")
	c.Equal(text, acc.Str(data, "project", "text"))
	plain := c.OK("repo", "show", repo).Stdout
	c.Contains(plain, "Steckbrief: vorhanden")
	c.NotContains(plain, "Vorlage für den Steckbrief")
	c.Contains(c.OK("repos", "--add", repo).Stdout, "Steckbrief")
}

func TestContext_brief_aus_datei_list_json_und_unbekanntes_team(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	text := "Ziele: Test.\nPrioritäten: klein.\n"
	ctxBrief(c, text)
	rows := acc.DecodeJSON[[]map[string]any](c, c.OK("team", "list", "--json"))
	var entry map[string]any
	for _, row := range rows {
		if acc.Str(row, "name") == "herdr-app" {
			entry = row
		}
	}
	c.True(entry != nil, "Team fehlt")
	c.Equal(strings.TrimSpace(text), acc.Str(entry, "brief"))
	c.Contains(c.OK("team", "list").Stdout, "Brief")

	result := c.Fail("team", "edit", "gibtsnicht", "--brief", "x", "--from", "mensch")
	c.Contains(result.Stderr, "Unbekanntes Team")

	result = c.Fail("team", "edit", "herdr-app", "--brief-file",
		filepath.Join(c.Tmp, "fehlt.md"), "--from", "mensch")
	c.Contains(result.Stderr, "nicht lesbar")
}

func TestContext_langer_steckbrief_laesst_die_neueste_entscheidung_stehen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	for number := 1; number <= 5; number++ {
		c.OK("decide", tid, "--from", "mensch", "Entscheidung "+itoa(number)+".")
	}
	project := "# Steckbrief\n\n" + strings.Repeat("S", 5886)
	c.Equal(5900, utf8Len(project))
	ctxProject(c, repo, project)
	text := ctxTeamText(c)
	c.True(utf8Len(text) <= 6000, "Text ist %d Zeichen", utf8Len(text))
	c.Contains(text, "Entscheidung 5.")
	c.Contains(text, "[…] gekürzt, vollständig in")
	c.Contains(text, filepath.Join(repo, ".fabric", "project.md"))
	c.NotContains(text, filepath.Join(repo, ".fabric", "decisions.md"))
}

func TestContext_beide_quellen_zu_gross_nennt_steckbrief_und_entscheidungen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	for number := 1; number <= 5; number++ {
		c.OK("decide", tid, "--from", "mensch",
			"Entscheidung "+itoa(number)+". "+strings.Repeat("E", 1200))
	}
	ctxProject(c, repo, "# Steckbrief\n\n"+strings.Repeat("S", 5986))
	text := ctxTeamText(c)
	c.True(utf8Len(text) <= 6000, "Text ist %d Zeichen", utf8Len(text))
	c.Contains(text, filepath.Join(repo, ".fabric", "project.md"))
	c.Contains(text, filepath.Join(repo, ".fabric", "decisions.md"))
}

func TestContext_rest_unter_hinweislaenge_ueberschreitet_die_grenze_nicht(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	c.OK("decide", tid, "--from", "mensch", "Kurze Entscheidung.")
	ctxProject(c, repo, "# S"+strings.Repeat("S", 100))
	ctxLimit(c, 100000)
	base := ctxTeamText(c)
	maximum := utf8Len(base) + 8
	ctxLimit(c, maximum)
	ctxBrief(c, strings.Repeat("B", 500))
	text := ctxTeamText(c)
	c.True(utf8Len(text) <= maximum, "Text ist %d Zeichen, Grenze %d", utf8Len(text), maximum)
	c.Equal(base, text)
}

func TestContext_brief_verdraengt_die_entscheidungen_nicht(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	c.OK("decide", tid, "--from", "mensch",
		"Entscheidung bleibt. "+strings.Repeat("E", 4000)+" ENDE")
	ctxProject(c, repo, "# S"+strings.Repeat("S", 100))
	ctxBrief(c, strings.Repeat("B", 3000))
	text := ctxTeamText(c)
	c.True(utf8Len(text) <= 6000, "Text ist %d Zeichen", utf8Len(text))
	c.Contains(text, "ENDE")
	c.Contains(text, "[…] gekürzt")
}

func TestContext_gekuerzte_entscheidungen_behalten_die_neueste(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	for number := 1; number <= 5; number++ {
		c.OK("decide", tid, "--from", "mensch",
			"Entscheidung "+itoa(number)+". "+strings.Repeat("E", 1500)+" ENDE"+itoa(number))
	}
	text := ctxTeamText(c)
	c.True(utf8Len(text) <= 6000, "Text ist %d Zeichen", utf8Len(text))
	c.Contains(text, "ENDE5")
	c.Contains(text, filepath.Join(repo, ".fabric", "decisions.md"))
}

func TestContext_settings_lehnt_limit_unter_hinweislaenge_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	minimum := utf8Len("[…] gekürzt")
	for _, value := range []int{1, minimum / 2, minimum - 1} {
		result := c.Fail("settings", "set", "context_limit", itoa(value), "--from", "mensch")
		c.Contains(result.Stderr, "context_limit")
		c.Contains(result.Stderr, "0 (aus)")
		c.Contains(result.Stderr, itoa(minimum))
	}
	c.OK("settings", "set", "context_limit", "0", "--from", "mensch")
	roster := acc.DecodeAny(c, c.RosterConfig()).(map[string]any)
	c.Equal(0, acc.Int(roster, "context_limit"))
	c.OK("settings", "set", "context_limit", itoa(minimum), "--from", "mensch")
	roster = acc.DecodeAny(c, c.RosterConfig()).(map[string]any)
	c.Equal(minimum, acc.Int(roster, "context_limit"))
}

func TestContext_prompts_enthalten_steckbrief_und_brief(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	ctxProject(c, repo, "# Steckbrief\n\nZweck: Testprojekt.\n")
	ctxBrief(c, "Ziele: Kontext zeigen.\n")
	tid := c.NewIn("Kontext", repo, "")
	c.SetPrompt("prompts/preamble.md", "{context}\n")
	c.SetPrompt("prompts/orchestrator.md", "Rolle\n\n## Projekt und Team\n\n{context}\n")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body", "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n", "--from", "mensch")
	c.OK("dispatch", tid, "--from", "mensch")
	start := ctxAgentStartPrompt(c)
	for _, text := range []string{start} {
		c.Contains(text, "## Projekt-Steckbrief")
		c.Contains(text, "Zweck: Testprojekt.")
		c.Contains(text, "## Team-Brief")
		c.Contains(text, "Ziele: Kontext zeigen.")
		c.NotContains(text, "{context}")
	}
	c.OK("orchestrator", "start")
	agents := filepath.Join(c.FakeHome, ".herdr", "fabric-orchestrator", "herdr-app", "AGENTS.md")
	orchestrated := c.ReadFile(agents)
	c.Contains(orchestrated, "## Projekt-Steckbrief")
	c.Contains(orchestrated, "Zweck: Testprojekt.")
	c.Contains(orchestrated, "## Team-Brief")
	c.Contains(orchestrated, "Ziele: Kontext zeigen.")
	c.NotContains(orchestrated, "{context}")
}

func TestContext_ohne_steckbrief_und_brief_leerer_kontext(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Leer", repo, "")
	c.SetPrompt("prompts/preamble.md", "{context}\n")
	c.Equal("", ctxText(c, "context", tid))
	c.Equal("", ctxText(c, "context", "--team", "herdr-app"))
}

func TestContext_obergrenze_kuerzt_sichtbar_und_grenzfall_gleich_lang(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	ctxProject(c, repo, "# Steckbrief\n\n"+strings.Repeat("Zeile mit Inhalt.\n", 40))
	tid := c.NewIn("Grenze", repo, "")
	c.SetPrompt("prompts/preamble.md", "{context}\n")
	full := ctxText(c, "context", tid)
	c.Contains(full, "Zeile mit Inhalt.")
	c.NotContains(full, "gekürzt")
	length := utf8Len(full)

	ctxLimit(c, length)
	exact := ctxText(c, "context", tid)
	c.Equal(full, exact)
	c.NotContains(exact, "gekürzt")

	ctxLimit(c, length-1)
	clipped := ctxText(c, "context", tid)
	c.True(utf8Len(clipped) <= length-1, "Text ist %d Zeichen", utf8Len(clipped))
	c.NotEqual(full, clipped)
	c.Contains(clipped, "[…] gekürzt, vollständig in")
	c.Contains(clipped, filepath.Join(repo, ".fabric", "project.md"))
	c.True(strings.HasPrefix(full, strings.Split(clipped, "\n\n[…]")[0]), "Anfang weicht ab")
}

func TestContext_fab_context_gibt_genau_den_prompt_teil(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	ctxProject(c, repo, "# Steckbrief\n\nZweck: Anzeige.\n")
	ctxBrief(c, "Ziele: Anzeige.\n")
	tid := c.NewIn("Anzeige", repo, "")
	expected := ctxText(c, "context", tid)
	c.Equal(expected+"\n", c.OK("context", tid).Stdout)
	teamExpected := ctxText(c, "context", "--team", "herdr-app")
	c.Equal(teamExpected+"\n", c.OK("context", "--team", "herdr-app").Stdout)
	result := c.Fail("context")
	c.Contains(result.Stderr, "ID oder --team")
}

func TestContext_fab_context_json_mit_steckbrief_brief_und_obergrenze(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	ctxProject(c, repo, "# Steckbrief\n\nZweck: Anzeige.\n")
	ctxBrief(c, "Ziele: Anzeige.\n")
	ctxLimit(c, 1234)
	tid := c.NewIn("Anzeige", repo, "")

	data := acc.DecodeJSON[map[string]any](c, c.OK("context", tid, "--json"))
	c.Contains(acc.Str(data, "text"), "Zweck: Anzeige.")
	c.Contains(acc.Str(data, "text"), "Ziele: Anzeige.")
	c.Equal(utf8Len(acc.Str(data, "text")), acc.Int(data, "chars"))
	c.Equal(1234, acc.Int(data, "limit"))
	c.False(acc.Bool(data, "clipped"), "clipped gesetzt")
	c.Equal("ticket", acc.Str(data, "scope"))
	c.Equal(tid, acc.Str(data, "id"))
	c.True(acc.Get(data, "team") == nil, "team gesetzt")

	team := acc.DecodeJSON[map[string]any](c, c.OK("context", "--team", "herdr-app", "--json"))
	c.Equal("team", acc.Str(team, "scope"))
	c.Equal("herdr-app", acc.Str(team, "team"))
	c.True(acc.Get(team, "id") == nil, "id gesetzt")
	c.Contains(acc.Str(team, "text"), "Zweck: Anzeige.")
	c.Contains(acc.Str(team, "text"), "Ziele: Anzeige.")
	c.Equal(utf8Len(acc.Str(team, "text")), acc.Int(team, "chars"))
	c.Equal(1234, acc.Int(team, "limit"))
	c.False(acc.Bool(team, "clipped"), "clipped gesetzt")
}

func TestContext_fab_context_json_leer(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Leer", repo, "")
	data := acc.DecodeJSON[map[string]any](c, c.OK("context", tid, "--json"))
	c.Equal("", acc.Str(data, "text"))
	c.Equal(0, acc.Int(data, "chars"))
	c.True(acc.Int(data, "limit") >= 0, "limit negativ")
	c.Equal("ticket", acc.Str(data, "scope"))
	c.Equal(tid, acc.Str(data, "id"))

	team := acc.DecodeJSON[map[string]any](c, c.OK("context", "--team", "herdr-app", "--json"))
	c.Equal("", acc.Str(team, "text"))
	c.Equal(0, acc.Int(team, "chars"))
	c.Equal("team", acc.Str(team, "scope"))
	c.Equal("herdr-app", acc.Str(team, "team"))
	c.False(acc.Bool(team, "clipped"), "clipped gesetzt")
}

func TestContext_fab_context_json_kuerzung_kommt_aus_clip_nicht_aus_dem_wort(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	ctxProject(c, repo, "# Steckbrief\n\n"+strings.Repeat("Zeile mit Inhalt.\n", 80))
	ctxLimit(c, 200)
	tid := c.NewIn("Grenze", repo, "")
	data := acc.DecodeJSON[map[string]any](c, c.OK("context", tid, "--json"))
	c.True(acc.Bool(data, "clipped"), "clipped fehlt")
	c.True(acc.Int(data, "chars") <= 200, "chars zu groß")
	c.Equal(utf8Len(acc.Str(data, "text")), acc.Int(data, "chars"))
	c.Contains(acc.Str(data, "text"), "gekürzt")

	ctxProject(c, repo, "# Steckbrief\n\nBudget wurde gekürzt.\n")
	ctxLimit(c, 6000)
	plain := acc.DecodeJSON[map[string]any](c, c.OK("context", tid, "--json"))
	c.False(acc.Bool(plain, "clipped"), "clipped gesetzt")
	c.Contains(acc.Str(plain, "text"), "Budget wurde gekürzt.")
}
