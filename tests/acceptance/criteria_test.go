package acceptance_test

import (
	"path/filepath"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// criteriaPipeline ist die Pipeline der Basis: zwei Schritte, beide grün.
const criteriaPipeline = `{"steps": [
  {"name": "unit", "run": "echo unit ok"},
  {"name": "lint", "run": "echo lint ok"}
]}
`

// criteriaTicket legt ein Repo mit Pipeline auf main an, ein Ticket mit
// einem Schritt- und einem manuellen Kriterium, und verteilt es.
func criteriaTicket(c *acc.Case) (repo, tid, worktree string) {
	c.T.Helper()
	repo = c.MakeRepo("repo")
	c.WriteFile(filepath.Join(repo, ".fabric", "pipeline.json"), criteriaPipeline)
	c.GitOut(repo, "add", ".fabric/pipeline.json")
	c.GitOut(repo, "commit", "-qm", "Pipeline")
	tid = c.NewIn("Import schreibt nach movies", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nImport.\n\n## Abnahmekriterien\n- [ ] siehe criterion\n\n## Grenzen\nkeine",
		"--from", "mensch")
	c.OK("criterion", "add", tid, "Unit-Tests grün", "--step", "unit", "--from", "mensch")
	c.OK("criterion", "add", tid, "Logs lesbar", "--manual", "--from", "mensch")
	c.OK("dispatch", tid, "--from", "mensch")
	matches, _ := filepath.Glob(filepath.Join(c.FakeHome, ".herdr", "worktrees", "repo", "heddle-"+tid+"-*"))
	c.True(len(matches) == 1, "Worktree fehlt: %v", matches)
	worktree = matches[0]
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	return repo, tid, worktree
}

func criteriaEvidence(c *acc.Case, tid string) map[string]any {
	c.T.Helper()
	return acc.Obj(acc.DecodeJSON[map[string]any](c, c.OK("show", tid, "--json")), "evidence")
}

func criterionState(evidence map[string]any, id string) string {
	for _, item := range acc.Objs(evidence, "criteria") {
		if acc.Str(item, "id") == id {
			return acc.Str(item, "state")
		}
	}
	return ""
}

func TestCriteria_anlegen_und_schnappschuss(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	ticket := c.Ticket(tid)
	criteria := acc.Objs(ticket, "criteria")
	c.Equal(2, len(criteria))
	c.Equal("AC-1", acc.Str(criteria[0], "id"))
	c.Equal("unit", acc.Str(criteria[0], "step"))
	c.Equal("echo unit ok", acc.Str(criteria[0], "command"))
	c.Equal("AC-2", acc.Str(criteria[1], "id"))
	c.True(acc.Bool(criteria[1], "manual"), "AC-2 sollte manuell sein")
	rows := eventsOfKind(c.Events(), "criterion")
	c.Equal(2, len(rows))
	c.Equal("AC-1", rows[0].Target)
	list := c.OK("criterion", "list", tid).Stdout
	c.Contains(list, "AC-1")
	c.Contains(list, "✗ offen")
}

func TestCriteria_unbekannter_schritt_nennt_vorhandene(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.WriteFile(filepath.Join(repo, ".fabric", "pipeline.json"), criteriaPipeline)
	c.GitOut(repo, "add", ".fabric/pipeline.json")
	c.GitOut(repo, "commit", "-qm", "Pipeline")
	tid := c.NewIn("Etwas", repo, "")
	result := c.Fail("criterion", "add", tid, "Text", "--step", "fehlt", "--from", "mensch")
	c.Contains(result.Stderr, "Schritt fehlt fehlt")
	c.Contains(result.Stderr, "unit, lint")
	result = c.Fail("criterion", "add", tid, "Text", "--from", "mensch")
	c.Contains(result.Stderr, "genau eines von --step NAME oder --manual")
}

func TestCriteria_agent_darf_nicht_festlegen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Etwas")
	result := c.Fail("criterion", "add", tid, "Text", "--manual", "--from", "zap")
	c.Contains(result.Stderr, "zap ist ein Agent")
	c.Equal(0, len(acc.List(c.Ticket(tid), "criteria")))
}

