package acceptance_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// decFile ist der Pfad des Entscheidungslogs.
func decFile(repo string) string { return filepath.Join(repo, ".fabric", "decisions.md") }

// decLines liefert die nichtleeren Zeilen des Entscheidungslogs.
func decLines(c *acc.Case, repo string) []string {
	c.T.Helper()
	if !acc.Exists(decFile(repo)) {
		return []string{}
	}
	out := []string{}
	for _, line := range strings.Split(c.ReadFile(decFile(repo)), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// decDecisionInbox liefert die Entscheidungs-Einträge der Inbox.
func decDecisionInbox(c *acc.Case) []map[string]any {
	c.T.Helper()
	c.OK("index")
	out := []map[string]any{}
	for _, row := range acc.Objs(c.Index(), "inbox") {
		if acc.Str(row, "kind") == "decision" {
			out = append(out, row)
		}
	}
	return out
}

func TestDecisions_propose_legt_vorschlag_an_und_confirm_schreibt_eintrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")

	result := c.OK("decide", tid, "--from", "orchestrator",
		"Wir nehmen SQLite.", "--reason", "Ein File, kein Dienst.")
	c.Contains(result.Stdout, "D1")
	ticket := c.Ticket(tid)
	c.Equal(1, len(acc.List(ticket, "decision_proposals")))
	proposal := acc.Obj(ticket, "decision_proposals", 0)
	c.Equal("D1", acc.Str(proposal, "id"))
	c.Equal("Wir nehmen SQLite.", acc.Str(proposal, "text"))
	c.Equal("Ein File, kein Dienst.", acc.Str(proposal, "reason"))
	c.Equal("orchestrator", acc.Str(proposal, "by"))
	c.True(acc.Get(proposal, "at") != nil, "at fehlt")
	c.False(acc.Exists(decFile(repo)), "decisions.md existiert schon")

	rows := decDecisionInbox(c)
	c.Equal(1, len(rows))
	c.Equal(tid, acc.Str(rows[0], "ticket"))
	c.Equal("D1", acc.Str(rows[0], "proposal"))
	c.Equal("Wir nehmen SQLite.", acc.Str(rows[0], "text"))
	c.Equal("Ein File, kein Dienst.", acc.Str(rows[0], "reason"))

	c.OK("decide", "confirm", tid, "D1", "--from", "mensch")
	lines := decLines(c, repo)
	c.Equal(1, len(lines))
	entry := lines[0]
	pattern := "^- " + time.Now().Format("2006-01-02") + " · " + regexp.QuoteMeta(tid) + ": "
	c.Regex(pattern, entry)
	c.Contains(entry, "Wir nehmen SQLite.")
	c.Contains(entry, "Begründung: Ein File, kein Dienst.")
	c.Equal([]any{}, acc.List(c.Ticket(tid), "decision_proposals"))
	c.Equal(0, len(decDecisionInbox(c)))
	events := eventsOfKind(c.Events(), "decision")
	c.Equal("bestätigt: Wir nehmen SQLite.", events[len(events)-1].Text)
}

func TestDecisions_confirm_committet_nur_die_entscheidung(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	before := c.GitOut(repo, "rev-parse", "HEAD")
	c.OK("decide", tid, "--from", "orchestrator", "Bleibt so.")
	c.OK("decide", "confirm", tid, "D1", "--from", "mensch")

	c.Equal("1", c.GitOut(repo, "rev-list", "--count", before+"..HEAD"))
	lines := []string{}
	for _, line := range strings.Split(c.GitOut(repo, "show", "--name-only", "--format=%s", "HEAD"), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	c.Contains(lines[0], tid)
	c.Equal([]string{".fabric/decisions.md"}, lines[1:])
}

func TestDecisions_mensch_schreibt_direkt_ohne_vorschlag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	c.OK("decide", tid, "--from", "mensch",
		"Wir bleiben bei Python.", "--reason", "Team kennt es.")
	c.Equal(0, len(acc.List(c.Ticket(tid), "decision_proposals")))
	lines := decLines(c, repo)
	c.Equal(1, len(lines))
	c.Contains(lines[0], "Wir bleiben bei Python.")
	c.Contains(lines[0], "Begründung: Team kennt es.")
	c.Equal(0, len(decDecisionInbox(c)))
}

func TestDecisions_reject_schreibt_nichts_und_doppeltes_bestaetigen_scheitert(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	c.OK("decide", tid, "--from", "orchestrator", "Nicht übernehmen.")
	c.OK("decide", "reject", tid, "D1", "--from", "mensch")
	c.Equal(0, len(acc.List(c.Ticket(tid), "decision_proposals")))
	c.False(acc.Exists(decFile(repo)), "decisions.md existiert")
	events := eventsOfKind(c.Events(), "decision")
	c.Equal("verworfen: Nicht übernehmen.", events[len(events)-1].Text)

	c.OK("decide", tid, "--from", "orchestrator", "Doch übernehmen.")
	c.OK("decide", "confirm", tid, "D1", "--from", "mensch")
	again := c.Fail("decide", "confirm", tid, "D1", "--from", "mensch")
	c.Contains(again.Stderr, "gibt es nicht")
	c.Equal(1, len(decLines(c, repo)))
}

func TestDecisions_vorschlag_ids_zaehlen_hoch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	c.OK("decide", tid, "--from", "orchestrator", "Erste.")
	c.OK("decide", tid, "--from", "orchestrator", "Zweite.")
	got := []any{}
	for _, item := range acc.Objs(c.Ticket(tid), "decision_proposals") {
		got = append(got, acc.Str(item, "id"))
	}
	c.Equal([]any{"D1", "D2"}, got)
}

