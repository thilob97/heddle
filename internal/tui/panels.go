// Seitenleisten-Inhalt: Status, Posteingang, Tickets, Agenten und
// Autopilot. Die Leisten rahmen und beschneiden in layout.go; hier entstehen
// nur die Innenzeilen.
package tui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// --- Seitenleisten-Inhalt --------------------------------------------------

func (m *Model) statusPanelLines(width int) []string {
	fabric := m.filter.Fabric
	if fabric == "" {
		fabric = "alle"
	}
	team := m.filter.Team
	if team == "" {
		team = "alle"
	}
	sessions := 0
	for _, ticket := range m.snapshot.Index.Tickets {
		sessions += len(ticket.Sessions)
	}
	state, stateStyle := "bereit", m.theme.Base()
	if m.autopilot != nil && m.autopilot.statusKnown {
		state = m.autopilot.status.State
		if state == "" {
			state = "bereit"
		}
		switch panelsState(m.autopilot) {
		case "running":
			stateStyle = m.theme.Good()
		case "paused":
			stateStyle = m.theme.Warn()
		}
	} else if m.snapshot.Index.Paused {
		state, stateStyle = "pausiert", m.theme.Warn()
	}
	modeLine := stateStyle.Render(truncate(state, maxInt(4, width-11)))
	counter := m.theme.Base().Render(itoa(sessions)) + m.theme.Dim().Render(" Sitzungen")
	if width >= 34 {
		counter += m.theme.Dim().Render(" · ") + m.theme.Base().Render(
			itoa(len(m.snapshot.Index.Tickets))) + m.theme.Dim().Render(" Tickets")
	}
	counter += m.theme.Dim().Render(" · rev ") + m.theme.Base().Render(itoa(int(m.rev)))
	return []string{
		m.theme.Dim().Render(pad("Fabric", 10)) + m.theme.Base().Render(truncate(fabric, maxInt(1, width-11))),
		m.theme.Dim().Render(pad("Team", 10)) + m.theme.Base().Render(truncate(team, maxInt(1, width-11))),
		m.theme.Dim().Render(pad("Autopilot", 10)) + modeLine,
		counter,
	}
}

func (m *Model) inboxPanelLines(width, height int) []string {
	entries, groups := m.inboxEntries()
	if len(entries) == 0 {
		return []string{m.theme.Dim().Render("Alles ruhig.")}
	}
	groupAt := map[int]InboxGroup{}
	for _, group := range groups {
		groupAt[group.Start] = group
	}
	type row struct {
		text string
	}
	focused := m.panel == panelInbox
	rows := make([]row, 0, len(entries)+len(groups))
	selectedRow := 0
	for index, entry := range entries {
		if group, ok := groupAt[index]; ok {
			rows = append(rows, row{text: m.theme.Accented().Bold(true).Render(
				InboxKindLabel(group.Kind) + " " + itoa(group.Count))})
		}
		selected := index == m.inboxCursor
		if selected {
			selectedRow = len(rows)
		}
		rows = append(rows, row{text: m.inboxSidebarLine(entry, selected && focused, width)})
	}
	lines := make([]string, len(rows))
	for index, item := range rows {
		lines[index] = item.text
	}
	return windowSelected(lines, selectedRow, height)
}

func (m *Model) inboxSidebarLine(entry InboxEntry, selected bool, width int) string {
	marker := gutter(selected)
	style := m.theme.Base()
	if selected {
		style = style.Bold(true)
	}
	from := entry.From
	if strings.TrimSpace(from) == "" {
		from = "heddle"
	}
	person := m.theme.AgentStyle(&m.snapshot.Index, from).Render(truncate(from, 8))
	ticket := strings.TrimSpace(entry.Ticket)
	head := marker
	if ticket != "" {
		head += style.Render(pad(ticket, 5)) + " "
	}
	head += person
	textWidth := width - textWidth(head) - 2
	if textWidth < 6 {
		return ansi.Truncate(head, width, "…")
	}
	text := m.theme.Dim().Render(truncate(entry.Text, textWidth))
	return head + " " + text
}

