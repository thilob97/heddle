// Board: alle sechs Statusspalten von Entwurf bis Verworfen. Auf breiten
// Terminals stehen sie nebeneinander; unter 72 Spalten schiebt h/l ein
// Fenster aus kompakten Spalten. Jede Karte zeigt Zuständigkeit, Prüflauf-
// und Urteilspunkt, Wartemarke und Alter.
package tui

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// boardMinComfort ist die Breite, ab der alle Spalten nebeneinander passen.
const boardMinComfort = 72

// boardCompactWidth ist die Mindestbreite einer Spalte im Schiebefenster.
const boardCompactWidth = 15

func (m *Model) boardView(height int) string {
	if height < 3 {
		return ""
	}
	columns := len(StatusOrder)
	visible := columns
	columnWidth := (m.width - (visible - 1)) / visible
	if m.width < boardMinComfort {
		visible = maxInt(1, (m.width+1)/boardCompactWidth)
		if visible > columns {
			visible = columns
		}
		columnWidth = maxInt(8, (m.width-(visible-1))/visible)
	}
	if columnWidth < 1 {
		columnWidth = 1
	}
	first := 0
	active := clampInt(m.boardColumn, 0, columns-1)
	if active >= visible {
		first = active - visible + 1
	}
	if active < first {
		first = active
	}
	if first > columns-visible {
		first = columns - visible
	}
	if first < 0 {
		first = 0
	}

	rendered := make([][]string, 0, visible)
	for column := first; column < first+visible && column < columns; column++ {
		rendered = append(rendered, m.boardColumnLines(column, columnWidth, height))
	}
	rows := make([]string, 0, height)
	for row := range height {
		cells := make([]string, 0, len(rendered))
		for _, column := range rendered {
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
	count := m.theme.Dim().Render(itoa(len(tickets)))
	label := labelStyle.Render(StatusLabel(status))
	header := marker + label
	if lipgloss.Width(header)+1+lipgloss.Width(count) <= width {
		header += " " + count
	}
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
	marker := "  "
	titleStyle := m.theme.Base()
	if selected {
		marker = "▸ "
		titleStyle = titleStyle.Bold(true)
	}
	if width < 8 {
		line := marker + titleStyle.Render(pad(ticket.ID, maxInt(1, width-textWidth(marker))))
		return []string{truncateStyled(line, width), "", ""}
	}

	assignee := strings.TrimSpace(ticket.Assignee)
	person := ""
	if assignee != "" && width >= 10 {
		person = " " + m.theme.AgentStyle(&m.snapshot.Index, assignee).
			Render(truncate(assignee, maxInt(1, width-textWidth(marker)-7)))
	}
	first := marker + titleStyle.Render(truncate(ticket.ID, 6)) + person

	detail := m.boardCardDetails(ticket, width)
	if width < 12 {
		title := ""
		if lines := wordWrap(ticket.Title, width-2, 1); len(lines) > 0 {
			title = lines[0]
		}
		return []string{
			truncateStyled(first, width),
			truncateStyled("  "+titleStyle.Render(title), width),
			detail,
			"",
		}
	}

	titleWidth := width - 2
	titleLines := wordWrap(ticket.Title, titleWidth, 2)
	second := "  "
	if len(titleLines) > 0 {
		second += titleStyle.Render(titleLines[0])
	}
	third := "  "
	if len(titleLines) > 1 {
		third += titleStyle.Render(titleLines[1])
	}
	return []string{
		truncateStyled(first, width),
		truncateStyled(second, width),
		truncateStyled(third, width),
		detail,
		"",
	}
}

// boardCardDetails baut die Zeile aus Prüflauf-, Urteilspunkt, Wartemarke
// und Alter. Punkte bleiben auch ohne Farbe durch ihre Form unterscheidbar.
func (m *Model) boardCardDetails(ticket TicketEntry, width int) string {
	parts := make([]string, 0, 3)
	if strings.TrimSpace(ticket.Checks) != "" {
		parts = append(parts, m.theme.Style(m.theme.CheckColor(ticket.Checks)).Render("●"))
	}
	if strings.TrimSpace(ticket.Verdict) != "" {
		parts = append(parts, m.theme.Style(m.theme.CheckColor(ticket.Verdict)).Render("◆"))
	}
	if waiting := len(ticket.Waiting) + len(ticket.BlockedBy); waiting > 0 {
		parts = append(parts, m.theme.Warn().Render("⏳"+itoa(waiting)))
	}
	left := strings.Join(parts, " ")
	if width < 16 {
		// Schmale Spalten: Zeichen ohne Zwischenraum und kurzes Alter.
		compact := strings.Join(parts, "")
		age := m.theme.Dim().Render(ageShort(ticket.UpdatedAt, m.now()))
		if compact == "" {
			return truncateStyled(age, width)
		}
		return truncateStyled(compact+" "+age, width)
	}
	age := m.theme.Dim().Render(ageText(ticket.UpdatedAt, m.now()))
	if left == "" {
		return truncateStyled("  "+age, width)
	}
	gap := width - 2 - lipgloss.Width(left) - lipgloss.Width(age)
	if gap >= 1 {
		return "  " + left + strings.Repeat(" ", gap) + age
	}
	return truncateStyled("  "+left+" "+age, width)
}

// ageShort ist das knappe Alter für schmale Boardspalten.
func ageShort(at int64, now time.Time) string {
	if at <= 0 {
		return "—"
	}
	delta := now.Sub(time.UnixMilli(at))
	switch {
	case delta < time.Minute:
		return "jetzt"
	case delta < time.Hour:
		return strconv.Itoa(int(delta.Minutes())) + "m"
	case delta < 24*time.Hour:
		return strconv.Itoa(int(delta.Hours())) + "h"
	case delta < 7*24*time.Hour:
		return strconv.Itoa(int(delta.Hours()/24)) + "d"
	default:
		return time.UnixMilli(at).In(time.Local).Format("02.01.")
	}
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
