package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type fakeSource struct {
	snapshot Snapshot
	tickets  map[string]*TicketDetail
	loadErr  error
	closed   int
}

func (s *fakeSource) Load(context.Context) (Snapshot, error) {
	return s.snapshot, s.loadErr
}

func (s *fakeSource) Rev(context.Context) (int64, error) {
	return s.snapshot.Rev, s.loadErr
}

func (s *fakeSource) LoadTicket(_ context.Context, id string) (*TicketDetail, error) {
	if ticket, ok := s.tickets[id]; ok {
		return ticket, nil
	}
	return nil, ErrTicketNotFound
}

func (s *fakeSource) Close() error {
	s.closed++
	return nil
}

type fakeExecutor struct {
	calls  []Action
	result func(Action) Result
}

func (e *fakeExecutor) Run(_ context.Context, action Action) Result {
	e.calls = append(e.calls, action)
	if e.result != nil {
		return e.result(action)
	}
	return Result{Stdout: "ok\n"}
}

func windowTicket(id, title, status, assignee, team, repo string) TicketEntry {
	return TicketEntry{
		ID: id, Title: title, Status: status, Assignee: assignee,
		Team: team, Fabric: "standard", Repo: repo, UpdatedAt: 1000,
	}
}

func testSource() *fakeSource {
	index := Index{
		Tickets: []TicketEntry{
			windowTicket("T-1", "Kassenzettel als PDF", "todo", "zap", "kasse", "/tmp/kasse"),
			windowTicket("T-2", "Summen runden", "doing", "zap", "laden", "/tmp/laden"),
			windowTicket("T-3", "Tausenderpunkt", "review", "ada", "kasse", "/tmp/kasse"),
		},
		Inbox: []InboxEntry{
			{ID: "review:T-3:3", Kind: "review", Ticket: "T-3", At: 3000, From: "ada", Text: "Bitte prüfen"},
			{ID: "question:T-2:2", Kind: "question", Ticket: "T-2", At: 2000, From: "zap", Text: "Frage?"},
			{ID: "approval:1", Kind: "approval", Ticket: "", At: 1000, From: "flow", Text: "Freigabe offen"},
		},
		Roster:  []RosterAgent{{Name: "zap", Color: "c1"}, {Name: "ada", Color: "c2"}},
		Fabrics: []string{"standard"},
	}
	return &fakeSource{
		snapshot: Snapshot{Index: index, Rev: 7},
		tickets: map[string]*TicketDetail{
			"T-1": {
				ID: "T-1", Title: "Kassenzettel als PDF", Status: "todo",
				Body: "## Auftrag\n\nBitte A5.", Assignee: "zap", UpdatedAt: 1000,
				Comments: []Comment{{N: 1, At: 900, Author: "mensch", Text: "Bitte A5."}},
			},
		},
	}
}

type testModel struct {
	model *Model
	now   time.Time
}

func newTestModel(t *testing.T) (*Model, *fakeSource, *fakeExecutor, *testModel) {
	t.Helper()
	source := testSource()
	executor := &fakeExecutor{}
	state := &testModel{now: time.UnixMilli(10_000)}
	theme := NewTheme(false)
	model := NewModel(Options{
		Source:       source,
		Executor:     executor,
		Theme:        &theme,
		Now:          func() time.Time { return state.now },
		PollInterval: time.Hour,
	})
	model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	state.model = model
	return model, source, executor, state
}

func loadIndex(t *testing.T, model *Model) {
	t.Helper()
	msg := model.loadIndexCmd()()
	model.Update(msg)
}

func runCommand(t *testing.T, model *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	switch typed := msg.(type) {
	case tea.BatchMsg:
		for _, child := range typed {
			runCommand(t, model, child)
		}
	case pollTickMsg:
		return
	case nil:
		return
	default:
		_, next := model.Update(msg)
		runCommand(t, model, next)
	}
}

func keyRunes(text string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}
}

func press(model *Model, messages ...tea.Msg) {
	for _, msg := range messages {
		model.Update(msg)
	}
}

func TestNavigationUndAnsichten(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	loadIndex(t, model)
	if model.panel != panelInbox {
		t.Fatalf("Startpanel = %v", model.panel)
	}
	if len(model.snapshot.Index.Tickets) != 3 {
		t.Fatalf("Tickets = %d", len(model.snapshot.Index.Tickets))
	}

	press(model, keyRunes("j"))
	if model.inboxCursor != 1 {
		t.Fatalf("Inbox-Cursor = %d", model.inboxCursor)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, model.loadTicketCmd("T-2"))
	if !model.mainFocused || model.detail == nil || model.detail.ID != "T-2" {
		t.Fatalf("Detail = %+v, fokussiert = %v", model.detail, model.mainFocused)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEscape})
	if model.mainFocused {
		t.Fatal("Hauptfenster blieb fokussiert")
	}

	press(model, keyRunes("3"))
	if model.panel != panelTickets {
		t.Fatalf("Tickets-Panel = %v", model.panel)
	}
	press(model, keyRunes("j"))
	if model.ticketCursor != 1 {
		t.Fatalf("Ticket-Cursor = %d", model.ticketCursor)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if !model.mainFocused || model.detail == nil || model.detail.ID != "T-2" {
		t.Fatalf("Ticket öffnen = %+v", model.detail)
	}

	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("b"))
	if !model.boardOpen {
		t.Fatal("Board nicht offen")
	}
	press(model, keyRunes("l"))
	if model.boardColumn != 1 {
		t.Fatalf("Board-Spalte = %d", model.boardColumn)
	}
	press(model, keyRunes("h"))
	if model.boardColumn != 0 {
		t.Fatalf("Board zurück = %d", model.boardColumn)
	}
	press(model, keyRunes("b"))
	if model.boardOpen {
		t.Fatal("Board blieb offen")
	}

	press(model, keyRunes("?"))
	if !model.helpOpen {
		t.Fatal("Hilfe nicht offen")
	}
	press(model, tea.KeyMsg{Type: tea.KeyEscape})
	if model.helpOpen {
		t.Fatal("Hilfe blieb offen")
	}
}

