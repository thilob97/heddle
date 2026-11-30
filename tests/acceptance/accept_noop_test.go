package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

const noopURL = "https://github.com/test/repo/pull/7"

func noopComments(ticket map[string]any) []string {
	out := []string{}
	for _, comment := range acc.Objs(ticket, "comments") {
		out = append(out, acc.Str(comment, "text"))
	}
	return out
}

func TestAcceptNoop_handover_verweigert_no_change_mit_uncommitteten_aenderungen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.WriteFile(filepath.Join(worktree, "README.md"), "geändert\n")

	result := c.Fail("handover", tid, "--from", "zap", "Keine Änderung nötig")

	out := result.Combined()
	ticket := c.Ticket(tid)
	c.Contains(out, "uncommittete Änderungen")
	c.Contains(out, "committen")
	c.True(acc.Get(ticket, "no_change") == nil, "no_change gesetzt")
	c.Equal("doing", acc.Str(ticket, "status"))
}

func TestAcceptNoop_handover_ohne_commits_setzt_no_change(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.OK("handover", tid, "--from", "zap", "Keine Änderung nötig")

	ticket := c.Ticket(tid)
	c.Equal("review", acc.Str(ticket, "status"))
	c.True(acc.Bool(ticket, "no_change"), "no_change fehlt")
	found := false
	for _, text := range noopComments(ticket) {
		if strings.Contains(text, "ohne Änderung") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt: %v", noopComments(ticket))
	c.Contains(c.OK("show", tid).Stdout, "ohne Änderung")
}

func TestAcceptNoop_accept_ohne_commits_schliesst_lokal_ohne_merge(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.OK("handover", tid, "--from", "zap", "Keine Änderung nötig")
	mainHead := c.GitOut(repo, "rev-parse", "HEAD")
	previews := filepath.Join(c.Tmp, "previews")
	previewDir := filepath.Join(previews, tid)
	if err := os.MkdirAll(filepath.Join(previewDir, "home"), 0o777); err != nil {
		t.Fatal(err)
	}
	mark := c.Mark()

	result := c.OKEnv(map[string]string{"HEDDLE_PREVIEW_ROOT": previews}, "accept", tid)
	c.False(acc.Exists(previewDir), "Vorschau blieb liegen")

	c.Contains(result.Stdout, "ohne Änderung abgeschlossen")
	ticket := c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	c.True(acc.Bool(ticket, "no_change"), "no_change fehlt")
	c.Equal([]any{}, acc.List(ticket, "waiting"))
	c.True(acc.Get(ticket, "pr") == nil, "pr gesetzt")
	c.True(acc.Get(ticket, "merge") == nil, "merge gesetzt")
	c.Equal(mainHead, c.GitOut(repo, "rev-parse", "HEAD"))
	c.False(acc.Exists(worktree), "Worktree blieb liegen")
	c.Equal("", c.GitOut(repo, "branch", "--list", acc.Str(ticket, "branch")))

	noop := c.EventsSince(mark, "accept_noop")
	c.Equal(1, len(noop))
	c.Contains(noop[0].Text, "ohne Änderung abgeschlossen")
	c.Equal(0, len(c.EventsSince(mark, "accept")))
	found := false
	for _, text := range noopComments(ticket) {
		if strings.Contains(text, "ohne Änderung abgeschlossen") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt")
	c.NotEqual("dropped", acc.Str(ticket, "status"))
	for _, event := range c.Events() {
		c.True(event.Kind != "dropped", "unerwartetes dropped-Ereignis")
	}
}

func TestAcceptNoop_noop_braucht_einen_existierenden_branch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.OK("handover", tid, "--from", "zap", "Keine Änderung nötig")
	branch := acc.Str(c.Ticket(tid), "branch")
	c.GitOut(repo, "worktree", "remove", "--force", worktree)
	c.GitOut(repo, "branch", "-D", branch)

	result := c.Fail("accept", tid)

	out := result.Combined()
	c.Contains(out, "existiert nicht")
	c.Contains(out, "kein PR ist gemergt")
	c.NotContains(out, "ohne Änderung abgeschlossen")
	ticket := c.Ticket(tid)
	c.Equal("review", acc.Str(ticket, "status"))
	c.False(acc.Exists(worktree), "Worktree existiert")
}

func TestAcceptNoop_gemergter_pr_ist_kein_noop(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	head := c.GitOut(worktree, "rev-parse", "HEAD")
	bare := c.SetupOrigin(repo, true)
	c.PatchTicket(tid, map[string]any{
		"pr": map[string]any{"url": noopURL, "state": "merged", "commit": head},
	})
	c.WriteFile(c.GhState, "MERGED")

	result := c.OKEnv(c.GhEnv(bare, "", map[string]string{"GH_COMMIT": head}), "accept", tid)

	c.NotContains(result.Stdout, "ohne Änderung abgeschlossen")
	c.Contains(result.Stdout, "über PR")
	c.Contains(result.Stdout, noopURL)
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
}

func TestAcceptNoop_t115_ohne_branch_meldet_nicht_ohne_aenderung(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.OK("handover", tid, "--from", "zap", "Keine Änderung nötig")
	branch := acc.Str(c.Ticket(tid), "branch")
	head := c.GitOut(worktree, "rev-parse", "HEAD")
	bare := c.SetupOrigin(repo, true)
	c.GitOut(repo, "worktree", "remove", "--force", worktree)
	c.GitOut(repo, "branch", "-D", branch)
	c.PatchTicket(tid, map[string]any{
		"pr": map[string]any{"url": noopURL, "state": "open"},
	})
	c.WriteFile(c.GhState, "MERGED")

	result := c.OKEnv(c.GhEnv(bare, "", map[string]string{"GH_COMMIT": head}), "accept", tid)

	out := result.Combined()
	c.Contains(out, "über PR")
	c.NotContains(out, "ohne Änderung")
	c.NotContains(out, "unknown revision")
	ticket := c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	c.False(acc.Exists(worktree), "Worktree existiert")
}

func TestAcceptNoop_mit_commits_bleibt_normaler_merge(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.OK("handover", tid, "--from", "zap", "Fertig")

	ticket := c.Ticket(tid)
	c.True(acc.Get(ticket, "no_change") == nil, "no_change gesetzt")

	c.OK("accept", tid)

	parents := strings.Fields(c.GitOut(repo, "rev-list", "--parents", "-n", "1", "HEAD"))
	c.Equal(3, len(parents))
	c.Equal(0, c.Git(repo, "cat-file", "-e", "HEAD:aenderung.txt").Code)
	ticket = c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	c.True(acc.Get(ticket, "no_change") == nil, "no_change gesetzt")
	c.NotEqual("dropped", acc.Str(ticket, "status"))
}

func TestAcceptNoop_close_schliesst_ticket_ab_dessen_arbeit_auf_main_liegt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.DefaultRepo()
	result := c.OK("new", "Direkt auf main", "--repo", repo, "--no-wake")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	tid := strings.TrimSpace(lines[len(lines)-1])
	c.PatchTicket(tid, map[string]any{"status": "todo", "assignee": "zap"})
	c.WriteFile(filepath.Join(repo, "direkt.txt"), "fertig\n")
	c.Git(repo, "add", "direkt.txt")
	c.Git(repo, "commit", "-qm", "direkt auf main")
	commit := c.GitOut(repo, "rev-parse", "HEAD")

	result = c.OK("close", tid, "--commit", commit, "--note", "ohne Branch")

	c.Contains(result.Stdout, "abgeschlossen")
	ticket := c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	found := false
	for _, text := range noopComments(ticket) {
		if strings.Contains(text, commit[:7]) && strings.Contains(text, "ohne Branch") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt: %v", noopComments(ticket))
}

func TestAcceptNoop_close_verweigert_commit_der_nicht_auf_main_liegt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.DefaultRepo()
	result := c.OK("new", "Fremd", "--repo", repo, "--no-wake")
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	tid := strings.TrimSpace(lines[len(lines)-1])
	c.Git(repo, "checkout", "-qb", "seitenzweig")
	c.WriteFile(filepath.Join(repo, "seite.txt"), "x\n")
	c.Git(repo, "add", "seite.txt")
	c.Git(repo, "commit", "-qm", "seitenzweig")
	commit := c.GitOut(repo, "rev-parse", "HEAD")
	c.Git(repo, "checkout", "-q", "main")

	result = c.Fail("close", tid, "--commit", commit)

	c.Contains(result.Stderr, "liegt nicht auf main")
	c.NotEqual("done", acc.Str(c.Ticket(tid), "status"))
}
