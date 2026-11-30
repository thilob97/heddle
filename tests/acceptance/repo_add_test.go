package acceptance_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// repoAddTeamRepos liest die Repos eines Teams aus `team list --json`.
func repoAddTeamRepos(t *testing.T, c *acc.Case, name string) []string {
	t.Helper()
	for _, row := range acc.DecodeJSON[[]map[string]any](c, c.OK("team", "list", "--json")) {
		if acc.Str(row, "name") != name {
			continue
		}
		out := []string{}
		for _, repo := range acc.List(row, "repos") {
			text, _ := repo.(string)
			out = append(out, realPath(t, text))
		}
		return out
	}
	t.Fatalf("Team %s fehlt", name)
	return nil
}

func TestRepoAdd_new_legt_repo_mit_einem_commit_auf_main_an(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "neues-repo")
	c.False(acc.Exists(path), "Pfad existiert schon")
	result := c.OK("repo", "add", path, "--team", "herdr-app", "--new", "--json", "--from", "mensch")
	data := acc.DecodeJSON[map[string]any](c, result)
	c.Equal([]any{"branch", "created", "initialized", "path", "team"},
		sortedKeys(data))
	c.Equal(realPath(t, path), acc.Str(data, "path"))
	c.Equal("herdr-app", acc.Str(data, "team"))
	c.True(acc.Bool(data, "created"), "created falsch")
	c.True(acc.Bool(data, "initialized"), "initialized falsch")
	c.Equal("main", acc.Str(data, "branch"))
	c.Equal("1", c.GitOut(path, "rev-list", "--count", "HEAD"))
	c.Equal("Initial commit", c.GitOut(path, "log", "-1", "--pretty=%s"))
	c.Equal("main", c.GitOut(path, "branch", "--show-current"))
	c.True(contains(repoAddTeamRepos(t, c, "herdr-app"), realPath(t, path)), "Repo fehlt im Team")
	found := false
	for _, event := range c.Events() {
		if event.Kind == "config" && strings.Contains(event.Text, "geändert") {
			found = true
		}
	}
	c.True(found, "config-Ereignis fehlt")
}

func TestRepoAdd_new_auf_nicht_leerem_ordner_hat_keine_nebenwirkungen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "voll")
	if err := os.MkdirAll(path, 0o777); err != nil {
		t.Fatalf("Ordner: %v", err)
	}
	marker := filepath.Join(path, "datei.txt")
	c.WriteFile(marker, "inhalt\n")
	before := repoAddTeamRepos(t, c, "herdr-app")
	result := c.Fail("repo", "add", path, "--team", "herdr-app", "--new", "--from", "mensch")
	c.Contains(result.Stderr, "nicht leer")
	c.False(acc.Exists(filepath.Join(path, ".git")), ".git wurde angelegt")
	c.True(acc.Exists(marker), "Marker fehlt")
	c.Equal(before, repoAddTeamRepos(t, c, "herdr-app"))
}

func TestRepoAdd_new_und_init_schliessen_sich_aus(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "beides")
	result := c.Fail("repo", "add", path, "--team", "herdr-app", "--new", "--init", "--from", "mensch")
	c.Contains(result.Stderr, "nicht zusammen")
	c.False(acc.Exists(path), "Pfad wurde angelegt")
}

func TestRepoAdd_vorhandenes_repo_wird_aufgenommen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	repo := c.MakeRepo("vorhanden")
	result := c.OK("repo", "add", repo, "--team", "herdr-app", "--json", "--from", "mensch")
	data := acc.DecodeJSON[map[string]any](c, result)
	c.False(acc.Bool(data, "created"), "created falsch")
	c.False(acc.Bool(data, "initialized"), "initialized falsch")
	c.Equal("main", acc.Str(data, "branch"))
	c.True(contains(repoAddTeamRepos(t, c, "herdr-app"), realPath(t, repo)), "Repo fehlt im Team")
	c.Equal("1", c.GitOut(repo, "rev-list", "--count", "HEAD"))
}

func TestRepoAdd_ordner_ohne_git_ohne_init_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "ohne-git")
	if err := os.MkdirAll(path, 0o777); err != nil {
		t.Fatalf("Ordner: %v", err)
	}
	before := repoAddTeamRepos(t, c, "herdr-app")
	result := c.Fail("repo", "add", path, "--team", "herdr-app", "--from", "mensch")
	c.Contains(result.Stderr, "--init")
	c.False(acc.Exists(filepath.Join(path, ".git")), ".git wurde angelegt")
	c.Equal(before, repoAddTeamRepos(t, c, "herdr-app"))
}