func TestCriteria_ab_doing_eingefroren(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	result := c.Fail("criterion", "edit", tid, "AC-1", "--text", "anders", "--from", "mensch")
	c.Contains(result.Stderr, "eingefroren")
	c.Fail("criterion", "edit", tid, "AC-1", "--text", "anders", "--unlock", "--from", "mensch")
	c.OK("criterion", "edit", tid, "AC-1", "--text", "anders", "--unlock",
		"--reason", "Ziel präzisiert", "--from", "mensch")
	criteria := acc.Objs(c.Ticket(tid), "criteria")
	c.Equal("anders", acc.Str(criteria[0], "text"))
	c.Equal(2, acc.Int(criteria[0], "rev"))
	rows := eventsOfKind(c.Events(), "criterion")
	c.Equal("entsperrt: Ziel präzisiert", rows[len(rows)-1].Reason)
}

func TestCriteria_volle_abnahme(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	// Ohne Prüflauf blockiert das Schritt-Kriterium die Übergabe.
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Combined(), "Abnahmekriterium AC-1 offen")

	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	evidence := criteriaEvidence(c, tid)
	c.Equal("heddle.evidence/1", acc.Str(evidence, "schema"))
	c.Equal("met", criterionState(evidence, "AC-1"))
	c.Equal("open", criterionState(evidence, "AC-2"))
	c.False(acc.Bool(evidence, "acceptable"), "AC-2 ist offen")
	// Manuelle Kriterien blockieren die Übergabe nicht.
	c.OK("handover", tid, "--from", "zap", "fertig")

	text := c.OK("show", tid).Stdout
	c.Contains(text, "## Belege")
	c.Contains(text, "✓ erfüllt")
	c.Contains(text, "Abnahme blockiert: AC-2 offen.")
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "AC-") {
			c.True(len([]rune(line)) <= 100, "Zeile zu breit: %q", line)
		}
	}

	result = c.Fail("accept", tid)
	c.Contains(result.Stderr, "Abnahme verweigert, Kriterien nicht belegt")
	c.Equal("review", acc.Str(c.Ticket(tid), "status"))

	result = c.Fail("criterion", "confirm", tid, "AC-2", "--note", "gesehen", "--from", "zap")
	c.Contains(result.Stderr, "zap ist ein Agent")
	c.Fail("criterion", "confirm", tid, "AC-1", "--note", "gesehen", "--from", "mensch")
	c.OK("criterion", "confirm", tid, "AC-2", "--note", "Logs angesehen", "--from", "mensch")
	evidence = criteriaEvidence(c, tid)
	c.Equal("met", criterionState(evidence, "AC-2"))
	c.True(acc.Bool(evidence, "acceptable"), "alle Kriterien belegt")

	c.OK("accept", tid)
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
	c.Equal(0, len(eventsOfKind(c.Events(), "accept_forced")))
	// Nach der Abnahme blockiert nichts mehr, die Karte entfällt.
	evidence = criteriaEvidence(c, tid)
	c.True(acc.Bool(evidence, "closed"), "closed erwartet")
	c.True(acc.Bool(evidence, "acceptable"), "abgenommen")
	c.NotContains(c.OK("show", tid).Stdout, "## Belege")
}

func TestCriteria_neuer_commit_macht_belege_veraltet(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := criteriaTicket(c)
	c.OK("verify", tid)
	c.Equal("met", criterionState(criteriaEvidence(c, tid), "AC-1"))
	c.CommitIn(worktree, "noch.txt", "mehr\n")
	c.Equal("stale", criterionState(criteriaEvidence(c, tid), "AC-1"))
	c.OK("verify", tid)
	c.Equal("met", criterionState(criteriaEvidence(c, tid), "AC-1"))
	// Uncommittete Änderungen an verfolgten Dateien machen den Beleg veraltet.
	c.WriteFile(filepath.Join(worktree, "aenderung.txt"), "geändert\n")
	evidence := criteriaEvidence(c, tid)
	c.Equal("stale", criterionState(evidence, "AC-1"))
	c.True(acc.Bool(evidence, "tree_dirty"), "tree_dirty erwartet")
}

func TestCriteria_geaendertes_pruefkommando_zaehlt_nicht(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := criteriaTicket(c)
	c.CommitIn(worktree, ".fabric/pipeline.json",
		`{"steps": [{"name": "unit", "run": "true"}, {"name": "lint", "run": "echo lint ok"}]}`+"\n")
	c.OK("verify", tid)
	evidence := criteriaEvidence(c, tid)
	c.Equal("missed", criterionState(evidence, "AC-1"))
	c.Equal("Prüfkommando weicht vom festgelegten ab",
		acc.Str(acc.Objs(evidence, "criteria")[0], "reason"))
	c.Contains(c.OK("show", tid).Stdout, "Kommando geändert")
}

