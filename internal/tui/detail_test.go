package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/thilob97/heddle/internal/subagents"
)

// detailFakeSource erweitert die Testquelle um Zusatzdaten.
type detailFakeSource struct {
	*fakeSource
	extras DetailExtras
	diffs  map[string]string
}

func (s *detailFakeSource) LoadDetailExtras(context.Context, string, int64) (DetailExtras, error) {
	return s.extras, nil
}

func (s *detailFakeSource) LoadDiffFile(_ context.Context, _ string, path string) (string, error) {
	text, ok := s.diffs[path]
	if !ok {
		return "", errors.New("kein Diff")
	}
	return text, nil
}

func richTicket() *TicketDetail {
	maxCost := 20.0
	return &TicketDetail{
		ID: "T-1", Title: "Kassenzettel als PDF", Status: "review",
		Body:     "## Auftrag\n\nBitte A5.\n\n## Abnahmekriterien\n- [x] PDF entsteht\n- [ ] Test deckt den Fall ab\n",
		Assignee: "zap", Repo: "/tmp/kasse", Base: "main", Branch: "t-1-pdf",
		Worktree: "/tmp/kasse-t-1", CreatedAt: 500, UpdatedAt: 2000, CreatedBy: "mensch",
		MaxCost: &maxCost,
		Comments: []Comment{
			{N: 1, At: 1500, Author: "mensch", Text: "Bitte @ada prüfen.", Mentions: []string{"ada"}},
		},
		BlockedBy: []string{"T-4"}, Waiting: []string{"review"},
		Checks:  &CheckRun{State: "pass", RunID: 42, At: 1800, Head: "$ go test", Tail: "ok  heddle"},
		Verdict: &Verdict{State: "pass", By: "ada", Summary: "sieht gut aus", At: 1900},
		Waits: &Waits{TotalMS: 3_600_000, Stages: []WaitStage{
			{Key: "doing", Label: "In Arbeit", MS: 3_000_000},
			{Key: "review", Label: "Prüfung", MS: 600_000, Open: true},
		}},
		Attachments:       []Attachment{{Name: "beleg.png", Path: "/tmp/beleg.png", At: 1700}},
		DecisionProposals: []Proposal{{ID: "D1", At: 1900, By: "ada", Text: "A5 beibehalten", Reason: "Papier"}},
		LessonProposals:   []Proposal{{ID: "L1", At: 1950, By: "zap", Text: "Immer erst lesen."}},
		Sessions:          []Session{{Agent: "zap", Name: "kasse-1", Terminal: "tty1", Status: "running", Cost: 1.5}},
	}
}

func richExtras() DetailExtras {
	now := int64(2100)
	return DetailExtras{
		ID: "T-1",
		Events: []EventItem{
			{At: 1600, Kind: "wake", Actor: "zap", Text: "gestartet"},
			{At: 1750, Kind: "status", Actor: "zap", Text: "review"},
		},
		Diff: &DiffSummary{
			ID: "T-1", Base: "main", Branch: "t-1-pdf", Head: "abcdef123456",
			Files: []DiffFile{
				{Path: "a.go", Added: 3, Deleted: 1},
				{Path: "b.go", Added: 2, Deleted: 0},
			},
			Commits: []DiffCommit{{Hash: "abcdef123456", Short: "abcdef1", Subject: "PDF bauen", Author: "zap"}},
		},
		Attachments: []ResolvedAttachment{{Name: "beleg.png", Path: "/tmp/beleg.png", At: 1700, Exists: true}},
		Sessions: []subagents.Entry{{
			Ticket: new("T-1"), Agent: "zap", Session: "kasse-1",
			Subagents: []*subagents.Node{{
				ID: "s1", Name: "tests", Status: "running", UpdatedAt: now,
				Summary: new("prüft PDF"),
			}},
		}},
	}
}

// detailModel öffnet T-1 mit reichen Zusatzdaten.
func detailModel(t *testing.T) (*Model, *detailFakeSource, *fakeExecutor) {
	t.Helper()
	model, base, executor, _ := newTestModel(t)
	base.tickets["T-1"] = richTicket()
	source := &detailFakeSource{
		fakeSource: base,
		extras:     richExtras(),
		diffs: map[string]string{
			"a.go": "--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n-alt\n+neu\n",
			"b.go": "--- a/b.go\n+++ b/b.go\n@@ -0,0 +1 @@\n+neu\n",
		},
	}
	model.source = source
	loadIndex(t, model)
	cmd := model.openTicket("T-1")
	runCommand(t, model, cmd)
	return model, source, executor
}

