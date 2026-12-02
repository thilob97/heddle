// Kommandopalette (`:`): unscharfe Liste aus Ansichten, Aktionen und dem
// vollständigen Befehlskatalog (`heddle commands --json`). Befehle laufen wie
// alle Schreibwege als eigener heddle-Aufruf; ihre Ausgabe erscheint im Pager.
package tui

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/thilob97/heddle/internal/contract"
)

const paletteTimeout = 2 * time.Minute

type paletteEntry struct {
	title   string
	hint    string
	danger  bool
	command []string
	run     func(*Model) tea.Cmd
}

type paletteState struct {
	input   textinput.Model
	all     []paletteEntry
	shown   []paletteEntry
	cursor  int
	argMode bool
	target  paletteEntry
	arg     textinput.Model
	confirm bool
}

// pagerState zeigt die Ausgabe eines Befehls seitenweise.
type pagerState struct {
	Title  string
	Lines  []string
	Scroll int
	Err    bool
}

// catalogEntry ist die für die Palette nötige Form von commands.json.
type catalogEntry struct {
	Path   []string `json:"path"`
	Help   string   `json:"help"`
	Danger bool     `json:"danger"`
}

func (m *Model) openPalette() {
	input := textinput.New()
	input.Prompt = ": "
	input.Placeholder = "Befehl, Ansicht oder Aktion …"
	input.CharLimit = 200
	input.Width = minInt(64, maxInt(20, m.width-12))
	input.Focus()
	palette := &paletteState{input: input, all: m.paletteEntries()}
	m.palette = palette
	m.refreshPalette()
}

func (m *Model) paletteEntries() []paletteEntry {
	entries := []paletteEntry{
		{title: "Status", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			return m.setPanel(panelStatus)
		}},
		{title: "Posteingang", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			return m.setPanel(panelInbox)
		}},
		{title: "Tickets", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			return m.setPanel(panelTickets)
		}},
		{title: "Agenten", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			return m.setPanel(panelAgents)
		}},
		{title: "Board", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			m.boardOpen = true
			return nil
		}},
		{title: "Befehlsprotokoll", hint: "Ansicht", run: func(m *Model) tea.Cmd {
			m.commandLogOpen = !m.commandLogOpen
			return nil
		}},
		{title: "Neues Ticket", hint: "Aktion", run: func(m *Model) tea.Cmd {
			return m.openNewTicket()
		}},
		{title: "Autopilot", hint: "Aktion", run: func(m *Model) tea.Cmd {
			return m.openAutopilot()
		}},
		{title: "Filter", hint: "Aktion", run: func(m *Model) tea.Cmd {
			m.filterOpen = true
			m.filterCursor = 0
			return nil
		}},
		{title: "Suche", hint: "Aktion", run: func(m *Model) tea.Cmd {
			m.openSearch()
			return nil
		}},
		{title: "Neu laden", hint: "Aktion", run: func(m *Model) tea.Cmd {
			return m.loadIndexCmd()
		}},
		{title: "Hilfe", hint: "Aktion", run: func(m *Model) tea.Cmd {
			m.helpOpen = true
			m.helpScroll = 0
			return nil
		}},
		{title: "Beenden", hint: "Aktion", run: func(m *Model) tea.Cmd {
			m.quitting = true
			return tea.Quit
		}},
	}
	var catalog []catalogEntry
	if err := json.Unmarshal(contract.Catalog(), &catalog); err == nil {
		for _, entry := range catalog {
			path := strings.Join(entry.Path, " ")
			if path == "" {
				continue
			}
			entries = append(entries, paletteEntry{
				title:   "heddle " + path,
				hint:    entry.Help,
				danger:  entry.Danger,
				command: append([]string{}, entry.Path...),
			})
		}
	}
	return entries
}

func (m *Model) refreshPalette() {
	if m.palette == nil {
		return
	}
	query := strings.TrimSpace(m.palette.input.Value())
	type scored struct {
		entry paletteEntry
		score int
	}
	matches := make([]scored, 0, len(m.palette.all))
	for _, entry := range m.palette.all {
		score, ok := fuzzyScore(query, entry.title+" "+entry.hint)
		if !ok {
			continue
		}
		matches = append(matches, scored{entry: entry, score: score})
	}
	if query != "" {
		sort.SliceStable(matches, func(left, right int) bool {
			if matches[left].score != matches[right].score {
				return matches[left].score > matches[right].score
			}
			return matches[left].entry.title < matches[right].entry.title
		})
	}
	m.palette.shown = m.palette.shown[:0]
	for _, match := range matches {
		m.palette.shown = append(m.palette.shown, match.entry)
	}
	if m.palette.cursor >= len(m.palette.shown) {
		m.palette.cursor = maxInt(0, len(m.palette.shown)-1)
	}
}