func TestCriteria_roter_schritt_ist_verfehlt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.WriteFile(filepath.Join(repo, ".fabric", "pipeline.json"),
		`{"steps": [{"name": "unit", "run": "exit 4"}]}`+"\n")
	c.GitOut(repo, "add", ".fabric/pipeline.json")
	c.GitOut(repo, "commit", "-qm", "Pipeline")
	tid := c.NewIn("Rot", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nRot.\n\n## Abnahmekriterien\n- [ ] unit\n\n## Grenzen\nkeine",
		"--from", "mensch")
	c.OK("criterion", "add", tid, "Unit grün", "--step", "unit", "--from", "mensch")
	c.OK("dispatch", tid, "--from", "mensch")
	c.Fail("verify", tid)
	evidence := criteriaEvidence(c, tid)
	c.Equal("missed", criterionState(evidence, "AC-1"))
	item := acc.Objs(evidence, "criteria")[0]
	c.Equal(4, acc.Int(item, "evidence", "exit"))
}

func TestCriteria_accept_force_braucht_grund(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	result := c.Fail("accept", tid, "--force")
	c.Contains(result.Stderr, "--force braucht --reason")
	c.Fail("accept", tid, "--reason", "ohne force")
	c.OK("accept", tid, "--force", "--reason", "Logs prüfe ich nach dem Merge")
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
	rows := eventsOfKind(c.Events(), "accept_forced")
	c.Equal(1, len(rows))
	c.Equal("Logs prüfe ich nach dem Merge", rows[0].Reason)
	c.Contains(rows[0].Text, "AC-2 offen")
}

func TestCriteria_ohne_kriterien_unveraendert(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := gitflowReviewTicket(c)
	evidence := criteriaEvidence(c, tid)
	c.True(acc.Bool(evidence, "acceptable"), "ohne Kriterien abnehmbar")
	c.Equal(0, len(acc.List(evidence, "criteria")))
	c.NotContains(c.OK("show", tid).Stdout, "## Belege")
	c.Contains(c.OK("criterion", "list", tid).Stdout, "keine Kriterien hinterlegt")
	c.OK("accept", tid)
}

func TestCriteria_orchestrator_legt_an_aber_entsperrt_und_bestaetigt_nicht(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	c.WriteFile(filepath.Join(repo, ".fabric", "pipeline.json"), criteriaPipeline)
	c.GitOut(repo, "add", ".fabric/pipeline.json")
	c.GitOut(repo, "commit", "-qm", "Pipeline")
	tid := c.NewIn("Etwas", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] Tests grün\n- [ ] Logs lesbar\n\n## Grenzen\nkeine",
		"--from", "orchestrator")
	c.OK("criterion", "add", tid, "Tests grün", "--step", "unit", "--from", "orchestrator")
	c.OK("criterion", "add", tid, "Logs lesbar", "--manual", "--from", "orchestrator")
	c.OK("criterion", "edit", tid, "AC-2", "--text", "Logs sind lesbar", "--from", "orchestrator")
	criteria := acc.Objs(c.Ticket(tid), "criteria")
	c.Equal(2, len(criteria))
	c.Equal("orchestrator", acc.Str(criteria[0], "by"))
	c.OK("dispatch", tid, "--from", "orchestrator")
	result := c.Fail("criterion", "edit", tid, "AC-1", "--text", "x", "--unlock",
		"--reason", "anders", "--from", "orchestrator")
	c.Contains(result.Stderr, "entsperren darf nur der Mensch")
	result = c.Fail("criterion", "confirm", tid, "AC-2", "--note", "ok", "--from", "orchestrator")
	c.Contains(result.Stderr, "manuelle Kriterien bestätigt der Mensch")
}

func TestCriteria_dispatch_verlangt_festgelegte_kriterien(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.OK("settings", "set", "require_criteria", "an", "--from", "mensch")
	repo := c.MakeRepo("repo")
	tid := c.NewIn("Ohne Kriterien", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n\n## Grenzen\nkeine", "--from", "mensch")
	result := c.Fail("dispatch", tid, "--from", "orchestrator")
	c.Contains(result.Stderr, "keine Abnahmekriterien festgelegt")
	c.Contains(result.Stderr, "heddle criterion add "+tid)
	c.Equal("draft", acc.Str(c.Ticket(tid), "status"))
	c.OK("criterion", "add", tid, "es läuft", "--manual", "--from", "orchestrator")
	c.OK("dispatch", tid, "--from", "orchestrator")
	c.OK("settings", "set", "require_criteria", "aus", "--from", "mensch")
	c.Contains(c.Fail("settings", "set", "require_criteria", "vielleicht", "--from", "mensch").Stderr,
		"require_criteria braucht an oder aus")
}
