package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

const (
	prURL  = "https://github.com/test/repo/pull/7"
	branch = "heddle/T-1-kurzer-titel"

	fabricDir    = ".fabric/"
	settingsFile = "settings.json"
	keysFile     = "keys.json"
	layoutsDir   = "layouts/"
)

var heddlePaths = []string{fabricDir, settingsFile, keysFile, layoutsDir}

// reviewTicket legt ein Ticket in review an (Urteil und Handover liegen vor).
func reviewTicket(c *acceptance.Case) (repo, tid, worktree string) {
	c.T.Helper()
	return c.ReviewTicket("Kurzer Titel")
}

func setupOrigin(c *acceptance.Case, repo string, pushMain bool) string {
	c.T.Helper()
	return c.SetupOrigin(repo, pushMain)
}

func pushToOrigin(c *acceptance.Case, bare, name, filename, text string) {
	c.T.Helper()
	c.PushToOrigin(bare, name, filename, text)
}

func markMerged(c *acceptance.Case, bare string) {
	c.T.Helper()
	c.MarkMerged(bare, branch)
}

func mergeOnOrigin(c *acceptance.Case, bare string) (clone, merge string) {
	c.T.Helper()
	return c.MergeOnOrigin(bare, branch)
}

func ghEnv(c *acceptance.Case, bare string, extra map[string]string) map[string]string {
	return c.GhEnv(bare, branch, extra)
}

func bareBranch(c *acceptance.Case, bare, name string) bool {
	return c.BareBranch(bare, name)
}

func bareHas(c *acceptance.Case, bare, path string) bool {
	return c.BareHas(bare, path)
}

func acceptSteps(c *acceptance.Case, tid string) map[string]any {
	return c.AcceptSteps(tid)
}

func stepKeys(steps map[string]any) []string {
	return acceptance.StepKeys(steps)
}

func targets(rows []acceptance.Event) []string {
	out := []string{}
	for _, row := range rows {
		out = append(out, row.Target)
	}
	return out
}

func TestPrAccept_accept_oeffnet_und_mergt_pr(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	branchHead := c.GitOut(worktree, "rev-parse", "HEAD")
	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stdout, prURL)
	c.Contains(result.Stdout, "über PR")
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.Equal(prURL, acceptance.Str(ticket, "pr", "url"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
	c.Regex(`^[0-9a-f]{40}$`, acceptance.Str(ticket, "pr", "commit"))
	c.Equal([]any{}, acceptance.List(ticket, "waiting"))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	c.Equal("", c.GitOut(repo, "branch", "--list", branch))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.Equal(branchHead, c.GitOut(repo, "rev-parse", "HEAD"))
	found := false
	for _, comment := range acceptance.Objs(ticket, "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), prURL) {
			found = true
		}
	}
	c.True(found, "Kommentar mit URL fehlt")
	var prRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "pr" {
			prRows = append(prRows, row)
		}
	}
	c.True(len(prRows) > 0, "PR-Ereignis fehlt")
	c.Contains(prRows[len(prRows)-1].Text, prURL)
	var acceptRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "accept" {
			acceptRows = append(acceptRows, row)
		}
	}
	c.True(len(acceptRows) > 0, "accept-Ereignis fehlt")
	c.Contains(acceptRows[len(acceptRows)-1].Text, prURL)

	steps := acceptSteps(c, tid)
	c.Equal([]string{"cleaned", "done", "pr_merged", "pushed"}, stepKeys(steps))
	for _, key := range stepKeys(steps) {
		c.True(acceptance.Get(steps, key, "at") != nil, "%s ohne at", key)
	}
	c.Equal(prURL, acceptance.Str(steps, "pushed", "url"))
	c.Regex(`^[0-9a-f]{40}$`, acceptance.Str(steps, "pr_merged", "commit"))

	show := c.OK("show", tid).Stdout
	c.Contains(show, "Abnahme:")
	c.Contains(show, "gepusht ✓")
	c.Contains(show, "fertig ✓")
}

