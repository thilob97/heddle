package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// lessonInbox liefert die Lehren-Einträge der Inbox.
func lessonInbox(c *acc.Case) []map[string]any {
	c.T.Helper()
	c.OK("index")
	out := []map[string]any{}
	for _, row := range acc.Objs(c.Index(), "inbox") {
		if acc.Str(row, "kind") == "lesson" {
			out = append(out, row)
		}
	}
	return out
}

func TestLessons_propose_legt_vorschlag_und_inbox_eintrag_an(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := c.NewIn("Lehre", repo, "")
	result := c.OK("lesson", "propose", tid, "Prüfe zuerst die Tests.", "--from", "ada")
	c.Contains(result.Stdout, "L1")
	ticket := c.Ticket(tid)
	c.Equal(1, len(acc.List(ticket, "lesson_proposals")))
	proposal := acc.Obj(ticket, "lesson_proposals", 0)
	c.Equal("L1", acc.Str(proposal, "id"))
	c.Equal("Prüfe zuerst die Tests.", acc.Str(proposal, "text"))
	c.Equal("ada", acc.Str(proposal, "by"))
	c.True(acc.Get(proposal, "at") != nil, "at fehlt")

	rows := lessonInbox(c)
	c.Equal(1, len(rows))
	c.Equal(tid, acc.Str(rows[0], "ticket"))
	c.Equal("L1", acc.Str(rows[0], "proposal"))
	c.Equal("ada", acc.Str(rows[0], "from"))
	c.Equal("Prüfe zuerst die Tests.", acc.Str(rows[0], "text"))
	c.Equal(realPath(t, repo), realPath(t, acc.Str(rows[0], "repo")))
	c.True(acc.Get(rows[0], "body") == nil, "body gesetzt")
	c.True(acc.Get(rows[0], "comments") == nil, "comments gesetzt")

	events := eventsOfKind(c.Events(), "lesson")
	c.Equal("vorschlag: Prüfe zuerst die Tests.", events[len(events)-1].Text)

	// Die nächste ID zählt hoch.
	c.OK("lesson", "propose", tid, "Zweite Lehre.", "--from", "zap")
	ids := []any{}
	for _, item := range acc.Objs(c.Ticket(tid), "lesson_proposals") {
		ids = append(ids, acc.Str(item, "id"))
	}
	c.Equal([]any{"L1", "L2"}, ids)
}

func TestLessons_propose_verlangt_genau_einen_satz(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := c.NewIn("Lehre", repo, "")
	result := c.Fail("lesson", "propose", tid, "zwei\nzeilen", "--from", "ada")
	c.Contains(result.Stderr, "ein Satz")
	result = c.Fail("lesson", "propose", tid, "   ", "--from", "ada")
	c.Contains(result.Stderr, "ein Satz")
	c.Equal(0, len(acc.List(c.Ticket(tid), "lesson_proposals")))
}

func TestLessons_confirm_haengt_am_haupt_checkout_an(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PatchTicket(tid, map[string]any{"repo": worktree})
	c.OK("lesson", "propose", tid, "Erst prüfen, dann mergen.", "--from", "ada")
	result := c.OK("lesson", "confirm", tid, "L1", "--from", "mensch")
	c.Contains(result.Stdout, "lessons.md")

	target := filepath.Join(repo, ".fabric", "lessons.md")
	c.True(acc.Exists(target), "lessons.md fehlt")
	c.Equal("- Erst prüfen, dann mergen.\n", c.ReadFile(target))
	c.False(acc.Exists(filepath.Join(worktree, ".fabric", "lessons.md")), "Worktree bekam lessons.md")

	c.Equal([]any{}, acc.List(c.Ticket(tid), "lesson_proposals"))
	c.Equal(0, len(lessonInbox(c)))
	events := eventsOfKind(c.Events(), "lesson")
	c.Equal("bestätigt: Erst prüfen, dann mergen.", events[len(events)-1].Text)
}