func (m *Model) updatePalette(msg tea.KeyMsg) tea.Cmd {
	palette := m.palette
	if palette == nil {
		return nil
	}
	if palette.confirm {
		switch msg.String() {
		case "esc", "ctrl+c":
			palette.confirm = false
		case "enter":
			target := palette.target
			raw := palette.arg.Value()
			m.palette = nil
			return m.runPaletteCommand(target, raw)
		}
		return nil
	}
	if palette.argMode {
		switch msg.String() {
		case "esc", "ctrl+c":
			palette.argMode = false
			palette.input.Focus()
		case "enter":
			if palette.target.danger {
				palette.confirm = true
				return nil
			}
			target := palette.target
			raw := palette.arg.Value()
			m.palette = nil
			return m.runPaletteCommand(target, raw)
		default:
			var cmd tea.Cmd
			palette.arg, cmd = palette.arg.Update(msg)
			return cmd
		}
		return nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.palette = nil
		return nil
	case "up", "ctrl+p":
		if palette.cursor > 0 {
			palette.cursor--
		}
		return nil
	case "down", "ctrl+n":
		if palette.cursor < len(palette.shown)-1 {
			palette.cursor++
		}
		return nil
	case "enter":
		if len(palette.shown) == 0 {
			return nil
		}
		entry := palette.shown[clampInt(palette.cursor, 0, len(palette.shown)-1)]
		if entry.run != nil {
			m.palette = nil
			return entry.run(m)
		}
		palette.target = entry
		palette.argMode = true
		arg := textinput.New()
		arg.Prompt = "Argumente: "
		arg.Placeholder = "z. B. T-12 --from mensch"
		arg.CharLimit = 2000
		arg.Width = minInt(64, maxInt(20, m.width-14))
		arg.Focus()
		palette.arg = arg
		return nil
	}
	var cmd tea.Cmd
	palette.input, cmd = palette.input.Update(msg)
	palette.cursor = 0
	m.refreshPalette()
	return cmd
}

func (m *Model) runPaletteCommand(entry paletteEntry, raw string) tea.Cmd {
	if m.busy != nil {
		m.setToast("Es läuft noch eine Aktion", true)
		return nil
	}
	if m.executor == nil {
		m.setToast("Keine Aktion verfügbar", true)
		return nil
	}
	args := append([]string{}, entry.command...)
	args = append(args, splitArgs(raw)...)
	label := "heddle " + strings.Join(entry.command, " ")
	m.pagerPending = &pagerState{Title: label + " " + strings.TrimSpace(raw)}
	return m.startAction(Action{Args: args, Label: label, Timeout: paletteTimeout})
}

// palettePopupLines baut den Inhalt der Kommandopalette.
func (m *Model) palettePopupLines(width, height int) []string {
	palette := m.palette
	if palette == nil {
		return nil
	}
	if palette.confirm {
		entry := palette.target
		lines := []string{
			m.theme.Bad().Bold(true).Render("Wirklich ausführen?"),
			"",
			m.theme.Base().Bold(true).Render(truncate("heddle "+
				strings.Join(entry.command, " ")+" "+strings.TrimSpace(palette.arg.Value()),
				maxInt(8, width-2))),
			m.theme.Dim().Render(truncate(entry.hint, maxInt(8, width-2))),
			"",
			m.theme.Warn().Render("Dieser Befehl ist als gefährlich markiert."),
			"",
			m.theme.Dim().Render("enter bestätigt · esc zurück"),
		}
		return lines
	}
	if palette.argMode {
		entry := palette.target
		lines := []string{
			m.theme.Accented().Bold(true).Render(truncate(entry.title, maxInt(8, width-2))),
			m.theme.Dim().Render(truncate(entry.hint, maxInt(8, width-2))),
			"",
			palette.arg.View(),
			"",
			m.theme.Dim().Render("enter ausführen · esc zurück"),
		}
		if len(entry.command) == 0 {
			lines = append(lines, m.theme.Dim().Render("Ansicht ohne Argumente."))
		}
		return lines
	}
	lines := []string{
		m.theme.Dim().Render("enter ausführen · esc schließen"),
		palette.input.View(),
		"",
	}
	available := maxInt(1, height-4)
	top := 0
	if palette.cursor >= available {
		top = palette.cursor - available + 1
	}
	for index := top; index < len(palette.shown) && len(lines) < height; index++ {
		entry := palette.shown[index]
		selected := index == palette.cursor
		marker := "  "
		titleStyle := m.theme.Base()
		if selected {
			marker = "▸ "
			titleStyle = titleStyle.Bold(true)
		}
		danger := "  "
		if entry.danger {
			danger = m.theme.Bad().Render("! ")
		}
		title := truncate(entry.title, maxInt(8, width-6))
		row := marker + danger + titleStyle.Render(title)
		hintWidth := width - lipgloss.Width(row) - 2
		if hintWidth >= 8 {
			row += "  " + m.theme.Dim().Render(padLeft(truncate(entry.hint, hintWidth), hintWidth))
		}
		lines = append(lines, row)
	}
	if len(palette.shown) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Kein Treffer."))
	}
	return lines
}