// allTicketLines baut alle vier Reiter des Hauptfensters für einen Vergleich.
func allTicketLines(model *Model) string {
	savedTab, savedKey := model.mainTab, model.detail.mainCacheKey
	defer func() {
		model.mainTab, model.detail.mainCacheKey = savedTab, savedKey
	}()
	lines := make([]string, 0, 256)
	for _, tab := range []mainTab{tabTicket, tabHistory, tabChanges, tabDiff} {
		model.mainTab = tab
		model.detail.mainCacheKey = ""
		lines = append(lines, model.ticketMainLines(maxInt(100, model.mainContentWidth()))...)
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// detailPressRun sendet Tasten und führt die zurückgegebenen Befehle aus, damit
// self-exec-Aktionen wie im laufenden Programm abschließen.
func detailPressRun(t *testing.T, model *Model, messages ...tea.Msg) {
	t.Helper()
	for _, msg := range messages {
		_, cmd := model.Update(msg)
		runCommand(t, model, cmd)
	}
}

func TestDetailZeigtAlleAbschnitte(t *testing.T) {
	model, _, _ := detailModel(t)
	view := allTicketLines(model)
	for _, want := range []string{
		"Kassenzettel als PDF", "Prüfung", "Zuständig", "zap", "Team", "Fabric",
		"Repo", "Branch", "Basis", "Worktree", "max 20.00",
		"Liegezeiten", "In Arbeit", "Blocker", "wartet auf T-4",
		"Prüflauf", "pass", "Urteil", "sieht gut aus", "Abnahmekriterien 1/2",
		"Entscheidung D1", "A5 beibehalten", "Lehre L1",
		"Bitte", "ada", "Verlauf", "Wecken", "gestartet",
		"Sitzungen", "kasse-1", "tests", "prüft PDF",
		"Anhänge", "beleg.png", "Änderungen", "+3", "PDF bauen", "angesehen 0/2",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("Abschnitt %q fehlt:\n%s", want, view)
		}
	}
}

func TestDetailAktionsOverlays(t *testing.T) {
	model, _, executor := detailModel(t)
	if model.detail.Ticket == nil || model.detail.Ticket.Status != "review" {
		t.Fatalf("Ticket = %+v", model.detail.Ticket)
	}

	// Status
	detailPressRun(t, model, keyRunes("s"))
	if model.overlay == nil || model.overlay.kind != overlayStatus {
		t.Fatalf("Status-Overlay = %+v", model.overlay)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "status T-1 draft --from mensch")

	// Zuweisen
	detailPressRun(t, model, keyRunes("a"))
	if model.overlay == nil || !model.overlay.hasInput {
		t.Fatalf("Zuweisen-Overlay = %+v", model.overlay)
	}
	model.overlay.input.SetValue("ada")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "assign T-1 ada --from mensch")

	// Prüfen
	detailPressRun(t, model, keyRunes("v"))
	detailLastCall(t, executor, "verify T-1 --from mensch")
	if executor.calls[len(executor.calls)-1].Timeout != DefaultLongTimeout {
		t.Fatal("verify ohne langes Zeitlimit")
	}

	// Beauftragen
	detailPressRun(t, model, keyRunes("d"))
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.overlay == nil || model.overlay.kind != overlayConfirm {
		t.Fatalf("Dispatch-Bestätigung = %+v", model.overlay)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "dispatch T-1 --from mensch")

	// Wecken
	detailPressRun(t, model, keyRunes("w"))
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.overlay == nil || model.overlay.kind != overlayWakeText {
		t.Fatalf("Wecktext = %+v", model.overlay)
	}
	model.overlay.input.SetValue("bitte")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "wake T-1 zap --from mensch -- bitte")

	// Zurückweisen
	detailPressRun(t, model, keyRunes("R"))
	model.overlay.input.SetValue("Bitte Test ergänzen")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "reject T-1 -- Bitte Test ergänzen")

	// Verwerfen mit Bestätigung
	detailPressRun(t, model, keyRunes("D"))
	model.overlay.input.SetValue("nicht nötig")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.overlay == nil || model.overlay.kind != overlayConfirm {
		t.Fatalf("Verwerfen-Bestätigung = %+v", model.overlay)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "drop T-1 --from mensch -- nicht nötig")

	// Vorschläge bestätigen und verwerfen
	detailPressRun(t, model, keyRunes("V"))
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	detailLastCall(t, executor, "decide confirm T-1 --from mensch -- D1")
	detailPressRun(t, model, keyRunes("V"))
	detailPressRun(t, model, keyRunes("x"))
	detailLastCall(t, executor, "decide reject T-1 --from mensch -- D1")
}

