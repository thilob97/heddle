package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func typeText(model *Model, text string) {
	for _, runeValue := range text {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{runeValue}})
	}
}

func TestMarkdownGoldmarkFormen(t *testing.T) {
	body := "## Titel\n\nAbsatz mit **fett**, *kursiv* und `code`.\n\n" +
		"- [x] fertig\n- [ ] offen\n\n" +
		"> Zitat im Block\n\n" +
		"```go\nfmt.Println(\"hi\")\n```\n\n" +
		"| Name | Wert |\n| --- | --- |\n| A | 1 |\n\n" +
		"[Link](https://example.test)\n"
	out := renderMarkdown(body, 40, false)
	for _, want := range []string{
		"Titel", "fett", "kursiv", "code", "[x] fertig", "[ ] offen",
		"│ Zitat im Block", "fmt.Println", "Name", "Wert", "A", "1",
		"(https://example.test)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("Markdown ohne %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("Farbe trotz NO_COLOR:\n%q", out)
	}
	for number, line := range strings.Split(out, "\n") {
		if width := textWidth(line); width > 40 {
			t.Fatalf("Zeile %d ist %d breit: %q", number+1, width, line)
		}
	}
}

func TestMarkdownKodeOhneHervorhebung(t *testing.T) {
	out := renderMarkdown("```go\nfunc main() {}\n```\n", 30, true)
	if !strings.Contains(out, "func main() {}") {
		t.Fatalf("Code fehlt:\n%s", out)
	}
	if strings.Count(out, "\x1b[") > 2 {
		t.Fatalf("Codeblock scheint hervorgehoben:\n%q", out)
	}
}

func TestBoardZeigtAlleSpalten(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	loadIndex(t, model)
	view := model.boardView(24)
	for _, status := range StatusOrder {
		if !strings.Contains(view, StatusLabel(status)) {
			t.Fatalf("Spalte %q fehlt in 80 Spalten:\n%s", StatusLabel(status), view)
		}
	}
	if got := strings.Count(view, "▌"); got != 1 {
		t.Fatalf("aktive Spalten = %d", got)
	}
}

func TestBoardKarteZeigtPruefungenWartenUndAlter(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	loadIndex(t, model)
	model.snapshot.Index.Tickets = append(model.snapshot.Index.Tickets, TicketEntry{
		ID: "T-9", Title: "Karte mit Punkten", Status: "todo", Assignee: "zap",
		UpdatedAt: 1000, Checks: "pass", Verdict: "fail", Waiting: []string{"ada"},
	})
	view := model.boardView(30)
	for _, want := range []string{"T-9", "●", "◆", "⏳1", "zap"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Karte ohne %q:\n%s", want, view)
		}
	}
}

func TestNeuesTicketSatzUndWecken(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	model.snapshot.Index.Teams = []Team{{Name: "kasse", Repos: []string{"/tmp/kasse"}}}
	press(model, keyRunes("2"), keyRunes("n"))
	if model.newTicket == nil {
		t.Fatal("Formular fehlt")
	}
	typeText(model, "Ein Satz")
	_, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call := executor.calls[len(executor.calls)-1]
	want := "new --repo /tmp/kasse --from mensch -- Ein Satz"
	if got := strings.Join(call.CommandArgs("mensch"), " "); got != want {
		t.Fatalf("Aufruf = %q, will %q", got, want)
	}

	// Ohne Wecken: tab bis zur Weckwahl, Leertaste, dann anlegen.
	press(model, keyRunes("2"), keyRunes("n"))
	typeText(model, "Zweiter Satz")
	press(model, tea.KeyMsg{Type: tea.KeyTab}, tea.KeyMsg{Type: tea.KeyTab}, keyRunes(" "))
	if model.newTicket == nil || model.newTicket.wake {
		t.Fatal("Weckwahl sollte aus sein")
	}
	_, submit = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call = executor.calls[len(executor.calls)-1]
	want = "new --repo /tmp/kasse --no-wake --from mensch -- Zweiter Satz"
	if got := strings.Join(call.CommandArgs("mensch"), " "); got != want {
		t.Fatalf("Aufruf ohne Wecken = %q, will %q", got, want)
	}
}