func TestPrAccept_accept_ohne_commits_oeffnet_keinen_pr(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	bare := setupOrigin(c, repo, true)
	mainBefore := c.GitOut(repo, "rev-parse", "HEAD")
	c.OK("handover", tid, "--from", "zap", "Nur Begründung")
	mark := c.Mark()

	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.NotContains(result.Stdout, prURL)
	c.Contains(result.Stdout, "ohne Änderung abgeschlossen")
	var creates [][]string
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "create" {
			creates = append(creates, call)
		}
	}
	c.Equal(0, len(creates))
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.True(acceptance.Bool(ticket, "no_change"), "no_change fehlt")
	c.True(acceptance.Get(ticket, "pr") == nil, "pr gesetzt")
	c.Equal(mainBefore, c.GitOut(repo, "rev-parse", "HEAD"))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	c.Equal("", c.GitOut(repo, "branch", "--list", branch))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	noop := c.EventsSince(mark, "accept_noop")
	c.Equal(1, len(noop))
	c.Contains(noop[0].Text, "ohne Änderung abgeschlossen")
	found := false
	for _, comment := range acceptance.Objs(ticket, "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "ohne Änderung abgeschlossen") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt")
	c.Equal([]string{"cleaned", "done"}, stepKeys(acceptSteps(c, tid)))
}

func TestPrAccept_accept_nach_gemergtem_pr_haengt_bei_geloeschtem_branch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.InstallGitShim()

	result := c.FailEnv(ghEnv(c, bare, map[string]string{"GIT_FAIL_BRANCH_DELETE": "1"}), "accept", tid)
	c.Contains(result.Stderr, "konnte nicht gelöscht werden")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal(prURL, acceptance.Str(ticket, "pr", "url"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
	c.Regex(`^[0-9a-f]{40}$`, acceptance.Str(ticket, "pr", "commit"))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	c.NotEqual("", c.GitOut(repo, "branch", "--list", branch))
	found := false
	for _, comment := range acceptance.Objs(ticket, "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "PR gemergt, Aufräumen unvollständig") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt")
	c.Equal([]string{"pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))

	mergesBefore := 0
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "merge" {
			mergesBefore++
		}
	}
	second := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.NotContains(second.Stderr, "nicht lesbar")
	c.Contains(second.Stdout, "angenommen")
	ticket = c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
	c.Regex(`^[0-9a-f]{40}$`, acceptance.Str(ticket, "pr", "commit"))
	c.Equal("", c.GitOut(repo, "branch", "--list", branch))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	mergesAfter := 0
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "merge" {
			mergesAfter++
		}
	}
	c.Equal(mergesBefore, mergesAfter)
	c.Equal([]string{"cleaned", "done", "pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))
}

func TestPrAccept_wiederholung_scheitert_erneut_beim_aufraeumen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.InstallGitShim()

	first := c.FailEnv(ghEnv(c, bare, map[string]string{"GIT_FAIL_BRANCH_DELETE": "1"}), "accept", tid)
	c.Equal(1, first.Code)
	second := c.FailEnv(ghEnv(c, bare, map[string]string{"GIT_FAIL_BRANCH_DELETE": "1"}), "accept", tid)
	c.Contains(second.Stderr, "konnte nicht gelöscht werden")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
	failures := 0
	for _, comment := range acceptance.Objs(ticket, "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "PR gemergt, Aufräumen unvollständig") {
			failures++
		}
	}
	c.Equal(2, failures)
	var prRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "pr" {
			prRows = append(prRows, row)
		}
	}
	c.Contains(prRows[len(prRows)-1].Text, "Aufräumen unvollständig")
	c.True(acceptance.Get(acceptSteps(c, tid), "cleaned") == nil, "cleaned gesetzt")
}

func TestPrAccept_wiederholung_meldet_den_merge_commit(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.InstallGitShim()

	first := c.FailEnv(ghEnv(c, bare, map[string]string{
		"GIT_FAIL_BRANCH_DELETE": "1", "GH_MERGE_COMMIT": "1",
	}), "accept", tid)
	c.Equal(1, first.Code)
	mergeCommit := c.GitOut(bare, "rev-parse", "refs/heads/main")
	c.CommitIn(repo, "spaeter.txt", "main läuft weiter\n")
	localHead := c.GitOut(repo, "rev-parse", "HEAD")
	c.NotEqual(mergeCommit, localHead)

	second := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(second.Stdout, mergeCommit[:7])
	c.NotContains(second.Stdout, localHead[:7])
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.Equal(mergeCommit, acceptance.Str(ticket, "pr", "commit"))
	var acceptRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "accept" {
			acceptRows = append(acceptRows, row)
		}
	}
	c.Contains(acceptRows[len(acceptRows)-1].Text, mergeCommit[:7])
}