func (m *Model) ticketsPanelLines(width, height int) []string {
	tickets := m.filteredTickets()
	if len(tickets) == 0 {
		return []string{m.theme.Dim().Render("Kein Ticket im Filter.")}
	}
	focused := m.panel == panelTickets
	rows := make([]string, 0, len(tickets)+len(StatusOrder))
	selectedRow := 0
	position := 0
	for _, status := range StatusOrder {
		group := []TicketEntry{}
		for _, ticket := range tickets {
			if ticket.Status == status {
				group = append(group, ticket)
			}
		}
		if len(group) == 0 {
			continue
		}
		rows = append(rows, m.theme.StatusStyle(status).Bold(true).Render(
			statusGlyph(status)+" "+StatusLabel(status)+" "+itoa(len(group))))
		for _, ticket := range group {
			selected := position == m.ticketCursor
			if selected {
				selectedRow = len(rows)
			}
			rows = append(rows, m.ticketSidebarLine(ticket, selected && focused, width))
			position++
		}
	}
	return windowSelected(rows, selectedRow, height)
}

// statusGlyph ist das kurze Zeichen eines Status.
func statusGlyph(status string) string {
	switch status {
	case "draft":
		return "◇"
	case "todo":
		return "○"
	case "doing":
		return "◐"
	case "review":
		return "◆"
	case "done":
		return "●"
	case "dropped":
		return "×"
	}
	return "·"
}

func (m *Model) ticketSidebarLine(ticket TicketEntry, selected bool, width int) string {
	marker := gutter(selected)
	style := m.theme.Base()
	if selected {
		style = style.Bold(true)
	}
	assignee := strings.TrimSpace(ticket.Assignee)
	person := ""
	if assignee != "" {
		person = " " + m.theme.AgentStyle(&m.snapshot.Index, assignee).
			Render(truncate(assignee, 8))
	}
	id := m.theme.StatusStyle(ticket.Status).Render(statusGlyph(ticket.Status)) +
		" " + style.Render(ticket.ID)
	titleWidth := width - textWidth(marker) - textWidth(id) - textWidth(person) - 2
	title := ""
	if titleWidth >= 4 {
		title = " " + m.theme.Dim().Render(truncate(ticket.Title, titleWidth))
	}
	return marker + id + person + title
}

func (m *Model) agentsPanelLines(width, height int) []string {
	agents := m.agentSummaries()
	if len(agents) == 0 {
		return []string{m.theme.Dim().Render("Keine Agenten im Roster.")}
	}
	focused := m.panel == panelAgents
	rows := make([]string, 0, len(agents))
	selectedRow := clampInt(m.agentCursor, 0, len(agents)-1)
	for index, agent := range agents {
		selected := index == selectedRow
		if selected {
			selectedRow = len(rows)
		}
		marker := gutter(selected && focused)
		style := m.theme.Base()
		if selected && focused {
			style = style.Bold(true)
		}
		state := "○"
		stateStyle := m.theme.Dim()
		if agent.Running {
			state = "●"
			stateStyle = m.theme.Good()
		}
		name := m.theme.AgentStyle(&m.snapshot.Index, agent.Name).Render(truncate(agent.Name, 12))
		count := m.theme.Dim().Render(itoa(len(agent.Sessions)))
		line := marker + stateStyle.Render(state) + " " + name
		if len(agent.Sessions) > 0 {
			line += " " + count
		}
		rows = append(rows, line)
		if height <= 0 {
			continue
		}
		// Direkt unter jedem Agenten eine knappe Sitzungszeile, solange Platz ist.
		for _, session := range agent.Sessions {
			if width < 20 {
				break
			}
			ticket := session.Ticket
			if ticket == "" {
				ticket = "—"
			}
			rows = append(rows,
				m.theme.Dim().Render("  └ ")+style.Render(truncate(ticket, 6))+
					m.theme.Dim().Render(" "+truncate(session.Session.Status, maxInt(4, width-12))))
		}
	}
	return windowSelected(rows, selectedRow, height)
}

