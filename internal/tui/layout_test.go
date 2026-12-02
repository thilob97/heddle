package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// checkLayout prüft Höhe und Breite eines Bildschirms.
func checkLayout(t *testing.T, model *Model, width, height int, label string) string {
	t.Helper()
	view := model.View()
	if got := lipgloss.Height(view); got != height {
		t.Fatalf("%s: Höhe %d, will %d\n%s", label, got, height, view)
	}
	for number, line := range strings.Split(view, "\n") {
		if got := lipgloss.Width(line); got > width {
			t.Fatalf("%s: Zeile %d ist %d breit: %q", label, number+1, got, line)
		}
	}
	return view
}

func TestLazyLayoutGroessen(t *testing.T) {
	for _, size := range []struct {
		width, height int
	}{
		{80, 24},
		{120, 40},
		{200, 50},
	} {
		model, _, _, _ := newTestModel(t)
		model.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		loadIndex(t, model)
		label := strings.Join([]string{"Layout", itoa(size.width), itoa(size.height)}, "×")
		view := checkLayout(t, model, size.width, size.height, label)
		for index, panel := range []string{"Status", "Posteingang", "Tickets", "Agenten", "Autopilot"} {
			title := "[" + itoa(index+1) + "] " + panel
			if !strings.Contains(view, title) {
				t.Fatalf("%s: Leiste %q fehlt:\n%s", label, title, view)
			}
		}
		for _, tab := range []string{"Ticket", "Verlauf", "Änderungen", "Diff"} {
			if !strings.Contains(view, tab) {
				t.Fatalf("%s: Reiter %q fehlt:\n%s", label, tab, view)
			}
		}

		press(model, keyRunes("3"))
		runCommand(t, model, model.syncMain())
		checkLayout(t, model, size.width, size.height, label+" Tickets")

		press(model, keyRunes("1"))
		checkLayout(t, model, size.width, size.height, label+" Status")
		press(model, keyRunes("4"))
		checkLayout(t, model, size.width, size.height, label+" Agenten")
		press(model, keyRunes("5"))
		checkLayout(t, model, size.width, size.height, label+" Autopilot")
	}
}

func TestHauptReiterUndBefehlsprotokoll(t *testing.T) {
	model, _, _ := detailModel(t)
	model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	checkLayout(t, model, 120, 40, "Detail")

	press(model, keyRunes("]"))
	if model.mainTab != tabHistory {
		t.Fatalf("Reiter = %v", model.mainTab)
	}
	view := checkLayout(t, model, 120, 40, "Verlauf")
	if !strings.Contains(view, "Bitte") {
		t.Fatalf("Verlauf ohne Kommentar:\n%s", view)
	}
	press(model, keyRunes("]"))
	if model.mainTab != tabChanges {
		t.Fatalf("Reiter = %v", model.mainTab)
	}
	checkLayout(t, model, 120, 40, "Änderungen")
	press(model, keyRunes("]"))
	if model.mainTab != tabDiff {
		t.Fatalf("Reiter = %v", model.mainTab)
	}
	runCommand(t, model, model.selectDiffFile())
	view = checkLayout(t, model, 120, 40, "Diff")
	for _, want := range []string{"a.go", "+neu"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Diff-Reiter ohne %q:\n%s", want, view)
		}
	}
	press(model, keyRunes("["))
	if model.mainTab != tabChanges {
		t.Fatalf("Reiter zurück = %v", model.mainTab)
	}

	model.logCommand(Action{Args: []string{"verify", "T-1"}}, Result{Stdout: "ok\n"})
	press(model, keyRunes("@"))
	view = checkLayout(t, model, 120, 40, "Befehlsprotokoll")
	for _, want := range []string{"Befehlsprotokoll", "heddle verify T-1", "ok"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Befehlsprotokoll ohne %q:\n%s", want, view)
		}
	}
	press(model, keyRunes("@"))
	checkLayout(t, model, 120, 40, "Log zu")
}

func TestPortraitStapeltUndBleibtSchmal(t *testing.T) {
	model, _, _, _ := newTestModel(t)
	model.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	loadIndex(t, model)
	view := checkLayout(t, model, 60, 24, "Porträt")
	for _, want := range []string{"1 Status", "3 Tickets", "5 Autopilot"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Porträt ohne %q:\n%s", want, view)
		}
	}
}

func TestOhneFarbenKeineSteuerzeichen(t *testing.T) {
	model, _, _ := detailModel(t)
	model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	view := model.View()
	if strings.Contains(view, "\x1b[") {
		t.Fatalf("NO_COLOR-Ansicht enthält Steuerzeichen:\n%q", view)
	}
}
