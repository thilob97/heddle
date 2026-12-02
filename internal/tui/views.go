// Bildschirmaufbau: Kopfzeile, aktive Ansicht, Statuszeile. Jede Ansicht
// rendert genau die Höhe, die ihr zur Verfügung steht.
package tui

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// View zeichnet den Bildschirm.
func (m *Model) View() string {
	if !m.ready {
		return m.theme.Dim().Render("heddle wird geladen …")
	}
	if m.quitting {
		return ""
	}
	header := m.headerView()
	bodyHeight := m.bodyHeight()
	body := m.pageView(bodyHeight)
	switch {
	case m.pager != nil:
		body = m.pagerView(bodyHeight)
	case m.palette != nil:
		body = m.paletteView(bodyHeight)
	case m.newTicket != nil:
		body = m.newTicketView(bodyHeight)
	case m.helpOpen:
		body = m.helpView(bodyHeight)
	case m.filterOpen:
		body = m.filterView(bodyHeight)
	}
	modal := m.pager != nil || m.palette != nil || m.newTicket != nil
	parts := []string{header}
	if m.filter.Active() && !m.filterOpen {
		parts = append(parts, m.filterBar())
	}
	parts = append(parts, frame(body, bodyHeight))
	if m.composer != nil && !m.helpOpen && !modal {
		parts = append(parts, m.composerView())
	}
	if m.searchOpen && !m.helpOpen && !modal {
		parts = append(parts, m.searchView())
	}
	parts = append(parts, m.footerView())
	out := strings.Join(parts, "\n")
	return out
}

func (m *Model) pageView(height int) string {
	switch m.page {
	case pageTickets:
		return m.ticketsView(height)
	case pageBoard:
		return m.boardView(height)
	case pageDetail:
		return m.detailView(height)
	case pageAutopilot:
		return m.autopilotView(height)
	default:
		return m.inboxView(height)
	}
}

// headerView zeigt Marke, Ansichten und Revision.
func (m *Model) headerView() string {
	leftWidth := textWidth("heddle") + 2
	var tabs []string
	for _, item := range []struct {
		page  page
		label string
	}{
		{pageInbox, "1 Posteingang"},
		{pageTickets, "2 Tickets"},
		{pageBoard, "3 Board"},
	} {
		active := m.page == item.page || (m.page == pageDetail && m.tab == item.page)
		tabs = append(tabs, m.theme.Tab(item.label, active))
		leftWidth += textWidth(item.label) + 2
	}
	if m.page == pageAutopilot {
		tabs = append(tabs, m.theme.Tab("Autopilot", true))
		leftWidth += textWidth("Autopilot") + 2
	}
	left := m.theme.Accented().Bold(true).Render("heddle") + "  " + strings.Join(tabs, "")

	right := "rev " + strconv.FormatInt(m.rev, 10)
	if m.loading || m.revPolling {
		right = "↻ " + right
	}
	if m.snapshot.Index.Paused {
		right = m.theme.Warn().Render("pausiert") + " · " + right
	}
	if m.revErr != nil {
		right = m.theme.Bad().Render("!") + " " + right
	}
	right = m.theme.Dim().Render(right)

	gap := m.width - leftWidth - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	line := left + strings.Repeat(" ", gap) + right
	rule := m.theme.Style(m.theme.Border).Render(strings.Repeat("─", m.width))
	return line + "\n" + rule
}

func (m *Model) filterBar() string {
	return m.theme.Dim().Render("Filter: ") +
		m.theme.Base().Render(m.filter.Summary()) +
		m.theme.Dim().Render("   ·   esc löscht")
}

// footerView zeigt Aktion, Meldung oder Tastenhinweise.
func (m *Model) footerView() string {
	if m.busy != nil {
		elapsed := m.now().Sub(m.busy.Started).Round(time.Second)
		return m.spinner.View() + " " +
			m.theme.Base().Render(m.busy.Action.Label+" … "+elapsed.String())
	}
	if m.toast != nil {
		if m.toast.Err {
			return m.theme.Bad().Bold(true).Render("Fehler: " + m.toast.Text)
		}
		return m.theme.Good().Bold(true).Render("✓ " + m.toast.Text)
	}
	hints := m.pageHints()
	if m.loadErr != nil {
		hints = "Laden fehlgeschlagen: " + m.loadErr.Error() + " · r neu laden"
	} else if m.revErr != nil {
		hints = "Ablage nicht erreichbar · r neu laden"
	}
	return m.theme.Dim().Render(truncate(hints, m.width))
}