func TestDecisions_mehrzeilige_entscheidung_und_begruendung_werden_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	cases := []struct {
		args   []string
		needle string
	}{
		{[]string{"decide", tid, "--from", "orchestrator", "zwei\nzeilen"}, "Entscheidung"},
		{[]string{"decide", tid, "--from", "orchestrator", "Satz", "--reason", "zwei\nzeilen"}, "Begründung"},
	}
	for _, item := range cases {
		result := c.Fail(item.args...)
		c.Contains(result.Stderr, item.needle)
	}
	c.Equal(0, len(acc.List(c.Ticket(tid), "decision_proposals")))
	c.False(acc.Exists(decFile(repo)), "decisions.md existiert")
}

func TestDecisions_propose_ohne_repo_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Ohne Repo")
	c.PatchTicket(tid, map[string]any{"repo": nil})
	result := c.Fail("decide", tid, "--from", "orchestrator", "Wir nehmen SQLite.")
	c.Contains(result.Stderr, "kein Repo")
	c.True(acc.Get(c.Ticket(tid), "decision_proposals") == nil, "Vorschlag gesetzt")
}

func TestDecisions_confirm_haengt_am_haupt_checkout_an(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PatchTicket(tid, map[string]any{"repo": worktree})
	c.OK("decide", tid, "--from", "orchestrator", "Im Haupt-Checkout.")
	result := c.OK("decide", "confirm", tid, "D1", "--from", "mensch")
	c.Contains(result.Stdout, "decisions.md")
	c.True(acc.Exists(decFile(repo)), "decisions.md fehlt")
	c.False(acc.Exists(filepath.Join(worktree, ".fabric", "decisions.md")), "Worktree bekam decisions.md")
}

func TestDecisions_list_zeigt_offene_vorschlaege_und_bestaetigte(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Entscheidung", repo, "")
	c.OK("decide", tid, "--from", "orchestrator", "Offen.", "--reason", "Weil.")
	listing := c.OK("decide", "list").Stdout
	c.Contains(listing, tid)
	c.Contains(listing, "D1")
	c.Contains(listing, "Offen.")
	c.Contains(listing, "Begründung: Weil.")

	c.OK("decide", "confirm", tid, "D1", "--from", "mensch")
	c.Equal("Keine offenen Entscheidungs-Vorschläge",
		strings.TrimSpace(c.OK("decide", "list").Stdout))
	confirmed := c.OK("decide", "list", "--repo", repo).Stdout
	c.Contains(confirmed, "Offen.")
	c.Contains(confirmed, "Begründung: Weil.")
}

func TestDecisions_kontext_enthaelt_nur_die_letzten_fuenf_bestaetigten(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	for number := 1; number <= 6; number++ {
		c.OK("decide", tid, "--from", "mensch", "Entscheidung "+itoa(number)+".")
	}
	c.OK("decide", tid, "--from", "orchestrator", "VORSCHLAG-GEHEIM")

	text := c.OK("context", tid).Stdout
	c.Contains(text, "## Entscheidungen")
	for number := 2; number <= 6; number++ {
		c.Contains(text, "Entscheidung "+itoa(number)+".")
	}
	c.NotContains(text, "Entscheidung 1.")
	c.NotContains(text, "VORSCHLAG-GEHEIM")

	payload := acc.DecodeJSON[map[string]any](c, c.OK("context", tid, "--json"))
	c.Equal(strings.TrimSpace(text), strings.TrimSpace(acc.Str(payload, "text")))
}

func TestDecisions_kuerzung_nennt_die_entscheidungsdatei(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Kontext", repo, "")
	c.OK("decide", tid, "--from", "mensch", strings.Repeat("L", 500))
	c.OK("settings", "set", "context_limit", "140", "--from", "mensch")
	text := strings.TrimRight(c.OK("context", tid).Stdout, "\n")
	c.True(utf8Len(text) <= 140, "Text ist %d Zeichen", utf8Len(text))
	c.Contains(text, "[…] gekürzt, vollständig in")
	c.Contains(text, filepath.Join(repo, ".fabric", "decisions.md"))
}

func TestDecisions_team_kontext_nennt_bei_mehreren_repos_das_repo(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	first := c.MakeRepo("eins")
	second := c.MakeRepo("zwei")
	c.OwnRepo(first)
	c.OwnRepo(second)
	one := c.NewIn("Eins", first, "")
	two := c.NewIn("Zwei", second, "")
	c.OK("decide", one, "--from", "mensch", "Aus eins.")
	c.OK("decide", two, "--from", "mensch", "Aus zwei.")
	text := c.OK("context", "--team", "herdr-app").Stdout
	c.Contains(text, "eins: ")
	c.Contains(text, "zwei: ")
	c.Contains(text, "Aus eins.")
	c.Contains(text, "Aus zwei.")
}

// utf8Len zählt Zeichen wie Pythons len.
func utf8Len(text string) int {
	return len([]rune(text))
}