func TestNeuesTicketVorlageUndIssue(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	model.snapshot.Index.Teams = []Team{{Name: "kasse", Repos: []string{"/tmp/kasse"}}}

	press(model, keyRunes("2"), keyRunes("n"))
	typeText(model, "Vorlagenfall")
	press(model, tea.KeyMsg{Type: tea.KeyCtrlT}, tea.KeyMsg{Type: tea.KeyTab})
	typeText(model, "bug")
	_, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call := executor.calls[len(executor.calls)-1]
	want := "new --template bug --repo /tmp/kasse --from mensch -- Vorlagenfall"
	if got := strings.Join(call.CommandArgs("mensch"), " "); got != want {
		t.Fatalf("Vorlage = %q, will %q", got, want)
	}

	press(model, keyRunes("2"), keyRunes("n"))
	press(model, tea.KeyMsg{Type: tea.KeyCtrlT}, tea.KeyMsg{Type: tea.KeyCtrlT})
	typeText(model, "7")
	_, submit = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call = executor.calls[len(executor.calls)-1]
	want = "new --issue 7 --repo /tmp/kasse --from mensch"
	if got := strings.Join(call.CommandArgs("mensch"), " "); got != want {
		t.Fatalf("Issue = %q, will %q", got, want)
	}
}

func TestNeuesTicketLehntLeerenSatzAb(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	press(model, keyRunes("2"), keyRunes("n"))
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.newTicket == nil {
		t.Fatal("Formular sollte offen bleiben")
	}
	if model.toast == nil || !model.toast.Err {
		t.Fatal("Fehlermeldung fehlt")
	}
	if len(executor.calls) != 0 {
		t.Fatal("leerer Satz wurde ausgeführt")
	}
}

func TestPaletteSuchtUndFuehrtBefehlAus(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	press(model, keyRunes(":"))
	if model.palette == nil {
		t.Fatal("Palette fehlt")
	}
	typeText(model, "board")
	if len(model.palette.shown) == 0 || model.palette.shown[0].title != "Board" {
		t.Fatalf("Treffer = %+v", model.palette.shown)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.page != pageBoard {
		t.Fatalf("Seite = %v", model.page)
	}

	press(model, keyRunes(":"))
	typeText(model, "autopilot status")
	if len(model.palette.shown) == 0 || strings.Join(model.palette.shown[0].command, " ") != "autopilot status" {
		t.Fatalf("Befehlstreffer = %+v", model.palette.shown)
	}
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if !model.palette.argMode {
		t.Fatal("Argumenteingabe fehlt")
	}
	typeText(model, "--json")
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, cmd)
	call := executor.calls[len(executor.calls)-1]
	if got := strings.Join(call.Args, " "); got != "autopilot status --json" {
		t.Fatalf("Palettenaufruf = %q", got)
	}
	if model.pager == nil {
		t.Fatal("Pager fehlt")
	}
	if len(model.pager.Lines) == 0 {
		t.Fatal("Pager ohne Ausgabe")
	}
}

func TestPaletteGefahrBestaetigt(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	loadIndex(t, model)
	press(model, keyRunes(":"))
	typeText(model, "accept")
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if !model.palette.argMode {
		t.Fatal("Argumenteingabe fehlt")
	}
	typeText(model, "T-1")
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	if !model.palette.confirm {
		t.Fatal("Bestätigung fehlt")
	}
	_, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call := executor.calls[len(executor.calls)-1]
	if got := strings.Join(call.Args, " "); got != "accept T-1" {
		t.Fatalf("Aufruf = %q", got)
	}
}

func TestAutopilotPanelStatusLogUndAktionen(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	executor.result = func(action Action) Result {
		joined := strings.Join(action.Args, " ")
		switch {
		case joined == "autopilot status --json":
			return Result{Stdout: `{"state":"running","end":"done","repo":"/tmp/kasse","last_action":"prüft T-1"}`}
		case strings.HasPrefix(joined, "autopilot log"):
			return Result{Stdout: `[{"at":1000,"line":"Zeile A"},{"at":2000,"line":"Zeile B"}]`}
		}
		return Result{Stdout: "ok\n"}
	}
	loadIndex(t, model)
	model.snapshot.Index.Teams = []Team{{Name: "kasse", Repos: []string{"/tmp/kasse"}}}
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	runCommand(t, model, cmd)
	if model.page != pageAutopilot || model.autopilot == nil {
		t.Fatalf("Autopilot-Seite = %v", model.page)
	}
	view := model.View()
	for _, want := range []string{"running", "Zeile A", "Zeile B", "Ende", "Repo"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Panel ohne %q:\n%s", want, view)
		}
	}

	press(model, keyRunes("S"))
	if model.autopilot.start == nil {
		t.Fatal("Startformular fehlt")
	}
	_, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, submit)
	call := callStartingWith(t, executor.calls, "autopilot start")
	if got := strings.Join(call.Args, " "); got != "autopilot start --repo /tmp/kasse" {
		t.Fatalf("Start = %q", got)
	}

	press(model, keyRunes("E"))
	_, stop := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCommand(t, model, stop)
	call = callStartingWith(t, executor.calls, "autopilot stop")
	if got := strings.Join(call.Args, " "); got != "autopilot stop" {
		t.Fatalf("Stopp = %q", got)
	}
}

