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
	Focus    [panelCount]key.Binding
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

	MainNext   key.Binding
	MainPrev   key.Binding
	CommandLog key.Binding

	// Palette, neues Ticket und Autopilot wirken außerhalb des Details.
	Palette   key.Binding
	NewTicket key.Binding
	Autopilot key.Binding

	// Autopilot-Seite.
	AutopilotStart  key.Binding
	AutopilotStop   key.Binding
	AutopilotResume key.Binding

	// Ticketdetail (detail_actions.go).
	DetailStatus    key.Binding
	DetailAssign    key.Binding
	DetailVerify    key.Binding
	DetailDispatch  key.Binding
	DetailWake      key.Binding
	DetailAccept    key.Binding
	DetailReject    key.Binding
	DetailDrop      key.Binding
	DetailDiff      key.Binding
	DetailAttach    key.Binding
	DetailProposals key.Binding
	DetailChecks    key.Binding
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
		Focus: [panelCount]key.Binding{
			key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "Status")),
			key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "Posteingang")),
			key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "Tickets")),
			key.NewBinding(key.WithKeys("4"), key.WithHelp("4", "Agenten")),
			key.NewBinding(key.WithKeys("5"), key.WithHelp("5", "Autopilot")),
		},
		Board: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "Board"),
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
		MainNext: key.NewBinding(
			key.WithKeys("]"),
			key.WithHelp("]", "nächster Reiter"),
		),
		MainPrev: key.NewBinding(
			key.WithKeys("["),
			key.WithHelp("[", "voriger Reiter"),
		),
		CommandLog: key.NewBinding(
			key.WithKeys("@"),
			key.WithHelp("@", "Befehlsprotokoll"),
		),
		Palette: key.NewBinding(
			key.WithKeys(":"),
			key.WithHelp(":", "Kommandopalette"),
		),
		NewTicket: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "neues Ticket"),
		),
		Autopilot: key.NewBinding(
			key.WithKeys("ctrl+a"),
			key.WithHelp("ctrl+a", "Autopilot"),
		),
		AutopilotStart: key.NewBinding(
			key.WithKeys("S", "s"),
			key.WithHelp("S", "Autopilot starten"),
		),
		AutopilotStop: key.NewBinding(
			key.WithKeys("E", "e", "x"),
			key.WithHelp("E", "Autopilot stoppen"),
		),
		AutopilotResume: key.NewBinding(
			key.WithKeys("u"),
			key.WithHelp("u", "Autopilot fortsetzen"),
		),
		DetailStatus: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "Status setzen"),
		),
		DetailAssign: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "zuweisen"),
		),
		DetailVerify: key.NewBinding(
			key.WithKeys("v"),
			key.WithHelp("v", "prüfen"),
		),
		DetailDispatch: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "beauftragen"),
		),
		DetailWake: key.NewBinding(
			key.WithKeys("w"),
			key.WithHelp("w", "wecken"),
		),
		DetailAccept: key.NewBinding(
			key.WithKeys("A"),
			key.WithHelp("A", "abnehmen"),
		),
		DetailReject: key.NewBinding(
			key.WithKeys("R"),
			key.WithHelp("R", "zurückweisen"),
		),
		DetailDrop: key.NewBinding(
			key.WithKeys("D"),
			key.WithHelp("D", "verwerfen"),
		),
		DetailDiff: key.NewBinding(
			key.WithKeys("x"),
			key.WithHelp("x", "Diff"),
		),
		DetailAttach: key.NewBinding(
			key.WithKeys("o"),
			key.WithHelp("o", "Anhänge"),
		),
		DetailProposals: key.NewBinding(
			key.WithKeys("V"),
			key.WithHelp("V", "Vorschläge"),
		),
		DetailChecks: key.NewBinding(
			key.WithKeys("C"),
			key.WithHelp("C", "Prüflauf"),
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
		{Title: "Allgemein", Bindings: []key.Binding{k.Help, k.Quit, k.Refresh, k.Palette}},
		{Title: "Ansichten", Bindings: []key.Binding{
			k.Focus[0], k.Focus[1], k.Focus[2], k.Focus[3], k.Focus[4],
			k.NextTab, k.PrevTab, k.Board,
		}},
		{Title: "Bewegen", Bindings: []key.Binding{k.Up, k.Down, k.Left, k.Right, k.Top, k.Bottom}},
		{Title: "Posteingang und Listen", Bindings: []key.Binding{k.Open, k.Filter, k.Search}},
		{Title: "Hauptfenster", Bindings: []key.Binding{k.MainNext, k.MainPrev, k.CommandLog}},
		{Title: "Aktionen", Bindings: []key.Binding{k.NewTicket, k.Autopilot}},
		{Title: "Autopilot", Bindings: []key.Binding{k.AutopilotStart, k.AutopilotStop, k.AutopilotResume}},
		{Title: "Ticket", Bindings: []key.Binding{
			k.Comment, k.PageUp, k.PageDown,
			k.DetailStatus, k.DetailAssign, k.DetailReject,
			k.DetailVerify, k.DetailDispatch, k.DetailWake,
			k.DetailAccept, k.DetailDrop, k.DetailDiff,
			k.DetailAttach, k.DetailProposals, k.DetailChecks,
			k.Back,
		}},
	}
}