func TestPrAccept_abbruch_nach_pushed_wird_ohne_neuen_pr_wiederaufgenommen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)

	first := c.FailEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_FAIL": "1"}), "accept", tid)
	c.Contains(first.Stderr, "PR-Merge ist fehlgeschlagen")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal([]string{"pushed"}, stepKeys(acceptSteps(c, tid)))
	c.True(acceptance.Exists(worktree), "Worktree fehlt")

	markMerged(c, bare)
	second := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(second.Stdout, "angenommen")
	c.Contains(second.Stdout, prURL)
	ticket = c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.Equal([]string{"cleaned", "done", "pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))
	creates, merges := 0, 0
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" {
			switch call[1] {
			case "create":
				creates++
			case "merge":
				merges++
			}
		}
	}
	c.Equal(1, creates)
	c.Equal(1, merges)
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	show := c.OK("show", tid).Stdout
	c.Contains(show, "Abnahme:")
	c.Contains(show, "gepusht ✓")
	c.Contains(show, "fertig ✓")
}

func TestPrAccept_abbruch_nach_cleaned_wartet_auf_den_merge_nachweis(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.InstallGitShim()

	first := c.FailEnv(ghEnv(c, bare, map[string]string{"GIT_FAIL_BRANCH_DELETE": "1"}), "accept", tid)
	c.Equal(1, first.Code)
	c.Equal([]string{"pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))

	second := c.FailEnv(ghEnv(c, bare, map[string]string{"GH_VIEW_FAIL": "1"}), "accept", tid)
	c.Contains(second.Stderr, "nicht lesbar")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal([]string{"cleaned", "pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))
	c.True(acceptance.Get(acceptSteps(c, tid), "done") == nil, "done gesetzt")
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	c.Equal("", c.GitOut(repo, "branch", "--list", branch))

	third := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(third.Stdout, "angenommen")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal([]string{"cleaned", "done", "pr_merged", "pushed"}, stepKeys(acceptSteps(c, tid)))
	creates, merges := 0, 0
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" {
			switch call[1] {
			case "create":
				creates++
			case "merge":
				merges++
			}
		}
	}
	c.Equal(1, creates)
	c.Equal(1, merges)
}

func TestPrAccept_t115_gemergter_pr_ohne_branch_wird_abgeschlossen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.False(acceptance.Exists(worktree), "Worktree blieb")

	commit := acceptance.Str(c.Ticket(tid), "pr", "commit")
	fields := map[string]any{
		"status": "review",
		"pr":     map[string]any{"url": prURL, "state": "open"},
	}
	if commit != "" {
		fields["pr"] = map[string]any{"url": prURL, "state": "open", "commit": commit}
	}
	c.PatchTicketDrop(tid, fields, "accept")
	c.Equal("", c.GitOut(repo, "branch", "--list", branch))

	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	out := result.Combined()
	c.Contains(out, "angenommen")
	c.Contains(out, "über PR")
	c.Contains(out, prURL)
	c.NotContains(out, "ohne Änderung")
	c.NotContains(out, "unknown revision")
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
}

func TestPrAccept_erster_lauf_pusht_basis_nach_origin(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	bare := setupOrigin(c, repo, false)
	c.False(bareBranch(c, bare, "main"), "main schon da")
	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stdout, prURL)
	c.True(bareBranch(c, bare, "main"), "main fehlt")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
}

func TestPrAccept_pr_traegt_handover_checks_urteil_und_ticket(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	var create []string
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "create" {
			create = call
		}
	}
	c.True(create != nil, "pr create fehlt")
	c.True(contains(create, "T-1: Kurzer Titel"), "Titel fehlt: %v", create)
	body := argumentAfter(create, "--body")
	c.Contains(body, "Fertig")
	c.Contains(body, "## Checks")
	c.Contains(body, "## Urteil")
	c.Contains(body, "Ticket: T-1")
	c.Contains(body, "heddle/T-1-kurzer-titel → main")
}

