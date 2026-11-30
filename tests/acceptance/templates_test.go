package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// tplGithubRepo legt ein Repo mit GitHub-Origin an und ordnet es dem Team zu.
func tplGithubRepo(t *testing.T, c *acc.Case) string {
	t.Helper()
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	c.GitOut(repo, "remote", "add", "origin", "https://github.com/test/repo.git")
	return repo
}

// tplGhEnv liefert die gh-Umgebung der Vorlagen-Tests.
func tplGhEnv(c *acc.Case, extra map[string]string) map[string]string {
	env := map[string]string{"GH_LOG": filepath.Join(c.Tmp, "gh.log")}
	for key, value := range extra {
		env[key] = value
	}
	return env
}

// tplTid liest die Ticket-ID aus der letzten Ausgabezeile.
func tplTid(result acc.Result) string {
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func TestTemplates_template_list_zeigt_reihenfolge(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	rows := acc.DecodeJSON[[]map[string]any](c, c.OK("template", "list", "--json"))
	names := make([]string, 0, len(rows))
	byName := map[string]map[string]any{}
	for _, row := range rows {
		names = append(names, acc.Str(row, "name"))
		byName[acc.Str(row, "name")] = row
	}
	c.Equal([]string{"bug", "feature", "refactor", "chore"}, names[:4])
	c.Equal("bug", acc.Str(byName["bug"], "path"))
	c.True(acc.Int(byName["bug"], "bytes") > 0, "bytes fehlt")
	text := c.OK("template", "list").Stdout
	c.Contains(text, "bug  ")
	c.Contains(text, " B  ")
}

func TestTemplates_template_show_und_set_roundtrip(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	raw := c.OK("template", "show", "bug").Stdout
	c.Contains(raw, "## Ziel")
	c.Contains(raw, "{satz}")

	text := "# Eigener Fehler\n\n## Ziel\n{satz}\n"
	c.OK("template", "set", "bug", "--text", text, "--from", "mensch")

	stored, found := c.TemplateGet("bug")
	c.True(found, "Vorlage fehlt")
	c.Equal(text, stored)
	c.Equal(text, c.OK("template", "show", "bug").Stdout)
	rows := acc.DecodeJSON[[]map[string]any](c, c.OK("template", "list", "--json"))
	var row map[string]any
	for _, candidate := range rows {
		if acc.Str(candidate, "name") == "bug" {
			row = candidate
		}
	}
	c.True(row != nil, "bug fehlt")
	c.Equal("bug", acc.Str(row, "path"))

	found = false
	for _, event := range c.Events() {
		if event.Kind == "config" && strings.Contains(event.Text, "Vorlage bug gespeichert") {
			found = true
		}
	}
	c.True(found, "config-Ereignis fehlt")
}

func TestTemplates_template_show_unbekannt_nennt_vorhandene(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.Fail("template", "show", "gibtsnicht")
	c.Contains(result.Stderr, "Unbekannte Vorlage")
	c.Contains(result.Stderr, "bug")
}

func TestTemplates_template_set_prueft_namen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.Fail("template", "set", "Böse", "--text", "x", "--from", "mensch")
	c.Contains(result.Stderr, "Ungültiger Vorlagename")
}

func TestTemplates_new_mit_vorlage_fuellt_satz_und_abschnitte(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := tplGithubRepo(t, c)
	result := c.OK("new", "Der Knopf klemmt", "--template", "bug", "--repo", repo)
	tid := tplTid(result)
	ticket := c.Ticket(tid)
	c.Equal("Der Knopf klemmt", acc.Str(ticket, "title"))
	for _, heading := range []string{"## Ziel", "## Kontext", "## Abnahmekriterien", "## Grenzen"} {
		c.Contains(acc.Str(ticket, "body"), heading)
	}
	c.Contains(acc.Str(ticket, "body"), "Der Knopf klemmt")
	c.NotContains(acc.Str(ticket, "body"), "{satz}")
	c.True(acc.Get(ticket, "issue") == nil, "issue gesetzt")
}

func TestTemplates_new_mit_unbekannter_vorlage_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := tplGithubRepo(t, c)
	result := c.Fail("new", "Etwas", "--template", "gibtsnicht", "--repo", repo)
	c.Contains(result.Stderr, "Unbekannte Vorlage")
}