func (m *Model) updatePager(msg tea.KeyMsg) tea.Cmd {
	pager := m.pager
	if pager == nil {
		return nil
	}
	switch {
	case key.Matches(msg, m.keys.Back):
		m.pager = nil
	case key.Matches(msg, m.keys.Down):
		pager.Scroll++
	case key.Matches(msg, m.keys.Up):
		pager.Scroll--
	case key.Matches(msg, m.keys.PageDown):
		pager.Scroll += maxInt(1, m.bodyHeight()-3)
	case key.Matches(msg, m.keys.PageUp):
		pager.Scroll -= maxInt(1, m.bodyHeight()-3)
	case key.Matches(msg, m.keys.Top):
		pager.Scroll = 0
	case key.Matches(msg, m.keys.Bottom):
		pager.Scroll = len(pager.Lines)
	}
	m.clampPager()
	return nil
}

func (m *Model) clampPager() {
	if m.pager == nil {
		return
	}
	maximum := len(m.pager.Lines) - maxInt(1, m.bodyHeight()-3)
	if maximum < 0 {
		maximum = 0
	}
	m.pager.Scroll = clampInt(m.pager.Scroll, 0, maximum)
}

func (m *Model) pagerView(height int) string {
	pager := m.pager
	if pager == nil {
		return ""
	}
	title := m.theme.Accented().Bold(true).Render("Ausgabe") + "  " +
		m.theme.Dim().Render(truncate(pager.Title, maxInt(10, m.width-24)))
	info := m.theme.Dim().Render("esc schließen · j/k blättern")
	lines := []string{title, info, ""}
	start := clampInt(pager.Scroll, 0, maxInt(0, len(pager.Lines)-1))
	for index := start; index < len(pager.Lines) && len(lines) < height; index++ {
		line := pager.Lines[index]
		if pager.Err {
			line = m.theme.Bad().Render(line)
		}
		lines = append(lines, line)
	}
	if len(pager.Lines) == 0 {
		lines = append(lines, m.theme.Dim().Render("  (keine Ausgabe)"))
	}
	return frame(strings.Join(lines, "\n"), height)
}

// pagerLines zerlegt die Ausgabe eines Aufrufs für den Pager.
func pagerLines(result Result) []string {
	text := strings.TrimRight(result.Stdout, "\n")
	stderr := strings.TrimRight(result.Stderr, "\n")
	if stderr != "" {
		if text != "" {
			text += "\n"
		}
		text += stderr
	}
	if result.Err != nil {
		text += "\nFehler: " + result.Err.Error()
	}
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " \t")
	}
	return lines
}

// fuzzyScore bewertet eine Teilfolgen-Übereinstimmung; kleiner Index und
// benachbarte Treffer zählen mehr.
func fuzzyScore(query, text string) (int, bool) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return 0, true
	}
	haystack := []rune(strings.ToLower(text))
	position := 0
	score := 0
	previous := -2
	for _, want := range query {
		found := -1
		for index := position; index < len(haystack); index++ {
			if haystack[index] == want {
				found = index
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		score += 2
		if found == previous+1 {
			score += 3
		}
		if found == 0 || haystack[found-1] == ' ' {
			score += 2
		}
		previous = found
		position = found + 1
	}
	score -= len(haystack) / 8
	return score, true
}

// splitArgs zerlegt eine Argumentzeile mit einfachen und doppelten
// Anführungszeichen sowie Backslash-Fluchten.
func splitArgs(text string) []string {
	args := make([]string, 0, 4)
	var builder strings.Builder
	quote := rune(0)
	escaped := false
	have := false
	for _, runeValue := range text {
		switch {
		case escaped:
			builder.WriteRune(runeValue)
			escaped = false
			have = true
		case runeValue == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if runeValue == quote {
				quote = 0
			} else {
				builder.WriteRune(runeValue)
			}
		case runeValue == '\'' || runeValue == '"':
			quote = runeValue
			have = true
		case runeValue == ' ' || runeValue == '\t' || runeValue == '\n':
			if have {
				args = append(args, builder.String())
				builder.Reset()
				have = false
			}
		default:
			builder.WriteRune(runeValue)
			have = true
		}
	}
	if escaped {
		builder.WriteRune('\\')
	}
	if have {
		args = append(args, builder.String())
	}
	return args
}