func TestPrAccept_pr_body_closes_verknuepftes_issue(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	c.PatchTicket(tid, map[string]any{"issue": map[string]any{
		"number": 12, "url": "https://github.com/test/repo/issues/12", "title": "Knopf defekt",
	}})
	bare := setupOrigin(c, repo, true)
	c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	var create []string
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "create" {
			create = call
		}
	}
	c.True(create != nil, "pr create fehlt")
	c.Contains(argumentAfter(create, "--body"), "Closes #12")
}

func TestPrAccept_merge_fehlschlag_laesst_ticket_in_review(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	result := c.FailEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_FAIL": "1"}), "accept", tid)
	c.Contains(result.Stderr, "PR-Merge ist fehlgeschlagen")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal(prURL, acceptance.Str(ticket, "pr", "url"))
	c.Equal("open", acceptance.Str(ticket, "pr", "state"))
	c.Equal([]string{"pushed"}, stepKeys(acceptSteps(c, tid)))
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
	c.True(bareBranch(c, bare, branch), "Branch fehlt")
	found := false
	for _, comment := range acceptance.Objs(ticket, "comments") {
		text := acceptance.Str(comment, "text")
		if strings.Contains(text, "pull/7") && strings.Contains(text, "merge abgelehnt") {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt")
	var prRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "pr" {
			prRows = append(prRows, row)
		}
	}
	c.Contains(prRows[len(prRows)-1].Text, "pull/7")
	c.Contains(prRows[len(prRows)-1].Text, "merge abgelehnt")
}

func TestPrAccept_accept_rot_setzt_pr_merge_zurueck(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	for name, text := range map[string]string{
		"mods/demo/main.js":            "export default {}\n",
		"mods/demo/mod.json":           "{}\n",
		"mods/demo/test/demo.test.mjs": "// Test für die Logik\n",
	} {
		c.WriteFile(filepath.Join(worktree, name), text)
	}
	c.GitOut(worktree, "add", "mods")
	c.Git(worktree, "commit", "-qm", "mods")
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Nachtrag geprüft")
	c.OK("handover", tid, "--from", "zap", "Nachtrag")
	bare := setupOrigin(c, repo, true)

	result := c.FailEnv(ghEnv(c, bare, map[string]string{
		"HERDR_APP_FAIL": "1", "GH_MERGE_COMMIT": "1",
	}), "accept", tid)
	c.True(result.Code != 0, "Exit 0")

	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal([]string{"pushed"}, stepKeys(acceptSteps(c, tid)))
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
	c.True(bareBranch(c, bare, branch), "Branch fehlt")
	c.NotEqual("", c.GitOut(repo, "branch", "--list", branch))
	c.False(bareHas(c, bare, "refs/heads/main:aenderung.txt"), "aenderung.txt auf main")

	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("inbox", "--json"))
	var attention []map[string]any
	for _, row := range rows {
		if acceptance.Str(row, "kind") == "attention" && acceptance.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.True(strings.HasPrefix(acceptance.Str(attention[0], "text"), "Merge zurückgesetzt:"),
		"text: %s", acceptance.Str(attention[0], "text"))
	c.Contains(acceptance.Str(attention[0], "text"), "kein Fenster")
}

func TestPrAccept_ohne_gh_anmeldung_lokaler_merge(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	setupOrigin(c, repo, true)
	result := c.OKEnv(ghEnv(c, "", map[string]string{"GH_AUTH_FAIL": "1"}), "accept", tid)
	c.Contains(result.Stdout, "angenommen")
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "pr") == nil, "pr gesetzt")
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "create" {
			t.Fatalf("pr create lief")
		}
	}
}

func TestPrAccept_accept_weckt_orchestrator_mit_pruefer_hinweisen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	_, tid, _ := reviewTicket(c)
	c.OK("comment", tid, "--from", "ada",
		"hinweis fabric/internal/store/store.go:596 — Hinweis eins")
	c.OK("comment", tid, "--from", "ada",
		"hinweis fabric/tests/store_test.go:261 — Hinweis zwei")
	mark := c.Mark()
	c.ClearLog()

	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	text := sends[0][2]
	c.Contains(text, "store.go:596")
	c.Contains(text, "store_test.go:261")
	c.Contains(text, tid)
	var wakes []acceptance.Event
	for _, row := range c.WakeSince(mark, tid) {
		if row.Target == "orchestrator" {
			wakes = append(wakes, row)
		}
	}
	c.Equal(1, len(wakes))
}