func TestTemplates_new_issue_uebernimmt_titel_body_und_link(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := tplGithubRepo(t, c)
	result := c.OKEnv(tplGhEnv(c, map[string]string{
		"GH_ISSUE_TITLE": "Knopf defekt",
		"GH_ISSUE_BODY":  "Schritte.",
	}), "new", "--issue", "12", "--repo", repo)
	tid := tplTid(result)
	ticket := c.Ticket(tid)
	c.Equal("Knopf defekt", acc.Str(ticket, "title"))
	c.Contains(acc.Str(ticket, "body"), "Schritte.")
	c.Contains(acc.Str(ticket, "body"), "https://github.com/test/repo/issues/12")
	c.Equal(map[string]any{
		"number": float64(12),
		"url":    "https://github.com/test/repo/issues/12",
		"title":  "Knopf defekt",
	}, fabCompare(acc.Obj(ticket, "issue")))
	var created *acc.Event
	for index := range c.Events() {
		event := c.Events()[index]
		if event.Kind == "created" && event.Ticket == tid {
			created = &event
		}
	}
	c.True(created != nil, "created-Ereignis fehlt")
	c.Equal("#12 Knopf defekt", created.Text)
}

func TestTemplates_new_issue_geschlossen_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := tplGithubRepo(t, c)
	result := c.FailEnv(tplGhEnv(c, map[string]string{"GH_ISSUE_STATE": "CLOSED"}),
		"new", "--issue", "12", "--repo", repo)
	c.Contains(result.Stderr, "geschlossen")
}

func TestTemplates_new_issue_ohne_gh_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := tplGithubRepo(t, c)
	c.RemoveProgram("gh")
	result := c.FailEnv(tplGhEnv(c, nil), "new", "--issue", "12", "--repo", repo)
	c.Contains(result.Stderr, "gh")
}

func TestTemplates_new_issue_ohne_anmeldung_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := tplGithubRepo(t, c)
	result := c.FailEnv(tplGhEnv(c, map[string]string{"GH_AUTH_FAIL": "1"}),
		"new", "--issue", "12", "--repo", repo)
	c.Contains(result.Stderr, "nicht angemeldet")
}

func TestTemplates_new_issue_ohne_github_remote_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	result := c.FailEnv(tplGhEnv(c, nil), "new", "--issue", "12", "--repo", repo)
	c.Contains(result.Stderr, "GitHub-Origin")
}

func TestTemplates_new_vorlage_und_issue_schliessen_sich_aus(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := tplGithubRepo(t, c)
	result := c.Fail("new", "Etwas", "--template", "bug", "--issue", "12", "--repo", repo)
	c.Contains(result.Stderr, "schließen sich aus")
}

func TestTemplates_new_ohne_satz_und_issue_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := tplGithubRepo(t, c)
	result := c.Fail("new", "--repo", repo)
	c.Contains(result.Stderr, "--issue")
}

func TestTemplates_new_nimmt_satz_nach_strich(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := tplGithubRepo(t, c)
	result := c.OKIn(repo, "new", "--", "-Wichtig")
	tid := tplTid(result)
	c.Equal("-Wichtig", acc.Str(c.Ticket(tid), "title"))
}

func TestTemplates_issue_list_json_liest_stub(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := tplGithubRepo(t, c)
	rows := acc.DecodeJSON[[]map[string]any](c,
		c.OKEnv(tplGhEnv(c, nil), "issue", "list", "--repo", repo, "--json"))
	c.Equal(12, acc.Int(rows[0], "number"))
	c.Equal("Erster Fehler", acc.Str(rows[0], "title"))
	c.Equal("https://github.com/test/repo/issues/12", acc.Str(rows[0], "url"))
	text := c.OKEnv(tplGhEnv(c, nil), "issue", "list", "--repo", repo).Stdout
	c.Contains(text, "#12 Erster Fehler")
}

func TestTemplates_issue_list_braucht_github_remote(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo := c.MakeRepo("repo")
	result := c.FailEnv(tplGhEnv(c, nil), "issue", "list", "--repo", repo)
	c.Contains(result.Stderr, "GitHub-Origin")
}
