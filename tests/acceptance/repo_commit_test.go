package acceptance_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

const repoCommitBody = "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n"

func repoCommitSet(c *acc.Case, repo, kind, text string) {
	c.OK("repo", "set", repo, kind, "--text", text, "--from", "mensch")
}

// repoCommitHead liefert (Betreff, Dateiliste) des HEAD-Commits.
func repoCommitHead(c *acc.Case, repo string) (string, []string) {
	lines := []string{}
	for _, line := range strings.Split(c.GitOut(repo, "show", "--name-only", "--format=%s", "HEAD"), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines[0], lines[1:]
}

func repoCommitAssertOnly(c *acc.Case, repo, before, subjectPrefix, file string) {
	c.Equal("1", c.GitOut(repo, "rev-list", "--count", before+"..HEAD"))
	subject, files := repoCommitHead(c, repo)
	c.True(strings.HasPrefix(subject, subjectPrefix), "Betreff: %q", subject)
	c.Equal([]string{file}, files)
}

func TestRepoCommit_repo_set_verify_committet_nur_pruefskript(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows kennt kein Ausführungsbit im Git-Index")
	}
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	text := "#!/bin/sh\necho 'ok'\nexit 0\n"
	repoCommitSet(c, repo, "verify", text)

	repoCommitAssertOnly(c, repo, before, "chore(fabric): ", ".fabric/verify.sh")
	target := filepath.Join(repo, ".fabric", "verify.sh")
	c.Equal(text, c.ReadFile(target))
	c.Equal("100755", strings.Split(c.GitOut(repo, "ls-tree", "HEAD", ".fabric/verify.sh"), " ")[0])
}

func TestRepoCommit_repo_set_lessons_committet_nur_lernnotizen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	text := "# Lernnotizen\n- Erst prüfen.\n"
	repoCommitSet(c, repo, "lessons", text)

	repoCommitAssertOnly(c, repo, before, "chore(fabric): ", ".fabric/lessons.md")
	c.Equal(text, c.ReadFile(filepath.Join(repo, ".fabric", "lessons.md")))
}

func TestRepoCommit_repo_set_project_committet_nur_steckbrief(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	text := "# Steckbrief\nZweck.\n"
	repoCommitSet(c, repo, "project", text)

	repoCommitAssertOnly(c, repo, before, "chore(fabric): ", ".fabric/project.md")
	c.Equal(text, c.ReadFile(filepath.Join(repo, ".fabric", "project.md")))
}

func TestRepoCommit_fremde_aenderungen_bleiben_unberuehrt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.WriteFile(filepath.Join(repo, "README.md"), "start\nfremd\n")
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "gestagt\n")
	added := c.Git(repo, "add", "fremd.txt")
	c.Equal(0, added.Code)
	c.WriteFile(filepath.Join(repo, "notiz.txt"), "offen\n")

	statusBefore := c.GitOut(repo, "status", "--porcelain", "--untracked-files=all")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	repoCommitSet(c, repo, "project", "# Steckbrief\nZweck.\n")

	repoCommitAssertOnly(c, repo, before, "chore(fabric): ", ".fabric/project.md")
	c.Equal(statusBefore, c.GitOut(repo, "status", "--porcelain", "--untracked-files=all"))
	c.Equal("fremd.txt", c.GitOut(repo, "diff", "--cached", "--name-only"))
	c.True(acc.Exists(filepath.Join(repo, "notiz.txt")), "notiz.txt fehlt")
	contains := false
	for _, line := range strings.Split(c.GitOut(repo, "diff", "--name-only"), "\n") {
		if line == "README.md" {
			contains = true
		}
	}
	c.True(contains, "README.md fehlt im Diff")
}

func TestRepoCommit_auf_anderem_branch_wird_nur_geschrieben(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.GitOut(repo, "checkout", "-q", "-b", "seitlich")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	repoCommitSet(c, repo, "lessons", "- Eine Lehre.\n")

	target := filepath.Join(repo, ".fabric", "lessons.md")
	c.True(acc.Exists(target), "lessons.md fehlt")
	c.Equal("- Eine Lehre.\n", c.ReadFile(target))
	c.Equal(before, c.GitOut(repo, "rev-parse", "HEAD"))
	status := c.GitOut(repo, "status", "--porcelain", "--untracked-files=all")
	c.Contains(status, ".fabric/lessons.md")
}

func TestRepoCommit_neuer_worktree_erbt_bestaetigte_lehre(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.OK("lesson", "propose", tid, "Erst prüfen, dann mergen.", "--from", "ada")
	c.OK("lesson", "confirm", tid, "L1", "--from", "mensch")

	other := c.NewIn("Zweites", repo, "")
	c.OK("assign", other, "zap", "--from", "mensch")
	c.OK("edit", other, "--body", repoCommitBody, "--from", "mensch")
	c.OK("dispatch", other, "--from", "mensch")
	second := acc.Str(c.Ticket(other), "worktree")

	target := filepath.Join(second, ".fabric", "lessons.md")
	c.True(acc.Exists(target), "lessons.md fehlt im zweiten Worktree")
	c.Equal("- Erst prüfen, dann mergen.\n", c.ReadFile(target))
}
