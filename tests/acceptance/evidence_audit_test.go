package acceptance_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

func TestEvidence_export_json_und_markdown(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := criteriaTicket(c)
	c.OK("verify", tid)
	out := c.OK("evidence", "export", tid).Stdout
	doc := acc.DecodeJSON[map[string]any](c, c.OK("evidence", "export", tid))
	c.Equal("heddle.evidence/1", acc.Str(doc, "schema"))
	c.Equal(tid, acc.Str(doc, "ticket"))
	c.Equal("Import schreibt nach movies", acc.Str(doc, "title"))
	c.True(strings.HasPrefix(acc.Str(doc, "generator"), "heddle "), "generator: %q", acc.Str(doc, "generator"))
	c.Equal("met", criterionState(doc, "AC-1"))
	c.Equal("open", criterionState(doc, "AC-2"))
	c.False(acc.Bool(doc, "acceptable"), "AC-2 ist offen")
	c.NotContains(out, worktree)

	md := c.OK("evidence", "export", tid, "--format", "markdown").Stdout
	c.Contains(md, "### Abnahme "+tid+" · ⛔ blockiert")
	c.Contains(md, "| ✓ | **AC-1** Unit-Tests grün · `unit` | erfüllt |")
	c.Contains(md, "AC-2 offen")

	path := filepath.Join(c.Home, "export", tid+".json")
	c.Contains(c.OK("evidence", "export", tid, "--out", path).Stdout, "geschrieben")
	c.Contains(c.ReadFile(path), `"schema": "heddle.evidence/1"`)
	c.Fail("evidence", "export", tid, "--format", "yaml")
	c.Fail("evidence", "export", tid, "--commit", "--format", "markdown")
}

func TestEvidence_commit_haelt_belege_gueltig(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := criteriaTicket(c)
	c.OK("verify", tid)
	c.OK("criterion", "confirm", tid, "AC-2", "--note", "Logs angesehen", "--from", "mensch")
	c.True(acc.Bool(criteriaEvidence(c, tid), "acceptable"), "vor dem Export abnehmbar")
	codeHead := strings.TrimSpace(c.GitOut(worktree, "rev-parse", "HEAD"))

	c.Contains(c.OK("evidence", "export", tid, "--commit").Stdout, "committet: .heddle/evidence/"+tid+".json")
	c.Equal("heddle: Belege für "+tid, strings.TrimSpace(c.GitOut(worktree, "log", "-1", "--format=%s")))
	c.True(strings.TrimSpace(c.GitOut(worktree, "rev-parse", "HEAD")) != codeHead, "Export-Commit fehlt")
	committed := acc.DecodeJSON[map[string]any](c, acc.Result{Stdout: c.ReadFile(filepath.Join(worktree, ".heddle", "evidence", tid+".json"))})
	c.Equal(codeHead, acc.Str(committed, "head"))
	c.True(acc.Bool(committed, "acceptable"), "Export abnehmbar")

	// Der Export-Commit ändert nur Belege: Die Karte bleibt gültig.
	evidence := criteriaEvidence(c, tid)
	c.Equal(codeHead, acc.Str(evidence, "head"))
	c.Equal("met", criterionState(evidence, "AC-1"))
	c.Equal("met", criterionState(evidence, "AC-2"))
	c.True(acc.Bool(evidence, "acceptable"), "nach dem Export abnehmbar")
	c.Contains(c.OK("evidence", "export", tid, "--commit").Stdout, "unverändert")

	// Ein Prüflauf nach dem Export-Commit belegt weiterhin den Code-HEAD.
	c.OK("verify", tid)
	c.Equal("met", criterionState(criteriaEvidence(c, tid), "AC-1"))

	// Echter Code danach macht die Belege veraltet.
	c.CommitIn(worktree, "mehr.txt", "x\n")
	c.Equal("stale", criterionState(criteriaEvidence(c, tid), "AC-1"))
}