func TestPrAccept_accept_ohne_pruefer_hinweis_weckt_orchestrator_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	_, tid, _ := reviewTicket(c)
	c.OK("comment", tid, "--from", "ada",
		"blocker fabric/internal/store/store.go:596 — das ist blockierend")
	mark := c.Mark()
	c.ClearLog()

	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal(0, len(c.HCCalls("send")))
	var wakes []acceptance.Event
	for _, row := range c.WakeSince(mark, tid) {
		if row.Target == "orchestrator" {
			wakes = append(wakes, row)
		}
	}
	c.Equal(0, len(wakes))
}

func TestPrAccept_lokaler_accept_prueft_die_lokale_basis_trotz_origin(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, _ := reviewTicket(c)
	recorded := acceptance.Str(c.Ticket(tid), "merge", "tree")
	bare := setupOrigin(c, repo, true)
	pushToOrigin(c, bare, "lokal", "nur-origin.txt", "origin\n")

	result := c.OKEnv(ghEnv(c, "", map[string]string{"GH_AUTH_FAIL": "1"}), "accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal(recorded, c.GitOut(repo, "rev-parse", "main^{tree}"))
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "create" {
			t.Fatalf("pr create lief")
		}
	}
}

func TestPrAccept_pr_accept_prueft_die_lokale_basis_vor_origin(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	bare := setupOrigin(c, repo, true)
	c.WriteFile(filepath.Join(repo, ".fabric", "notiz.txt"), "nur local\n")
	c.GitOut(repo, "add", ".fabric/notiz.txt")
	c.GitOut(repo, "commit", "-qm", "chore: nur .fabric/ lokal")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")

	result := c.OKEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_COMMIT": "1"}), "accept", tid)
	c.Contains(result.Stdout, prURL)
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.True(bareHas(c, bare, "refs/heads/main:.fabric/notiz.txt"), "notiz fehlt")
}

func TestPrAccept_pr_accept_verweigert_neuen_merge_tree(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.SharedReviewTicket()
	oldTree := acceptance.Str(c.Ticket(tid), "merge", "tree")
	bare := setupOrigin(c, repo, true)
	c.MainChangesSharedFile(repo)
	c.GitOut(repo, "push", "-q", "origin", "main")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()

	result := c.FailEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stderr, "Merge-Stand")
	c.Contains(result.Stderr, "nicht abgenommen")
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && (call[1] == "merge" || call[1] == "create") {
			t.Fatalf("gh %s lief", call[1])
		}
	}
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "verdict") == nil, "verdict gesetzt")
	c.NotEqual(oldTree, acceptance.Str(ticket, "merge", "tree"))
	c.Equal("pass", acceptance.Str(ticket, "merge", "state"))
	c.Equal([]string{"ada"}, targets(c.WakeSince(mark, tid)))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
}

func TestPrAccept_pr_weg_verweigert_veraltetes_urteil(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	verdict := acceptance.Obj(c.Ticket(tid), "verdict")
	verdict["head"] = strings.Repeat("0", 40)
	c.PatchTicket(tid, map[string]any{"verdict": verdict})

	result := c.FailEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stderr, "Urteil gilt für HEAD")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "accept") == nil, "accept gesetzt")
	c.Equal(0, len(c.GhActions()))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
}

func TestPrAccept_gemergter_pr_ohne_pushed_schritt_ueberspringt_das_gate(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	c.GitOut(repo, "push", "-q", "origin", branch)
	c.PatchTicket(tid, map[string]any{"pr": map[string]any{"url": prURL, "state": "open"}})
	markMerged(c, bare)
	pushToOrigin(c, bare, "spaeter", "later.txt", "später\n")

	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid)
	out := result.Combined()
	c.Contains(result.Stdout, "über PR")
	c.Contains(result.Stdout, prURL)
	c.NotContains(out, "Merge-Stand")
	c.NotContains(out, "nicht abgenommen")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
	c.True(bareHas(c, bare, "refs/heads/main:later.txt"), "later.txt fehlt")
}

