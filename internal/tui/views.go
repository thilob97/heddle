// Bildschirmaufbau der LazyGit-artigen Oberfläche: Kopfzeile, gestapelte
// Seitenleisten, Hauptfenster mit Reitern, Befehlsprotokoll und Statuszeile.
// Popups liegen mittig über dem Bild wie Menüs bei LazyGit.
package tui

import (
	"strings"
)

// View zeichnet den Bildschirm.
func (m *Model) View() string {
	if !m.ready {
		return m.theme.Dim().Render("heddle wird geladen …")
	}
	if m.quitting {
		return ""
	}
	bodyHeight := m.bodyHeight()
	body := m.shell(bodyHeight)
	if m.boardOpen {
		board := m.atWidth(maxInt(4, m.width-2)).boardView(maxInt(1, bodyHeight-2))
		body = m.box("Board · b zurück", m.width, bodyHeight, true,
			strings.Split(board, "\n"))
	}

	switch {
	case m.pager != nil:
		body = m.centerPopup(body, m.popupPager(), m.width, bodyHeight)
	case m.palette != nil:
		body = m.centerPopup(body, m.popupPalette(), m.width, bodyHeight)
	case m.newTicket != nil:
		body = m.centerPopup(body, m.popupNewTicket(), m.width, bodyHeight)
	case m.overlay != nil:
		body = m.centerPopup(body, m.popupOverlay(), m.width, bodyHeight)
	case m.helpOpen:
		body = m.centerPopup(body, m.popupHelp(), m.width, bodyHeight)
	case m.filterOpen:
		body = m.centerPopup(body, m.popupFilter(), m.width, bodyHeight)
	case m.searchOpen:
		body = m.centerPopup(body, m.popupSearch(), m.width, bodyHeight)
	case m.composer != nil:
		body = m.centerPopup(body, m.popupComposer(), m.width, bodyHeight)
	}

	parts := []string{m.headerLine(), frame(body, bodyHeight)}
	if height := m.commandLogHeight(); height > 0 {
		parts = append(parts, m.commandLogView(height))
	}
	parts = append(parts, m.footerView())
	return strings.Join(parts, "\n")
}

// --- Hilfe, Filter --------------------------------------------------------

// helpLines baut die vollständige Hilfe zweispaltig.
func (m *Model) helpLines() []string {
	return m.helpLinesForWidth(maxInt(40, m.width))
}

func (m *Model) clampHelpScroll() {
	maximum := len(m.helpLines()) - maxInt(1, m.bodyHeight()-4)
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

// filterPopupLines zeigt die vier Filterzeilen für das Popup.
func (m *Model) filterPopupLines(width int) []string {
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
	lines := []string{m.theme.Dim().Render("j/k wählen · enter wechseln · esc schließen"), ""}
	for index, row := range rows {
		marker := "  "
		style := m.theme.Base()
		if index == m.filterCursor {
			marker = "▸ "
			style = style.Bold(true)
		}
		value := row.value
		if value == "" {
			value = "Alle"
		}
		lines = append(lines, marker+style.Render(pad(row.label, 12))+
			m.theme.Dim().Render(truncate(value, maxInt(4, width-13))))
	}
	lines = append(lines, "", m.theme.Dim().Render("Repo: "+shortPath(m.filter.Repo)))
	return lines
}