func TestAudit_export_und_verify(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.OK("accept", tid, "--force", "--reason", "Kunde wartet")
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))

	path := filepath.Join(c.Home, "audit.json")
	c.Contains(c.OK("audit", "export", "--out", path).Stdout, "Audit-Export geschrieben")
	doc := acc.DecodeJSON[map[string]any](c, acc.Result{Stdout: c.ReadFile(path)})
	c.Equal("heddle.audit/1", acc.Str(doc, "schema"))
	c.True(regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(acc.Str(doc, "digest")), "digest: %q", acc.Str(doc, "digest"))
	summary := acc.Obj(doc, "summary")
	c.Equal(1, acc.Int(summary, "accepted"))
	c.Equal(1, acc.Int(summary, "forced"))
	tickets := acc.Objs(doc, "tickets")
	c.Equal(1, len(tickets))
	forced := acc.Objs(tickets[0], "forced")
	c.Equal(1, len(forced))
	c.Equal("Kunde wartet", acc.Str(forced[0], "reason"))
	c.Equal(2, len(acc.Objs(tickets[0], "criteria")))

	c.Contains(c.OK("audit", "verify", path).Stdout, "Audit-Export gültig")

	md := c.OK("audit", "export", "--format", "markdown").Stdout
	c.Contains(md, "# Audit-Bericht heddle")
	c.Contains(md, "Erzwungene Abnahme")
	c.Contains(md, "Kunde wartet")
	pdf := filepath.Join(c.Home, "audit.pdf")
	c.Fail("audit", "export", "--format", "pdf")
	c.OK("audit", "export", "--format", "pdf", "--out", pdf)
	data, err := os.ReadFile(pdf)
	c.True(err == nil && strings.HasPrefix(string(data), "%PDF-1.4"), "PDF fehlt")
	c.Contains(string(data), "%%EOF")

	// Neue Ereignisse nach dem Export sind in Ordnung.
	c.OK("comment", tid, "--from", "mensch", "--no-wake", "Nachtrag")
	c.Contains(c.OK("audit", "verify", path).Stdout, "neue Ereignisse")

	// Eine veränderte Datei fällt über die Prüfsumme auf.
	tampered := filepath.Join(c.Home, "audit-tampered.json")
	c.WriteFile(tampered, strings.Replace(c.ReadFile(path), "Kunde wartet", "Kunde wartete", 1))
	c.Contains(c.Fail("audit", "verify", tampered).Stderr, "Prüfsumme stimmt nicht")

	// Ein nachträglich geändertes Ereignis fällt über die Kette auf.
	c.ExecSQL("UPDATE events SET reason = 'alles gut' WHERE kind = 'accept_forced'")
	result := c.Fail("audit", "verify", path)
	c.Contains(result.Stderr, "weicht von der Ablage ab")
	c.Contains(result.Stderr, "Kettenkopf weicht ab")
}

func TestAudit_auswahl(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	first := c.New("Eins")
	c.New("Zwei")
	doc := acc.DecodeJSON[map[string]any](c, c.OK("audit", "export", "--ticket", first))
	c.Equal(1, len(acc.Objs(doc, "tickets")))
	doc = acc.DecodeJSON[map[string]any](c, c.OK("audit", "export", "--since", "2099-01-01"))
	c.Equal(0, len(acc.Objs(doc, "tickets")))
	c.Contains(c.Fail("audit", "export", "--since", "gestern").Stderr, "--since erwartet ein Datum")
	c.Fail("audit", "export", "--ticket", "T-99")
}

func TestEvidence_commit_vor_uebergabe_und_abnahme(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := criteriaTicket(c)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("criterion", "confirm", tid, "AC-2", "--note", "Logs angesehen", "--from", "mensch")
	c.OK("evidence", "export", tid, "--commit")
	// Checks und Urteil gelten für den Code-HEAD; der Beleg-Commit ändert
	// daran nichts.
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.OK("accept", tid)
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
	c.Equal(0, len(eventsOfKind(c.Events(), "accept_forced")))
}