func TestHelpListetNeueTasten(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	help := strings.Join(model.helpLines(), "\n")
	for _, want := range []string{
		"Kommandopalette", "neues Ticket", "Autopilot starten",
		"Status setzen", "abnehmen", "zurückweisen", "Diff", "Prüflauf",
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("Hilfe ohne %q:\n%s", want, help)
		}
	}
}

func TestFlowAnsichtenPassenIn80x24(t *testing.T) {
	model, _, executor, _ := newTestModel(t)
	executor.result = func(action Action) Result {
		joined := strings.Join(action.Args, " ")
		if joined == "autopilot status --json" {
			return Result{Stdout: `{"state":"paused","reason":"Pause","repo":"/tmp/kasse"}`}
		}
		if strings.HasPrefix(joined, "autopilot log") {
			return Result{Stdout: `[{"at":1000,"line":"Zeile"}]`}
		}
		return Result{Stdout: "ok\n"}
	}
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	loadIndex(t, model)
	model.snapshot.Index.Teams = []Team{{Name: "kasse", Repos: []string{"/tmp/kasse"}}}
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
	press(model, keyRunes(":"))
	check("Palette")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("n"))
	check("Neues Ticket")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, tea.KeyMsg{Type: tea.KeyCtrlA})
	check("Autopilot")
	press(model, tea.KeyMsg{Type: tea.KeyEscape}, keyRunes("?"))
	check("Hilfe")
	press(model, tea.KeyMsg{Type: tea.KeyEscape})
}

func TestFuzzyUndArgumente(t *testing.T) {
	if _, ok := fuzzyScore("brd", "Board öffnen"); !ok {
		t.Fatal("Teilfolge sollte treffen")
	}
	if _, ok := fuzzyScore("xyz", "Board öffnen"); ok {
		t.Fatal("unpassende Teilfolge traf")
	}
	if score, _ := fuzzyScore("board", "Board"); score <= 0 {
		t.Fatalf("Score = %d", score)
	}
	args := splitArgs(`verify T-1 --from "mensch zwei" --note 'a b'`)
	want := []string{"verify", "T-1", "--from", "mensch zwei", "--note", "a b"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("Argumente = %v", args)
	}
}

// callStartingWith findet den letzten Aufruf, der mit dem Präfix beginnt.
func callStartingWith(t *testing.T, calls []Action, prefix string) Action {
	t.Helper()
	for index := len(calls) - 1; index >= 0; index-- {
		if strings.HasPrefix(strings.Join(calls[index].Args, " "), prefix) {
			return calls[index]
		}
	}
	t.Fatalf("kein Aufruf mit %q in %+v", prefix, calls)
	return Action{}
}

func TestBoardSchmalScrolltUndKompakteDetails(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	model.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	loadIndex(t, model)
	press(model, keyRunes("3"))
	model.snapshot.Index.Tickets = append(model.snapshot.Index.Tickets, TicketEntry{
		ID: "T-9", Title: "Kompakt", Status: "todo", Assignee: "zap",
		UpdatedAt: 1000, Checks: "pass", Verdict: "fail", Waiting: []string{"ada"},
	})
	view := model.boardView(24)
	if strings.Contains(view, StatusLabel("Verworfen")) {
		t.Fatal("bei 60 Spalten sollte Verworfen außerhalb des Fensters liegen")
	}
	for range len(StatusOrder) {
		press(model, keyRunes("l"))
	}
	if !strings.Contains(model.boardView(24), StatusLabel("Verworfen")) {
		t.Fatalf("Schiebefenster erreicht Verworfen nicht:\n%s", model.boardView(24))
	}

	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	view = model.boardView(24)
	for _, status := range StatusOrder {
		if !strings.Contains(view, StatusLabel(status)) {
			t.Fatalf("bei 80 Spalten fehlt %q", StatusLabel(status))
		}
	}
	for _, want := range []string{"●", "◆", "⏳1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("kompakte Karte ohne %q:\n%s", want, view)
		}
	}
}