func TestPrAccept_revert_trifft_den_pr_merge_commit(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	for name, text := range map[string]string{
		"mods/demo/main.js":            "export default {}\n",
		"mods/demo/mod.json":           "{}\n",
		"mods/demo/test/demo.test.mjs": "// Test für die Logik\n",
	} {
		c.WriteFile(filepath.Join(worktree, name), text)
	}
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.GitOut(worktree, "add", "mods")
	c.GitOut(worktree, "commit", "-qm", "mods")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	bare := setupOrigin(c, repo, true)
	c.OKEnv(ghEnv(c, bare, nil), "accept", tid, "--pr-only")
	clone, merge := mergeOnOrigin(c, bare)
	c.WriteFile(filepath.Join(clone, "later.txt"), "später\n")
	c.GitOut(clone, "add", "later.txt")
	c.GitOut(clone, "commit", "-qm", "später")
	c.GitOut(clone, "push", "-q", "origin", "main")
	c.WriteFile(c.GhState, "MERGED")

	result := c.FailEnv(ghEnv(c, bare, map[string]string{
		"HERDR_APP_FAIL": "1", "GH_MERGE_OID": merge,
	}), "accept", tid)
	c.Contains(result.Stderr, "check rot")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(acceptSteps(c, tid), "pr_merged") == nil, "pr_merged gesetzt")
	c.NotEqual(merge, c.GitOut(bare, "rev-parse", "refs/heads/main"))
	c.True(bareHas(c, bare, "refs/heads/main:later.txt"), "later.txt fehlt")
	c.False(bareHas(c, bare, "refs/heads/main:aenderung.txt"), "aenderung.txt auf main")
}

func mergedPrMitRotemCheck(t *testing.T, c *acceptance.Case) (repo, tid, worktree, bare, merge string) {
	t.Helper()
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	for name, text := range map[string]string{
		"mods/demo/main.js":            "export default {}\n",
		"mods/demo/mod.json":           "{}\n",
		"mods/demo/test/demo.test.mjs": "// Test für die Logik\n",
	} {
		c.WriteFile(filepath.Join(worktree, name), text)
	}
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.GitOut(worktree, "add", "mods")
	c.GitOut(worktree, "commit", "-qm", "mods")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	bare = setupOrigin(c, repo, true)
	c.OKEnv(ghEnv(c, bare, nil), "accept", tid, "--pr-only")
	clone, merge := mergeOnOrigin(c, bare)
	c.WriteFile(filepath.Join(clone, "later.txt"), "später\n")
	c.GitOut(clone, "add", "later.txt")
	c.GitOut(clone, "commit", "-qm", "später")
	c.GitOut(clone, "push", "-q", "origin", "main")
	c.WriteFile(c.GhState, "MERGED")
	return repo, tid, worktree, bare, merge
}

func assertKeinRevert(t *testing.T, c *acceptance.Case, repo, tid, worktree, bare, before string) {
	t.Helper()
	c.Equal(before, c.GitOut(bare, "rev-parse", "refs/heads/main"))
	c.True(bareHas(c, bare, "refs/heads/main:aenderung.txt"), "aenderung.txt fehlt")
	c.True(bareHas(c, bare, "refs/heads/main:later.txt"), "later.txt fehlt")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
	c.True(acceptance.Get(acceptSteps(c, tid), "pr_merged") == nil, "pr_merged gesetzt")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
}

func TestPrAccept_rot_ohne_merge_commit_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree, bare, _ := mergedPrMitRotemCheck(t, c)
	before := c.GitOut(bare, "rev-parse", "refs/heads/main")

	result := c.FailEnv(ghEnv(c, bare, map[string]string{
		"HERDR_APP_FAIL": "1", "GH_HEAD": "kein-merge",
	}), "accept", tid)
	c.Contains(result.Stderr, "keinen Merge-Commit")
	assertKeinRevert(t, c, repo, tid, worktree, bare, before)
}

func TestPrAccept_rot_mit_unbekanntem_merge_commit_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree, bare, _ := mergedPrMitRotemCheck(t, c)
	before := c.GitOut(bare, "rev-parse", "refs/heads/main")
	fremd := strings.Repeat("deadbeef", 5)

	result := c.FailEnv(ghEnv(c, bare, map[string]string{
		"HERDR_APP_FAIL": "1", "GH_MERGE_OID": fremd,
	}), "accept", tid)
	c.Contains(result.Stderr, "Merge-Commit")
	c.Contains(result.Stderr, fremd)
	assertKeinRevert(t, c, repo, tid, worktree, bare, before)
}