func TestRepoAdd_ordner_ohne_git_mit_init_wird_initialisiert(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "mit-git")
	if err := os.MkdirAll(path, 0o777); err != nil {
		t.Fatalf("Ordner: %v", err)
	}
	result := c.OK("repo", "add", path, "--team", "herdr-app", "--init", "--from", "mensch")
	c.Contains(result.Stdout, "(initialisiert)")
	c.True(acc.Exists(filepath.Join(path, ".git")), ".git fehlt")
	c.Equal("1", c.GitOut(path, "rev-list", "--count", "HEAD"))
	c.Equal("Initial commit", c.GitOut(path, "log", "-1", "--pretty=%s"))
	c.Equal("main", c.GitOut(path, "branch", "--show-current"))
	c.True(contains(repoAddTeamRepos(t, c, "herdr-app"), realPath(t, path)), "Repo fehlt im Team")
}

func TestRepoAdd_repo_ohne_commit_mit_init_bekommt_start_commit(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "leeres-repo")
	if err := os.MkdirAll(path, 0o777); err != nil {
		t.Fatalf("Ordner: %v", err)
	}
	c.Equal(0, c.Git(path, "init", "-q", "-b", "main").Code)
	result := c.Fail("repo", "add", path, "--team", "herdr-app", "--from", "mensch")
	c.Contains(result.Stderr, "--init")
	c.OK("repo", "add", path, "--team", "herdr-app", "--init", "--from", "mensch")
	c.Equal("1", c.GitOut(path, "rev-list", "--count", "HEAD"))
}

func TestRepoAdd_unterordner_eines_repos_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	repo := c.MakeRepo("wurzel")
	sub := filepath.Join(repo, "unter")
	if err := os.MkdirAll(sub, 0o777); err != nil {
		t.Fatalf("Ordner: %v", err)
	}
	before := repoAddTeamRepos(t, c, "herdr-app")
	result := c.Fail("repo", "add", sub, "--team", "herdr-app", "--from", "mensch")
	c.Contains(result.Stderr, "liegt im Repo")
	c.False(acc.Exists(filepath.Join(sub, ".git")), ".git wurde angelegt")
	c.Equal(before, repoAddTeamRepos(t, c, "herdr-app"))
}

func TestRepoAdd_doppeltes_repo_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	repo := c.MakeRepo("doppelt")
	c.OK("repo", "add", repo, "--team", "herdr-app", "--from", "mensch")
	result := c.Fail("repo", "add", repo, "--team", "herdr-app", "--from", "mensch")
	c.Contains(result.Stderr, "gehört schon zu Team")
}

func TestRepoAdd_unbekanntes_team_wird_vor_dem_anlegen_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "geheim")
	result := c.Fail("repo", "add", path, "--team", "gibtsnicht", "--new", "--from", "mensch")
	c.Contains(result.Stderr, "Unbekanntes Team")
	c.False(acc.Exists(path), "Pfad wurde angelegt")
}

func TestRepoAdd_neues_repo_ohne_tickets_steht_in_fab_repos(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	path := filepath.Join(c.Tmp, "frisch")
	c.OK("repo", "add", path, "--team", "herdr-app", "--new", "--from", "mensch")
	rows := acc.DecodeJSON[[]map[string]any](c, c.OK("repos", "--json"))
	paths := make([]string, 0, len(rows))
	for _, row := range rows {
		paths = append(paths, acc.Str(row, "path"))
	}
	c.True(contains(paths, realPath(t, path)), "Repo fehlt in repos: %v", paths)
}

func TestRepoAdd_fab_repos_loest_jeden_pfad_nur_einmal_auf(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("roster", "--json")
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	for n := range 5 {
		c.NewIn("Auftrag "+itoa(n), repo, "")
	}
	rows := acc.DecodeJSON[[]map[string]any](c, c.OK("repos", "--json"))
	ours := []map[string]any{}
	for _, row := range rows {
		if realPath(t, acc.Str(row, "path")) == realPath(t, repo) {
			ours = append(ours, row)
		}
	}
	c.Equal(1, len(ours))
	c.Equal(5, acc.Int(ours[0], "open_tickets"))
}

// sortedKeys liefert die Schlüssel eines JSON-Objekts sortiert.
func sortedKeys(data map[string]any) []any {
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		out = append(out, key)
	}
	return out
}