func (m *Model) pageHints() string {
	switch m.page {
	case pageTickets:
		return "j/k bewegen · enter öffnen · f Filter · / Suche · n neu · : Palette · ? Hilfe"
	case pageBoard:
		return "h/l Spalte · j/k Ticket · enter öffnen · f Filter · n neu · : Palette · ? Hilfe"
	case pageDetail:
		return "j/k blättern · c Kommentar · s Status · a zuweisen · v prüfen · x Diff · esc zurück · ? Hilfe"
	case pageAutopilot:
		return "S starten · E stoppen · u fortsetzen · r neu laden · esc zurück · ? Hilfe"
	default:
		return "j/k bewegen · enter Ticket · n neu · ctrl+a Autopilot · : Palette · ? Hilfe"
	}
}

// --- Posteingang ----------------------------------------------------------

type inboxLine struct {
	text  string
	entry int
}

func (m *Model) inboxView(height int) string {
	entries, groups := m.inboxEntries()
	if len(entries) == 0 {
		return m.emptyView(height, "Posteingang ist leer — alles ruhig.")
	}
	groupAt := map[int]InboxGroup{}
	for _, group := range groups {
		groupAt[group.Start] = group
	}
	lines := make([]inboxLine, 0, len(entries)+len(groups))
	for index, entry := range entries {
		if group, ok := groupAt[index]; ok {
			header := "▌ " + InboxKindLabel(group.Kind) + "  " + itoa(group.Count)
			lines = append(lines, inboxLine{text: m.theme.Accented().Bold(true).Render(header), entry: -1})
		}
		lines = append(lines, inboxLine{text: m.inboxEntryLine(entry, index == m.inboxCursor), entry: index})
	}
	top := m.windowTop(lines, m.inboxCursor, height)
	out := make([]string, 0, height)
	for _, line := range lines[top:] {
		if len(out) >= height {
			break
		}
		out = append(out, line.text)
	}
	return strings.Join(out, "\n")
}

func (m *Model) inboxEntryLine(entry InboxEntry, selected bool) string {
	ticket := entry.Ticket
	if strings.TrimSpace(ticket) == "" {
		ticket = "—"
	}
	from := entry.From
	if strings.TrimSpace(from) == "" {
		from = "heddle"
	}
	age := ageText(entry.At, m.now())
	const idWidth, fromWidth, ageWidth = 6, 10, 9
	available := m.width - 2 - idWidth - 1 - fromWidth - 4 - ageWidth
	if available < 8 {
		available = 8
	}
	id := m.theme.Base().Bold(selected).Render(pad(ticket, idWidth))
	author := m.theme.AgentStyle(&m.snapshot.Index, from).Render(pad(from, fromWidth))
	text := m.theme.Base().Render(truncate(entry.Text, available))
	ageText := m.theme.Dim().Render(padLeft(age, ageWidth))
	return gutter(selected) + id + " " + author + " " + m.theme.Dim().Render("·") + " " +
		text + " " + ageText
}

func (m *Model) emptyView(height int, text string) string {
	lines := []string{"", m.theme.Dim().Render("  " + text)}
	return frame(strings.Join(lines, "\n"), height)
}

// windowTop wählt den Ausschnitt so, dass der gewählte Eintrag sichtbar ist.
func (m *Model) windowTop(lines []inboxLine, selected, height int) int {
	selectedLine := 0
	for index, line := range lines {
		if line.entry == selected {
			selectedLine = index
			break
		}
	}
	top := 0
	if selectedLine >= height {
		top = selectedLine - height + 1
	}
	if top < 0 {
		top = 0
	}
	return top
}