func TestPrAccept_origin_rueckstand_prueft_den_merge_stand_neu(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.SharedReviewTicket()
	bare := setupOrigin(c, repo, true)
	pushToOrigin(c, bare, "fremd", "liste.txt", strings.Replace(acceptance.Liste, "zeile 8\n", "zeile acht\n", 1))
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()

	result := c.FailEnv(ghEnv(c, bare, nil), "accept", tid)
	out := result.Combined()
	c.Contains(out, "Merge-Stand")
	c.Contains(out, "nicht abgenommen")
	c.NotContains(out, "fast-forward")
	for _, call := range c.GhActions() {
		t.Fatalf("gh %s lief", call[1])
	}
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "verdict") == nil, "verdict gesetzt")
	c.Equal([]string{"ada"}, targets(c.WakeSince(mark, tid)))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
}

func TestPrAccept_fabric_commit_wird_rebased_und_die_basis_gepusht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	bare := setupOrigin(c, repo, true)
	c.WriteFile(filepath.Join(repo, ".fabric", "notiz.txt"), "nur fabric\n")
	c.GitOut(repo, "add", ".fabric/notiz.txt")
	c.GitOut(repo, "commit", "-qm", "chore: Fabric-Notiz")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")

	result := c.OKEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_COMMIT": "1"}), "accept", tid)
	out := result.Combined()
	c.Contains(out, prURL)
	c.NotContains(out, "fast-forward")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.True(bareHas(c, bare, "refs/heads/main:.fabric/notiz.txt"), "notiz fehlt")
	c.True(bareHas(c, bare, "refs/heads/main:aenderung.txt"), "aenderung fehlt")
}

func TestPrAccept_keys_commit_wird_rebased_und_die_basis_gepusht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	_, tid, _, bare := acceptMitHeddleCommit(t, c, keysFile)
	result := c.OKEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_COMMIT": "1"}), "accept", tid)
	c.Contains(result.Combined(), prURL)
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	for _, name := range []string{keysFile, "aenderung.txt"} {
		c.True(bareHas(c, bare, "refs/heads/main:"+name), "%s fehlt", name)
	}
}

func TestPrAccept_layout_commit_wird_rebased_und_die_basis_gepusht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	layout := layoutsDir + "fabric.json"
	_, tid, _, bare := acceptMitHeddleCommit(t, c, layout)
	result := c.OKEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_COMMIT": "1"}), "accept", tid)
	c.Contains(result.Combined(), prURL)
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	for _, name := range []string{layout, "aenderung.txt"} {
		c.True(bareHas(c, bare, "refs/heads/main:"+name), "%s fehlt", name)
	}
}

func TestPrAccept_app_konfiguration_commit_wird_rebased_und_die_basis_gepusht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	_, tid, _, bare := acceptMitHeddleCommitMessage(t, c, "chore: UI-Konfiguration (Autopilot)", settingsFile)
	result := c.OKEnv(ghEnv(c, bare, map[string]string{"GH_MERGE_COMMIT": "1"}), "accept", tid)
	c.Contains(result.Combined(), prURL)
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	for _, name := range []string{settingsFile, "aenderung.txt"} {
		c.True(bareHas(c, bare, "refs/heads/main:"+name), "%s fehlt", name)
	}
}

func acceptMitHeddleCommit(t *testing.T, c *acceptance.Case, paths ...string) (repo, tid, worktree, bare string) {
	return acceptMitHeddleCommitMessage(t, c, "chore: heddle-Konfiguration", paths...)
}

func acceptMitHeddleCommitMessage(t *testing.T, c *acceptance.Case, message string, paths ...string) (repo, tid, worktree, bare string) {
	t.Helper()
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	bare = setupOrigin(c, repo, true)
	for _, name := range paths {
		c.WriteFile(filepath.Join(repo, name), "lokal\n")
		c.GitOut(repo, "add", name)
	}
	c.GitOut(repo, "commit", "-qm", message)
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	return repo, tid, worktree, bare
}