func (m *Model) autopilotPanelLines(width int) []string {
	panel := m.autopilot
	if panel == nil || !panel.statusKnown {
		return []string{
			m.theme.Dim().Render("S startet den Lauf."),
			m.theme.Dim().Render("E stoppt · u setzt fort."),
		}
	}
	state := panel.status.State
	if state == "" {
		state = "bereit"
	}
	style := m.theme.Base()
	if panelsState(panel) == "running" {
		style = m.theme.Good().Bold(true)
	}
	if panelsState(panel) == "paused" {
		style = m.theme.Warn().Bold(true)
	}
	lines := []string{
		m.theme.Dim().Render(pad("Zustand", 9)) + style.Render(truncate(state, maxInt(4, width-10))),
	}
	if panel.status.End != "" {
		lines = append(lines, m.theme.Dim().Render(pad("Ende", 9))+
			m.theme.Base().Render(truncate(panel.status.End, maxInt(4, width-10))))
	}
	if len(panel.log) > 0 {
		lines = append(lines, m.theme.Dim().Render(truncate(panel.log[len(panel.log)-1], width)))
	}
	return lines
}

// --- Agenten ---------------------------------------------------------------

type agentSession struct {
	Ticket  string
	Session Session
}

type agentSummary struct {
	Name     string
	Sessions []agentSession
	Tickets  []TicketEntry
	Running  bool
}

// agentSummaries sammelt Roster und laufende Sitzungen, aktiv zuerst.
func (m *Model) agentSummaries() []agentSummary {
	byName := map[string]*agentSummary{}
	order := []string{}
	add := func(name string) *agentSummary {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil
		}
		if summary, ok := byName[name]; ok {
			return summary
		}
		summary := &agentSummary{Name: name}
		byName[name] = summary
		order = append(order, name)
		return summary
	}
	for _, agent := range m.snapshot.Index.Roster {
		add(agent.Name)
	}
	for _, ticket := range m.snapshot.Index.Tickets {
		if assignee := strings.TrimSpace(ticket.Assignee); assignee != "" {
			summary := add(assignee)
			summary.Tickets = append(summary.Tickets, ticket)
		}
		for _, session := range ticket.Sessions {
			name := strings.TrimSpace(session.Agent)
			if name == "" {
				name = strings.TrimSpace(session.Name)
			}
			summary := add(name)
			if summary == nil {
				continue
			}
			summary.Sessions = append(summary.Sessions, agentSession{Ticket: ticket.ID, Session: session})
			if sessionRunning(session.Status) {
				summary.Running = true
			}
		}
	}
	search := strings.ToLower(strings.TrimSpace(m.filter.Search))
	out := make([]agentSummary, 0, len(order))
	for _, name := range order {
		summary := byName[name]
		if search != "" && !strings.Contains(strings.ToLower(name), search) {
			continue
		}
		out = append(out, *summary)
	}
	sort.SliceStable(out, func(left, right int) bool {
		if out[left].Running != out[right].Running {
			return out[left].Running
		}
		return len(out[left].Sessions) > len(out[right].Sessions)
	})
	return out
}

func sessionRunning(status string) bool {
	status = strings.ToLower(strings.TrimSpace(status))
	return status == "running" || status == "live" || status == "active" || status == "läuft"
}

// selectedAgent liefert den Agenten unter dem Cursor.
func (m *Model) selectedAgent() string {
	agents := m.agentSummaries()
	if m.agentCursor >= 0 && m.agentCursor < len(agents) {
		return agents[m.agentCursor].Name
	}
	return ""
}

// agentTicket sucht das jüngste Ticket eines Agenten.
func (m *Model) agentTicket(name string) string {
	var newest TicketEntry
	found := false
	for _, ticket := range m.snapshot.Index.Tickets {
		matches := ticket.Assignee == name
		if !matches {
			for _, session := range ticket.Sessions {
				if session.Agent == name || session.Name == name {
					matches = true
					break
				}
			}
		}
		if matches && (!found || ticket.UpdatedAt > newest.UpdatedAt) {
			newest = ticket
			found = true
		}
	}
	if !found {
		return ""
	}
	return newest.ID
}
