// Board: die Statusspalten Entwurf bis Verworfen. Auf schmalen Terminals
// sind drei Spalten sichtbar; h/l schiebt das Fenster.
package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func (m *Model) boardView(height int) string {
	if height < 3 {
		return ""
	}
	visible := 6
	if m.width < 112 {
		visible = 3
	}
	if visible > len(StatusOrder) {
		visible = len(StatusOrder)
	}
	columnWidth := (m.width - (visible - 1)) / visible
	if columnWidth < 12 {
		columnWidth = 12
	}
	first := 0
	active := clampInt(m.boardColumn, 0, len(StatusOrder)-1)
	if active >= visible {
		first = active - visible + 1
	}
	if active < first {
		first = active
	}
	if first > len(StatusOrder)-visible {
		first = len(StatusOrder) - visible
	}
	if first < 0 {
		first = 0
	}

	columns := make([][]string, 0, visible)
	for column := first; column < first+visible && column < len(StatusOrder); column++ {
		columns = append(columns, m.boardColumnLines(column, columnWidth, height))
	}
	rows := make([]string, 0, height)
	for row := range height {
		cells := make([]string, 0, len(columns))
		for _, column := range columns {
			cell := ""
			if row < len(column) {
				cell = column[row]
			}
			cells = append(cells, padRightStyled(cell, columnWidth))
		}
		rows = append(rows, strings.Join(cells, " "))
	}
	return strings.Join(rows, "\n")
}

func (m *Model) boardColumnLines(column, width, height int) []string {
	status := StatusOrder[column]
	tickets := m.boardTickets(status)
	active := column == m.boardColumn
	marker := "  "
	labelStyle := m.theme.StatusStyle(status)
	if active {
		marker = "▌ "
		labelStyle = labelStyle.Bold(true)
	}
	header := marker + labelStyle.Render(StatusLabel(status)) + "  " +
		m.theme.Dim().Render(itoa(len(tickets)))
	lines := []string{truncateStyled(header, width), ""}

	cursor := clampInt(m.boardCursor[column], 0, maxInt(0, len(tickets)-1))
	if len(tickets) == 0 {
		lines = append(lines, m.theme.Dim().Render("  (leer)"))
	}
	for index, ticket := range tickets {
		if len(lines) >= height {
			break
		}
		selected := active && index == cursor
		lines = append(lines, m.boardCard(ticket, selected, width)...)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return lines
}

func (m *Model) boardCard(ticket TicketEntry, selected bool, width int) []string {
	assignee := ticket.Assignee
	if strings.TrimSpace(assignee) == "" {
		assignee = "—"
	}
	marker := "  "
	titleStyle := m.theme.Base()
	if selected {
		marker = "▸ "
		titleStyle = titleStyle.Bold(true)
	}
	idWidth := 6
	personWidth := width - textWidth(marker) - idWidth - 1
	if personWidth < 3 {
		personWidth = 3
	}
	id := titleStyle.Render(pad(ticket.ID, idWidth))
	person := m.theme.AgentStyle(&m.snapshot.Index, assignee).Render(truncate(assignee, personWidth))
	first := marker + id + " " + person

	wrapped := wordWrap(ticket.Title, width-2, 2)
	second := "  " + titleStyle.Render(truncate(ticket.Title, width-2))
	third := ""
	if len(wrapped) > 1 {
		second = "  " + titleStyle.Render(wrapped[0])
		third = "  " + titleStyle.Render(wrapped[1])
	} else if len(wrapped) == 1 {
		second = "  " + titleStyle.Render(wrapped[0])
	}
	return []string{truncateStyled(first, width), truncateStyled(second, width), truncateStyled(third, width), ""}
}

// padRightStyled füllt eine bereits gerenderte Zeile auf die Anzeigebreite auf.
func padRightStyled(text string, width int) string {
	missing := width - lipgloss.Width(text)
	if missing <= 0 {
		return text
	}
	return text + strings.Repeat(" ", missing)
}

// truncateStyled kürzt eine gerenderte Zeile anhand ihrer Anzeigebreite.
func truncateStyled(text string, width int) string {
	if lipgloss.Width(text) <= width {
		return text
	}
	// Gestylte Zeilen lassen sich nicht gefahrlos mitten im Escape kürzen;
	// die Karten sind deshalb vor dem Stylen bereits grob gekürzt. Hier
	// bleibt nur das harte Abschneiden sichtbarer Zeichen über lipgloss.
	return lipgloss.NewStyle().MaxWidth(width).Render(text)
}
