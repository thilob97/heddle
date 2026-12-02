// Ticketliste: eine Zeile je Ticket mit Status, Zuständigkeit, Team und
// Alter. Filter und Suche wirken auf dieselbe Liste wie das Board.
package tui

import (
	"strings"
)

func (m *Model) ticketsView(height int) string {
	tickets := m.filteredTickets()
	if height < 2 {
		return ""
	}
	header := m.ticketHeader()
	if len(tickets) == 0 {
		lines := []string{header, ""}
		lines = append(lines, m.theme.Dim().Render("  Kein Ticket entspricht dem Filter."))
		lines = append(lines, m.theme.Dim().Render("  f Filter · / Suche · esc Filter löschen"))
		return frame(strings.Join(lines, "\n"), height)
	}
	cursor := clampInt(m.ticketCursor, 0, len(tickets)-1)
	rows := make([]string, 0, len(tickets))
	for index, ticket := range tickets {
		rows = append(rows, m.ticketRow(ticket, index == cursor))
	}
	top := 0
	if cursor >= height-1 {
		top = cursor - (height - 1) + 1
	}
	end := top + height - 1
	if end > len(rows) {
		end = len(rows)
	}
	lines := append([]string{header}, rows[top:end]...)
	return frame(strings.Join(lines, "\n"), height)
}

func (m *Model) ticketHeader() string {
	titleWidth := m.titleWidth()
	header := "  " + pad("ID", 6) + " " + pad("Status", 10) + " " +
		pad("Zuständig", 12) + " " + pad("Team", 10) + " " +
		pad("Titel", titleWidth) + " " + padLeft("Alter", 7)
	return m.theme.Dim().Render(truncate(header, m.width))
}

func (m *Model) titleWidth() int {
	width := m.width - 54
	if width < 10 {
		width = 10
	}
	return width
}

func (m *Model) ticketRow(ticket TicketEntry, selected bool) string {
	assignee := ticket.Assignee
	if strings.TrimSpace(assignee) == "" {
		assignee = "—"
	}
	team := ticket.Team
	if strings.TrimSpace(team) == "" {
		team = "—"
	}
	age := ageText(ticket.UpdatedAt, m.now())
	title := ticket.Title
	if ticket.Parent != "" {
		title = "↳ " + title
	}

	id := m.theme.Base().Bold(selected).Render(pad(ticket.ID, 6))
	status := m.theme.StatusStyle(ticket.Status).Render(pad(StatusLabel(ticket.Status), 10))
	person := m.theme.AgentStyle(&m.snapshot.Index, assignee).Render(pad(assignee, 12))
	teamText := m.theme.Dim().Render(pad(team, 10))
	titleText := m.theme.Base().Render(pad(title, m.titleWidth()))
	stamp := m.theme.Dim().Render(padLeft(age, 9))
	return gutter(selected) + id + " " + status + " " + person + " " +
		teamText + " " + titleText + " " + stamp
}