func TestLessons_confirm_committet_nur_die_lehre(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PatchTicket(tid, map[string]any{"repo": worktree})
	before := c.GitOut(repo, "rev-parse", "HEAD")
	c.OK("lesson", "propose", tid, "Erst prüfen, dann mergen.", "--from", "ada")
	c.OK("lesson", "confirm", tid, "L1", "--from", "mensch")

	c.Equal("1", c.GitOut(repo, "rev-list", "--count", before+"..HEAD"))
	lines := []string{}
	for _, line := range strings.Split(c.GitOut(repo, "show", "--name-only", "--format=%s", "HEAD"), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	c.Contains(lines[0], tid)
	c.Equal([]string{".fabric/lessons.md"}, lines[1:])
	c.Equal("- Erst prüfen, dann mergen.\n",
		c.ReadFile(filepath.Join(repo, ".fabric", "lessons.md")))
}

func TestLessons_confirm_auf_anderem_branch_schreibt_ohne_commit(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.GitOut(repo, "checkout", "-q", "-b", "seitlich")
	tid := c.NewIn("Lehre", repo, "")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	c.OK("lesson", "propose", tid, "Seitlich schreiben.", "--from", "ada")
	c.OK("lesson", "confirm", tid, "L1", "--from", "mensch")

	target := filepath.Join(repo, ".fabric", "lessons.md")
	c.True(acc.Exists(target), "lessons.md fehlt")
	c.Equal("- Seitlich schreiben.\n", c.ReadFile(target))
	c.Equal(before, c.GitOut(repo, "rev-parse", "HEAD"))
	status := c.GitOut(repo, "status", "--porcelain", "--untracked-files=all")
	c.Contains(status, ".fabric/lessons.md")
	c.Contains(status, "??")
}

func TestLessons_discard_entfernt_ohne_lessons_datei(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	tid := c.NewIn("Lehre", repo, "")
	c.OK("lesson", "propose", tid, "Nicht übernehmen.", "--from", "ada")
	c.OK("lesson", "discard", tid, "L1", "--from", "mensch")

	c.Equal([]any{}, acc.List(c.Ticket(tid), "lesson_proposals"))
	c.False(acc.Exists(filepath.Join(repo, ".fabric", "lessons.md")), "lessons.md existiert")
	c.Equal(0, len(lessonInbox(c)))
	events := eventsOfKind(c.Events(), "lesson")
	c.Equal("verworfen: Nicht übernehmen.", events[len(events)-1].Text)
}

func TestLessons_prompts_enthalten_die_letzten_acht_lehren(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	lessons := make([]string, 0, 10)
	for number := 1; number <= 10; number++ {
		lessons = append(lessons, "- Lehre "+itoa(number))
	}
	c.WriteFile(filepath.Join(repo, ".fabric", "lessons.md"),
		strings.Join(lessons, "\n")+"\n")
	tid := c.NewIn("Prompt", repo, "")
	c.SetPrompt("prompts/preamble.md",
		"# Ticket {id}\n\n## Lehren aus früheren Tickets\n\n{lessons}\n")
	c.SetPrompt("prompts/orchestrator.md",
		"Rolle\n\n## Lehren aus früheren Tickets\n\n{lessons}\n")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body", "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n", "--from", "mensch")
	c.OK("dispatch", tid, "--from", "mensch")
	start := ctxAgentStartPrompt(c)

	c.OK("orchestrator", "start")
	orchestrated := c.ReadFile(filepath.Join(c.FakeHome, ".herdr",
		"fabric-orchestrator", "herdr-app", "AGENTS.md"))
	for _, text := range []string{start, orchestrated} {
		lines := strings.Split(text, "\n")
		c.True(contains(lines, "- Lehre 3"), "Lehre 3 fehlt")
		c.True(contains(lines, "- Lehre 10"), "Lehre 10 fehlt")
		c.False(contains(lines, "- Lehre 1"), "Lehre 1 present")
		c.False(contains(lines, "- Lehre 2"), "Lehre 2 present")
	}
}

func TestLessons_verdict_fail_weckt_orchestrator_mit_lehren_auftrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7", "heddle-orchestrator": "t0"})
	c.ClearLog()
	c.OK("verdict", tid, "fail", "--from", "ada", "Tests fehlen")
	sends := c.HCCalls("send")
	c.Equal([]any{"t7", "t0"}, []any{sends[0][1], sends[1][1]})
	c.Contains(sends[0][2], "Urteil fail")
	c.Contains(sends[1][2], "heddle lesson propose "+tid)
	c.Contains(sends[1][2], "Tests fehlen")
	c.Contains(sends[1][2], "imperativen Satz")
	c.Contains(sends[1][2], "Mensch bestätigt")
}

func TestLessons_verdict_fail_nach_kaltstart_sendet_lehren_auftrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("verdict", tid, "fail", "--from", "ada", "Tests fehlen")
	sends := c.HCCalls("send")
	c.Equal("t7", sends[0][1])
	started := [][]string{}
	for _, row := range sends {
		if row[1] == "t900" {
			started = append(started, row)
		}
	}
	c.Equal(1, len(started))
	c.Contains(started[0][2], "heddle lesson propose "+tid)
	c.Contains(started[0][2], "imperativen Satz")
}

func TestLessons_reject_weckt_orchestrator_mit_lehren_auftrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReviewTicket("Kurzer Titel")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7", "heddle-orchestrator": "t0"})
	c.ClearLog()
	c.OK("reject", tid, "Bitte mehr Tests")
	sends := c.HCCalls("send")
	c.Equal([]any{"t7", "t0"}, []any{sends[0][1], sends[1][1]})
	c.Contains(sends[1][2], "Zurückweisung")
	c.Contains(sends[1][2], "heddle lesson propose "+tid)
	c.Contains(sends[1][2], "Bitte mehr Tests")
}