func TestPrAccept_gemischter_commit_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	bareMain := c.GitOut(bare, "rev-parse", "refs/heads/main")
	c.WriteFile(filepath.Join(repo, settingsFile), "lokal\n")
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "fremd\n")
	c.GitOut(repo, "add", settingsFile, "fremd.txt")
	c.GitOut(repo, "commit", "-qm", "gemischter Commit")

	result := c.FailEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stderr, "fremde lokale Commits")
	c.Contains(result.Stderr, "fremd.txt")
	for _, allowed := range heddlePaths {
		c.Contains(result.Stderr, allowed)
	}
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "accept") == nil, "accept gesetzt")
	c.Equal(bareMain, c.GitOut(bare, "rev-parse", "refs/heads/main"))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
	c.Equal(0, len(c.GhActions()))
}

func TestPrAccept_fremder_lokaler_commit_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	bareMain := c.GitOut(bare, "rev-parse", "refs/heads/main")
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "fremd\n")
	c.GitOut(repo, "add", "fremd.txt")
	c.GitOut(repo, "commit", "-qm", "fremder lokaler Commit")

	result := c.FailEnv(ghEnv(c, bare, nil), "accept", tid)
	c.Contains(result.Stderr, "fremde lokale Commits")
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "accept") == nil, "accept gesetzt")
	c.Equal(bareMain, c.GitOut(bare, "rev-parse", "refs/heads/main"))
	c.False(bareBranch(c, bare, branch), "Branch blieb")
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
	c.Equal(0, len(c.GhActions()))
}

func TestPrAccept_pr_only_oeffnet_nur_den_pr(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := setupOrigin(c, repo, true)
	mainBefore := c.GitOut(bare, "rev-parse", "refs/heads/main")
	result := c.OKEnv(ghEnv(c, bare, nil), "accept", tid, "--pr-only")
	c.Contains(result.Stdout, prURL)
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal(prURL, acceptance.Str(ticket, "pr", "url"))
	c.Equal("open", acceptance.Str(ticket, "pr", "state"))
	c.True(bareBranch(c, bare, branch), "Branch fehlt")
	c.Equal(mainBefore, c.GitOut(bare, "rev-parse", "refs/heads/main"))
	c.True(acceptance.Exists(worktree), "Worktree fehlt")
	found := false
	for _, comment := range acceptance.Objs(ticket, "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), prURL) {
			found = true
		}
	}
	c.True(found, "Kommentar fehlt")
	var prRows []acceptance.Event
	for _, row := range c.Events() {
		if row.Kind == "pr" {
			prRows = append(prRows, row)
		}
	}
	c.Contains(prRows[len(prRows)-1].Text, prURL)
	c.Equal([]string{"pushed"}, stepKeys(acceptSteps(c, tid)))
}

func TestPrAccept_pr_only_ohne_github_remote_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	_, tid, _ := reviewTicket(c)
	result := c.FailEnv(ghEnv(c, "", nil), "accept", tid, "--pr-only")
	c.Equal(1, result.Code)
	c.Contains(result.Stderr, "--pr-only")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

func TestPrAccept_ohne_github_remote_lokaler_merge(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	bare := c.Path("origin.git")
	c.GitOut(c.Tmp, "init", "--bare", "-q", "-b", "main", bare)
	c.GitOut(repo, "remote", "add", "origin", bare)
	result := c.OKEnv(ghEnv(c, "", nil), "accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.NotContains(result.Stdout, "bleibt offen")
	ticket := c.Ticket(tid)
	c.Equal("done", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "pr") == nil, "pr gesetzt")
	c.False(acceptance.Exists(worktree), "Worktree blieb")
}

func TestPrAccept_lokaler_merge_meldet_offenes_issue(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetupGh()
	repo, tid, worktree := reviewTicket(c)
	c.PatchTicket(tid, map[string]any{"issue": map[string]any{
		"number": 12, "url": "https://github.com/test/repo/issues/12", "title": "Knopf defekt",
	}})
	bare := c.Path("origin.git")
	c.GitOut(c.Tmp, "init", "--bare", "-q", "-b", "main", bare)
	c.GitOut(repo, "remote", "add", "origin", bare)
	result := c.OKEnv(ghEnv(c, "", nil), "accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Contains(result.Stdout, "Issue #12 bleibt offen")
	c.Contains(result.Stdout, "kein PR-Merge ohne GitHub-Remote/gh")
	c.Equal("done", acceptance.Str(c.Ticket(tid), "status"))
	c.False(acceptance.Exists(worktree), "Worktree blieb")
}
