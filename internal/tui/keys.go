// Tastaturbelegung der Oberfläche. Bubble Tea liefert Tasten als
// `tea.KeyMsg`; die Bindings bestimmen sowohl Verhalten als auch Hilfe.
package tui

import "github.com/charmbracelet/bubbles/key"

// KeyMap ist die vollständige Tastaturbelegung.
type KeyMap struct {
	Quit key.Binding

	Help     key.Binding
	NextTab  key.Binding
	PrevTab  key.Binding
	Inbox    key.Binding
	Tickets  key.Binding
	Board    key.Binding
	Up       key.Binding
	Down     key.Binding
	Left     key.Binding
	Right    key.Binding
	Top      key.Binding
	Bottom   key.Binding
	Open     key.Binding
	Back     key.Binding
	Filter   key.Binding
	Search   key.Binding
	Refresh  key.Binding
	Comment  key.Binding
	PageUp   key.Binding
	PageDown key.Binding
}

// DefaultKeyMap liefert die Belegung.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "beenden"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "Hilfe"),
		),
		NextTab: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "nächste Ansicht"),
		),
		PrevTab: key.NewBinding(
			key.WithKeys("shift+tab"),
			key.WithHelp("shift+tab", "vorige Ansicht"),
		),
		Inbox: key.NewBinding(
			key.WithKeys("1"),
			key.WithHelp("1", "Posteingang"),
		),
		Tickets: key.NewBinding(
			key.WithKeys("2"),
			key.WithHelp("2", "Tickets"),
		),
		Board: key.NewBinding(
			key.WithKeys("3"),
			key.WithHelp("3", "Board"),
		),
		Up: key.NewBinding(
			key.WithKeys("k", "up"),
			key.WithHelp("k/↑", "hoch"),
		),
		Down: key.NewBinding(
			key.WithKeys("j", "down"),
			key.WithHelp("j/↓", "runter"),
		),
		Left: key.NewBinding(
			key.WithKeys("h", "left"),
			key.WithHelp("h/←", "Spalte links"),
		),
		Right: key.NewBinding(
			key.WithKeys("l", "right"),
			key.WithHelp("l/→", "Spalte rechts"),
		),
		Top: key.NewBinding(
			key.WithKeys("g", "home"),
			key.WithHelp("g", "Anfang"),
		),
		Bottom: key.NewBinding(
			key.WithKeys("G", "end"),
			key.WithHelp("G", "Ende"),
		),
		Open: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "öffnen"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "zurück"),
		),
		Filter: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "Filter"),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "Suche"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "neu laden"),
		),
		Comment: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "kommentieren"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup", "ctrl+u"),
			key.WithHelp("PgUp", "seitenweise hoch"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown", "ctrl+d"),
			key.WithHelp("PgDn", "seitenweise runter"),
		),
	}
}

// HelpSection fasst Bindings für die Hilfe zusammen.
type HelpSection struct {
	Title    string
	Bindings []key.Binding
}

// HelpSections liefert die Hilfe in fester Reihenfolge.
func (k KeyMap) HelpSections() []HelpSection {
	return []HelpSection{
		{Title: "Allgemein", Bindings: []key.Binding{k.Help, k.Quit, k.Refresh}},
		{Title: "Ansichten", Bindings: []key.Binding{k.NextTab, k.PrevTab, k.Inbox, k.Tickets, k.Board}},
		{Title: "Bewegen", Bindings: []key.Binding{k.Up, k.Down, k.Left, k.Right, k.Top, k.Bottom}},
		{Title: "Posteingang und Listen", Bindings: []key.Binding{k.Open, k.Filter, k.Search}},
		{Title: "Ticket", Bindings: []key.Binding{k.Comment, k.PageUp, k.PageDown, k.Back}},
	}
}