func TestFilterUndSuche(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	loadIndex(t, model)
	press(model, keyRunes("3"), keyRunes("f"))
	if !model.filterOpen {
		t.Fatal("Filter nicht offen")
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.filter.Fabric != "standard" {
		t.Fatalf("Fabric = %q", model.filter.Fabric)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEscape})
	if model.filterOpen {
		t.Fatal("Filter blieb offen")
	}
	if !model.filter.Active() {
		t.Fatal("Filter sollte aktiv sein")
	}

	press(model, keyRunes("/"))
	if !model.searchOpen {
		t.Fatal("Suche nicht offen")
	}
	for _, runeValue := range "pdf" {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{runeValue}})
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.filter.Search != "pdf" {
		t.Fatalf("Suche = %q", model.filter.Search)
	}
	tickets := model.filteredTickets()
	if len(tickets) != 1 || tickets[0].ID != "T-1" {
		t.Fatalf("gefiltert = %+v", tickets)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEscape})
	if model.filter.Active() {
		t.Fatalf("Filter nicht zurückgesetzt: %+v", model.filter)
	}
}

func TestKommentarAktionAusDemDetail(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	press(model, keyRunes("3"), tea.KeyMsg{Type: tea.KeyEnter})
	if model.detail == nil || model.detail.ID != "T-1" {
		t.Fatalf("Detail = %+v", model.detail)
	}
	runCommand(t, model, model.loadTicketCmd("T-1"))
	press(model, keyRunes("c"))
	if model.composer == nil {
		t.Fatal("Kommentarfeld fehlt")
	}
	for _, runeValue := range "Hallo Welt" {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{runeValue}})
	}
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if model.busy == nil {
		t.Fatal("Aktion sollte laufen")
	}
	runCommand(t, model, cmd)
	if len(executor.calls) != 1 {
		t.Fatalf("Aufrufe = %d", len(executor.calls))
	}
	call := executor.calls[0]
	if got := strings.Join(call.CommandArgs("mensch"), " "); got != "comment T-1 --from mensch -- Hallo Welt" {
		t.Fatalf("Aktion = %q", got)
	}
	if model.busy != nil {
		t.Fatal("Aktion sollte beendet sein")
	}
	if model.toast == nil || model.toast.Err {
		t.Fatalf("Toast = %+v", model.toast)
	}
}

func TestToastLäuftAb(t *testing.T) {
	model, _, _, state := newTestModel(t)
	model.setToast("Kurz", false)
	if model.toast == nil {
		t.Fatal("Toast fehlt")
	}
	state.now = state.now.Add(6 * time.Second)
	model.Update(pollTickMsg{})
	if model.toast != nil {
		t.Fatal("Toast blieb stehen")
	}
}

func TestBeendenSetztQuit(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	_, cmd := model.Update(keyRunes("q"))
	if !model.quitting {
		t.Fatal("quitting fehlt")
	}
	if cmd == nil {
		t.Fatal("Quit-Befehl fehlt")
	}
}

func TestAnsichtenPassenIn80x24(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	loadIndex(t, model)
	check := func(label string) {
		t.Helper()
		view := model.View()
		if got := lipgloss.Height(view); got != 24 {
			t.Fatalf("%s: Höhe %d, will 24\n%s", label, got, view)
		}
		for number, line := range strings.Split(view, "\n") {
			if width := lipgloss.Width(line); width > 80 {
				t.Fatalf("%s: Zeile %d ist %d breit: %q", label, number+1, width, line)
			}
		}
	}
	check("Posteingang")
	press(model, keyRunes("1"))
	check("Status")
	press(model, keyRunes("3"))
	check("Tickets")
	press(model, keyRunes("4"))
	check("Agenten")
	press(model, keyRunes("b"))
	check("Board")
	press(model, keyRunes("b"), keyRunes("3"), tea.KeyMsg{Type: tea.KeyEnter})
	check("Detail")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("f"))
	check("Filter")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("/"))
	check("Suche")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("3"), tea.KeyMsg{Type: tea.KeyEnter}, keyRunes("c"))
	check("Kommentar")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes(":"))
	check("Palette")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("n"))
	check("Neues Ticket")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, tea.KeyMsg{Type: tea.KeyCtrlA})
	check("Autopilot")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("?"))
	check("Hilfe")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("@"))
	check("Befehlsprotokoll")
}

func TestLadefehlerBleibtSichtbar(t *testing.T) {
	model, source, _, _ := newTestModel(t)
	source.loadErr = context.DeadlineExceeded
	loadIndex(t, model)
	if model.loadErr == nil {
		t.Fatal("Ladefehler fehlt")
	}
	if !strings.Contains(model.View(), "Laden fehlgeschlagen") {
		t.Fatalf("Fehler nicht in der Ansicht:\n%s", model.View())
	}
}
