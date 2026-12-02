package tui

import (
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

func TestKeyMapTreffer(t *testing.T) {
	keys := DefaultKeyMap()
	cases := []struct {
		name    string
		binding key.Binding
		msg     tea.KeyMsg
	}{
		{"quit q", keys.Quit, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}},
		{"quit ctrl+c", keys.Quit, tea.KeyMsg{Type: tea.KeyCtrlC}},
		{"help", keys.Help, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}},
		{"next tab", keys.NextTab, tea.KeyMsg{Type: tea.KeyTab}},
		{"prev tab", keys.PrevTab, tea.KeyMsg{Type: tea.KeyShiftTab}},
		{"down", keys.Down, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")}},
		{"up arrow", keys.Up, tea.KeyMsg{Type: tea.KeyUp}},
		{"open", keys.Open, tea.KeyMsg{Type: tea.KeyEnter}},
		{"filter", keys.Filter, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")}},
		{"search", keys.Search, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")}},
		{"bottom", keys.Bottom, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !key.Matches(tc.msg, tc.binding) {
				t.Fatalf("%q trifft %v nicht", tc.msg.String(), tc.binding.Keys())
			}
		})
	}
	if key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}, keys.Quit) {
		t.Fatal("x sollte nicht beenden")
	}
}

func TestHelpSectionsVollständig(t *testing.T) {
	sections := DefaultKeyMap().HelpSections()
	if len(sections) < 4 {
		t.Fatalf("Hilfe hat %d Abschnitte", len(sections))
	}
	seen := map[string]bool{}
	for _, section := range sections {
		if section.Title == "" {
			t.Fatal("Abschnitt ohne Titel")
		}
		for _, binding := range section.Bindings {
			help := binding.Help()
			if help.Key == "" || help.Desc == "" {
				t.Fatalf("Binding ohne Hilfe in %s: %+v", section.Title, help)
			}
			if seen[help.Key] {
				t.Fatalf("Taste %q doppelt in der Hilfe", help.Key)
			}
			seen[help.Key] = true
		}
	}
	for _, want := range []string{"q", "?", "tab", "enter", "f", "/", "c"} {
		if !seen[want] {
			t.Fatalf("Hilfe nennt %q nicht", want)
		}
	}
}