func TestAbnahmeGateUndPRWahl(t *testing.T) {
	model, _, executor := detailModel(t)
	detailPressRun(t, model, keyRunes("A"))
	if model.overlay == nil || model.overlay.kind != overlayAccept {
		t.Fatalf("Abnahme-Overlay = %+v", model.overlay)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.busy != nil {
		t.Fatal("Abnahme trotz ungesehener Änderungen gestartet")
	}
	if model.toast == nil || !model.toast.Err {
		t.Fatalf("Gate-Meldung = %+v", model.toast)
	}

	// Erste Datei ansehen
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("x"))
	if model.overlay == nil || model.overlay.kind != overlayDiffList {
		t.Fatalf("Diff-Liste = %+v", model.overlay)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.overlay == nil || model.overlay.kind != overlayDiffFile {
		t.Fatalf("Diff-Datei = %+v", model.overlay)
	}
	if model.overlay.title != "Änderungen · a.go" {
		t.Fatalf("Diff-Kopf = %q", model.overlay.title)
	}
	if model.overlay.subtitle != "j/k blättert · esc zurück" {
		t.Fatalf("Diff-Hinweis = %q", model.overlay.subtitle)
	}
	// Zweite Datei ansehen
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEscape})
	detailPressRun(t, model, keyRunes("j"))
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	seen, total, open := model.changeGate()
	if !open || seen != 2 || total != 2 {
		t.Fatalf("Gate = %d/%d offen=%v", seen, total, open)
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEscape}, tea.KeyMsg{Type: tea.KeyEscape})

	detailPressRun(t, model, keyRunes("A"))
	detailPressRun(t, model, keyRunes("p"))
	if !model.overlay.prOnly {
		t.Fatal("PR-Wahl nicht gesetzt")
	}
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	last := executor.calls[len(executor.calls)-1]
	if got := strings.Join(last.CommandArgs("mensch"), " "); got != "accept T-1 --pr-only" {
		t.Fatalf("Abnahme = %q", got)
	}
}

func TestDiffBetrachterZeigtHunks(t *testing.T) {
	theme := NewTheme(true)
	model := &Model{theme: theme, width: 80}
	for _, line := range []string{"@@ -1 +1 @@", "+neu", "-alt", "diff --git a/a b/a"} {
		if got := model.diffLine(line); got == "" {
			t.Fatalf("Diff-Zeile leer: %q", line)
		}
	}
}

func TestEreignisseUndKommentareImVerlauf(t *testing.T) {
	model, _, _ := detailModel(t)
	lines := allTicketLines(model)
	commentAt := strings.Index(lines, "ada prüfen")
	eventAt := strings.Index(lines, "gestartet")
	if commentAt < 0 || eventAt < 0 {
		t.Fatalf("Verlauf unvollständig:\n%s", lines)
	}
	if commentAt > eventAt {
		t.Fatalf("Kommentar vor Ereignis erwartet (1500 < 1600)\n%s", lines)
	}
}

func TestVerlaufZeigtKommentarNichtDoppelt(t *testing.T) {
	model, _, _ := detailModel(t)
	model.detail.Extras.Events = append(model.detail.Extras.Events, EventItem{
		At: 1500, Kind: "comment", Actor: "mensch", Text: "Bitte @ada prüfen.",
	})
	lines := allTicketLines(model)
	if strings.Contains(lines, "Kommentar ") {
		t.Fatalf("Kommentar-Ereignis wiederholt den Kommentar:\n%s", lines)
	}
	if got := strings.Count(lines, "Bitte @ada prüfen."); got != 1 {
		t.Fatalf("Kommentar kommt %d-mal vor:\n%s", got, lines)
	}
}

func TestPrüflaufOverlayZeigtAusgabe(t *testing.T) {
	model, _, _ := detailModel(t)
	detailPressRun(t, model, keyRunes("C"))
	if model.overlay == nil || model.overlay.kind != overlayChecks {
		t.Fatalf("Prüflauf-Overlay = %+v", model.overlay)
	}
	if !strings.Contains(model.overlay.text, "go test") ||
		!strings.Contains(model.overlay.text, "ok  heddle") {
		t.Fatalf("Ausgabe fehlt: %q", model.overlay.text)
	}
}

func TestAnhangsOverlayListetPfade(t *testing.T) {
	model, _, _ := detailModel(t)
	detailPressRun(t, model, keyRunes("o"))
	if model.overlay == nil || model.overlay.kind != overlayAttachments {
		t.Fatalf("Anhangs-Overlay = %+v", model.overlay)
	}
	if len(model.overlay.options) != 1 || model.overlay.options[0].value != "/tmp/beleg.png" {
		t.Fatalf("Anhänge = %+v", model.overlay.options)
	}
}

func TestDetailPasstIn80x24MitOverlays(t *testing.T) {
	model, _, _ := detailModel(t)
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	check := func(label string) {
		t.Helper()
		view := model.View()
		if got := detailViewHeight(view); got != 24 {
			t.Fatalf("%s: Höhe %d\n%s", label, got, view)
		}
		for number, line := range strings.Split(view, "\n") {
			if width := textWidth(line); width > 80 {
				t.Fatalf("%s: Zeile %d ist %d breit: %q", label, number+1, width, line)
			}
		}
	}
	check("Detail")
	detailPressRun(t, model, keyRunes("s"))
	check("Status")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("x"))
	check("Diff-Liste")
	detailPressRun(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	check("Diff-Datei")
}

func detailLastCall(t *testing.T, executor *fakeExecutor, want string) {
	t.Helper()
	if len(executor.calls) == 0 {
		t.Fatalf("kein Aufruf, will %q", want)
	}
	last := executor.calls[len(executor.calls)-1]
	if got := strings.Join(last.CommandArgs("mensch"), " "); got != want {
		t.Fatalf("Aufruf = %q, will %q", got, want)
	}
}

func detailViewHeight(view string) int {
	return len(strings.Split(view, "\n"))
}