// --- Hilfe, Filter, Suche, Kommentar -------------------------------------

func (m *Model) helpView(height int) string {
	content := m.helpLines()
	top := clampInt(m.helpScroll, 0, maxInt(0, len(content)-1))
	lines := []string{
		m.theme.Accented().Bold(true).Render("Hilfe") + "  " +
			m.theme.Dim().Render("j/k blättert · esc schließt"),
		"",
	}
	for index := top; index < len(content) && len(lines) < height; index++ {
		lines = append(lines, content[index])
	}
	if height > 2 && len(content) > 0 {
		position := " " + itoa(minInt(top+1, len(content))) + "–" +
			itoa(minInt(top+height-2, len(content))) + "/" + itoa(len(content))
		lines[0] += m.theme.Dim().Render(position)
	}
	return frame(strings.Join(lines, "\n"), height)
}

// helpLines baut die vollständige Hilfe; helpView schneidet daraus ein Fenster.
func (m *Model) helpLines() []string {
	sections := m.keys.HelpSections()
	columnWidth := maxInt(24, (m.width-4)/2)
	half := (len(sections) + 1) / 2
	left := m.helpColumn(sections[:half], columnWidth)
	right := m.helpColumn(sections[half:], columnWidth)
	rows := maxInt(len(left), len(right))
	lines := make([]string, 0, rows)
	for row := range rows {
		leftText, rightText := "", ""
		if row < len(left) {
			leftText = left[row]
		}
		if row < len(right) {
			rightText = right[row]
		}
		lines = append(lines, padRightStyled(leftText, columnWidth)+"  "+rightText)
	}
	return lines
}

func (m *Model) clampHelpScroll() {
	maximum := len(m.helpLines()) - maxInt(1, m.bodyHeight()-2)
	if maximum < 0 {
		maximum = 0
	}
	m.helpScroll = clampInt(m.helpScroll, 0, maximum)
}

func (m *Model) helpColumn(sections []HelpSection, width int) []string {
	lines := make([]string, 0, 24)
	for index, section := range sections {
		if index > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.theme.Strong().Render(section.Title))
		for _, binding := range section.Bindings {
			help := binding.Help()
			lines = append(lines, "  "+m.theme.Accented().Render(pad(help.Key, 10))+
				m.theme.Base().Render(truncate(help.Desc, width-14)))
		}
	}
	return lines
}

func (m *Model) filterView(height int) string {
	values := m.snapshot.Index.Values()
	rows := []struct {
		label  string
		value  string
		values []string
	}{
		{"Fabric", m.filter.Fabric, values.Fabrics},
		{"Team", m.filter.Team, values.Teams},
		{"Repo", m.filter.Repo, values.Repos},
		{"Zuständig", m.filter.Assignee, values.Assignees},
	}
	lines := []string{
		m.theme.Accented().Bold(true).Render("Filter"),
		m.theme.Dim().Render("j/k wählen · enter/Leertaste wechseln · esc schließen"),
		"",
	}
	for index, row := range rows {
		marker := "  "
		style := m.theme.Base()
		if index == m.filterCursor {
			marker = "▌ "
			style = style.Bold(true)
		}
		value := row.value
		if value == "" {
			value = "Alle"
		}
		lines = append(lines, marker+style.Render(pad(row.label, 12))+
			m.theme.Dim().Render(value))
	}
	lines = append(lines, "", m.theme.Dim().Render("Repo: "+shortPath(m.filter.Repo)))
	return frame(strings.Join(lines, "\n"), height)
}

func (m *Model) searchView() string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Border).
		Padding(0, 1).
		Width(maxInt(20, m.width-4))
	content := m.theme.Accented().Bold(true).Render("Suche") + "\n" + m.search.input.View()
	return box.Render(content)
}

func (m *Model) composerView() string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Accent).
		Padding(0, 1).
		Width(maxInt(20, m.width-4))
	title := m.theme.Accented().Bold(true).Render("Kommentar") +
		m.theme.Dim().Render(" · enter senden · esc abbrechen")
	return box.Render(title + "\n" + m.composer.input.View())
}
