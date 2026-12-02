// Hauptfenster: Reiter, Ticketübersicht, Verlauf, Änderungen, Diff und die
// Kontextansichten für Status und Agenten.
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// --- Hauptfenster ----------------------------------------------------------

func (m *Model) mainContentWidth() int {
	return maxInt(1, m.mainWidth()-2)
}

func (m *Model) mainWidth() int {
	if m.portrait() {
		return m.width
	}
	return m.width - m.sidebarWidth() - 1
}

// mainTitle liefert den Reiterstreifen für die obere Rahmenkante.
func (m *Model) mainTitle() string {
	inner := m.mainWidth() - 2
	switch m.panel {
	case panelStatus:
		return "Status"
	case panelAutopilot:
		return "Autopilot"
	case panelAgents:
		if agent := m.selectedAgent(); agent != "" {
			return "Agent " + agent
		}
		return "Agenten"
	}
	if m.detail == nil {
		return m.panel.label()
	}
	tabs := make([]string, 0, int(tabCount))
	for tab := mainTab(0); tab < tabCount; tab++ {
		label := tab.label()
		if tab == m.mainTab {
			if m.theme.Enabled {
				label = lipgloss.NewStyle().Bold(true).Foreground(m.theme.Success).Render(label)
			} else {
				label = "[" + label + "]"
			}
		} else {
			label = m.theme.Dim().Render(label)
		}
		tabs = append(tabs, label)
	}
	title := m.theme.Dim().Render(m.detail.ID) + m.theme.Dim().Render("  ") +
		strings.Join(tabs, m.theme.Dim().Render(" · "))
	return ansi.Truncate(title, maxInt(4, inner-2), "…")
}

// mainView zeichnet das Hauptfenster mit Reitern und Inhalt.
func (m *Model) mainView(width, height int) string {
	if width < 4 || height < 2 {
		return ""
	}
	inner := width - 2
	innerHeight := height - 2
	lines := m.mainLines(inner)
	scroll := 0
	if m.detail != nil && (m.panel == panelInbox || m.panel == panelTickets) {
		scroll = m.detail.Scroll
	}
	if m.boardOpen {
		board := m.atWidth(inner).boardView(innerHeight)
		return m.box("Board · b zurück", width, height, true, strings.Split(board, "\n"))
	}
	if scroll > 0 && len(lines) > innerHeight {
		maxScroll := maxInt(0, len(lines)-innerHeight)
		scroll = clampInt(scroll, 0, maxScroll)
		end := minInt(len(lines), scroll+innerHeight)
		lines = lines[scroll:end]
	}
	return m.box(m.mainTitle(), width, height, m.mainFocused || m.boardOpen, lines)
}

// mainLines erzeugt den Inhalt des Hauptfensters für die aktuelle Auswahl.
func (m *Model) mainLines(innerWidth int) []string {
	switch m.panel {
	case panelStatus:
		return m.statusMainLines(innerWidth)
	case panelAutopilot:
		return m.autopilotMainLines(innerWidth)
	case panelAgents:
		return m.agentMainLines(innerWidth)
	}
	if m.detail == nil {
		return m.selectionPlaceholderLines(innerWidth)
	}
	return m.ticketMainLines(innerWidth)
}

func (m *Model) selectionPlaceholderLines(width int) []string {
	lines := []string{m.theme.Strong().Render(m.panel.label())}
	entry, ok := m.selectedInboxEntry()
	if m.panel == panelInbox && ok {
		lines = append(lines, m.theme.Dim().Render(InboxKindLabel(entry.Kind)+
			" von "+dash(entry.From)), "")
		lines = append(lines, strings.Split(wordWrapText(entry.Text, width-2), "\n")...)
		lines = append(lines, "", m.theme.Dim().Render("Kein Ticket verknüpft."))
		return lines
	}
	lines = append(lines, "", m.theme.Dim().Render("Keine Auswahl."))
	return lines
}

func (m *Model) selectedInboxEntry() (InboxEntry, bool) {
	entries, _ := m.inboxEntries()
	if m.inboxCursor >= 0 && m.inboxCursor < len(entries) {
		return entries[m.inboxCursor], true
	}
	return InboxEntry{}, false
}

func (m *Model) statusMainLines(width int) []string {
	lines := []string{
		m.theme.Accented().Bold(true).Render("Lage"),
		"",
	}
	counts := map[string]int{}
	for _, ticket := range m.snapshot.Index.Tickets {
		counts[ticket.Status]++
	}
	for _, status := range StatusOrder {
		line := m.theme.StatusStyle(status).Render(pad(statusGlyph(status)+" "+StatusLabel(status), 14)) +
			m.theme.Base().Render(itoa(counts[status]))
		bar := ""
		if counts[status] > 0 {
			bar = m.theme.StatusStyle(status).Render(strings.Repeat("▮", minInt(counts[status], maxInt(1, width-20))))
		}
		lines = append(lines, line+"  "+bar)
	}
	sessions := 0
	for _, ticket := range m.snapshot.Index.Tickets {
		sessions += len(ticket.Sessions)
	}
	lines = append(lines, "",
		m.theme.Dim().Render("Sitzungen  ")+m.theme.Base().Render(itoa(sessions)),
		m.theme.Dim().Render("Posteingang ")+m.theme.Base().Render(itoa(len(m.snapshot.Index.Inbox))),
		m.theme.Dim().Render("Revision   ")+m.theme.Base().Render(itoa(int(m.rev))),
	)
	mode := "bereit"
	if m.snapshot.Index.Paused {
		mode = "pausiert"
	}
	lines = append(lines, m.theme.Dim().Render("Modus      ")+m.theme.Base().Render(mode))
	if m.autopilot != nil && m.autopilot.statusKnown {
		lines = append(lines, "",
			m.theme.Dim().Render("Autopilot  ")+m.theme.Base().Render(m.autopilot.status.State))
	}
	return lines
}

func (m *Model) agentMainLines(width int) []string {
	name := m.selectedAgent()
	if name == "" {
		return []string{m.theme.Dim().Render("Kein Agent gewählt.")}
	}
	var summary agentSummary
	for _, candidate := range m.agentSummaries() {
		if candidate.Name == name {
			summary = candidate
			break
		}
	}
	state := "bereit"
	stateStyle := m.theme.Dim()
	if summary.Running {
		state = "läuft"
		stateStyle = m.theme.Good()
	}
	lines := []string{
		m.theme.AgentStyle(&m.snapshot.Index, name).Render(name) + "  " + stateStyle.Render(state),
		"",
		m.sectionTitle("Sitzungen") + m.theme.Dim().Render("   "+itoa(len(summary.Sessions))),
	}
	if len(summary.Sessions) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Keine Sitzung erfasst."))
	}
	for _, item := range summary.Sessions {
		session := item.Session
		line := "  " + m.theme.Good().Render("● ") +
			m.theme.Base().Render(dash(item.Ticket)) + " " +
			m.theme.Base().Render(dash(session.Name))
		if session.Status != "" {
			line += m.theme.Dim().Render(" · " + session.Status)
		}
		if session.Terminal != "" {
			line += m.theme.Dim().Render(" · " + session.Terminal)
		}
		if session.Cost > 0 {
			line += m.theme.Dim().Render(" · " + formatCost(session.Cost))
		}
		lines = append(lines, line)
	}
	if len(summary.Tickets) > 0 {
		lines = append(lines, "", m.sectionTitle("Tickets"))
		for _, ticket := range summary.Tickets {
			lines = append(lines, "  "+m.theme.StatusStyle(ticket.Status).Render(statusGlyph(ticket.Status))+
				" "+m.theme.Base().Render(ticket.ID)+" "+
				m.theme.Dim().Render(truncate(ticket.Title, maxInt(6, width-16))))
		}
	}
	lines = append(lines, m.agentSubagentLines(name, width)...)
	return lines
}

// agentSubagentLines zeigt den Subagentenbaum des geladenen Tickets.
func (m *Model) agentSubagentLines(name string, width int) []string {
	if m.detail == nil || m.detail.Extras == nil {
		return nil
	}
	lines := []string{"", m.sectionTitle("Subagenten")}
	count := 0
	wm := m.atWidth(width)
	for _, entry := range m.detail.Extras.Sessions {
		agent := entry.Agent
		if agent == "" {
			agent = entry.Session
		}
		if !strings.EqualFold(agent, name) {
			continue
		}
		lines = append(lines, wm.entryLine(entry))
		lines = append(lines, wm.subagentLines(entry.Subagents, "    ")...)
		count++
	}
	if count == 0 {
		lines = append(lines, m.theme.Dim().Render("  Keine Subagenten sichtbar."))
	}
	return lines
}

// ticketEntry sucht die Indexzeile eines Tickets.
func (m *Model) ticketEntry(id string) (TicketEntry, bool) {
	for _, entry := range m.snapshot.Index.Tickets {
		if entry.ID == id {
			return entry, true
		}
	}
	return TicketEntry{}, false
}

func (m *Model) ticketMainLines(width int) []string {
	detail := m.detail
	ticket := detail.Ticket
	if ticket == nil {
		lines := []string{m.theme.Strong().Render("Ticket " + detail.ID)}
		if detail.Err != nil {
			lines = append(lines, m.theme.Bad().Render(detail.Err.Error()))
		} else if detail.Loading {
			lines = append(lines, m.theme.Dim().Render(m.spinner.View()+" Ticket lädt …"))
		} else {
			lines = append(lines, m.theme.Dim().Render("Kein Lesemodell für dieses Ticket."))
		}
		return lines
	}
	key := m.ticketMainCacheKey(width, ticket)
	if detail.mainCacheKey == key {
		return detail.mainCache
	}
	var lines []string
	wm := m.atWidth(width)
	switch m.mainTab {
	case tabHistory:
		lines = wm.historySection(ticket)
	case tabChanges:
		lines = wm.changesSection(ticket)
	case tabDiff:
		lines = wm.diffTabLines(ticket)
	default:
		lines = wm.ticketOverviewLines(ticket)
	}
	for index := range lines {
		lines[index] = ansi.Truncate(lines[index], width, "…")
	}
	detail.mainCacheKey = key
	detail.mainCache = lines
	return lines
}

func (m *Model) ticketMainCacheKey(width int, ticket *TicketDetail) string {
	extras := "0"
	if m.detail.Extras != nil {
		extras = fmt.Sprintf("%d/%d/%d/%v", len(m.detail.Extras.Events),
			len(m.detail.Extras.Sessions), len(m.detail.Extras.Attachments),
			m.detail.Extras.Diff != nil)
	}
	diff := m.detail.DiffPath
	if m.detail.DiffLoading {
		diff += "|lade"
	}
	if m.detail.DiffErr != nil {
		diff += "|" + m.detail.DiffErr.Error()
	}
	return fmt.Sprintf("%s|%d|%d|%s|%s|%d|%s|%s|%s", ticket.ID, width, m.mainTab,
		ticket.Status, ticket.Body, len(ticket.Comments), extras, diff, m.detailDiffStamp(ticket))
}

func (m *Model) detailDiffStamp(ticket *TicketDetail) string {
	return fmt.Sprintf("%d/%v/%v", ticket.UpdatedAt, ticket.Checks != nil, ticket.Verdict != nil)
}

// ticketOverviewLines ist der Ticket-Reiter: Kopf, Warten, Blocker, Prüflauf,
// Vorschläge, Text, Sitzungen und Anhänge.
func (m *Model) ticketOverviewLines(ticket *TicketDetail) []string {
	lines := make([]string, 0, 96)
	lines = append(lines, m.theme.Strong().Render(ticket.ID+"  "+ticket.Title))
	lines = append(lines, m.headerStatusLine(ticket))
	lines = append(lines, m.headerOrgLine(ticket))
	lines = append(lines, m.headerMetaLine(ticket))
	lines = append(lines, m.headerWorktreeLine(ticket))
	lines = append(lines, m.headerPathLine(ticket))
	if stall := ticket.Stall; stall != nil && stall.Attention {
		lines = append(lines, m.theme.Warn().Render("Achtung: "+stall.Reason))
	}
	if section := m.waitsSection(ticket); len(section) > 0 {
		lines = append(lines, section...)
	}
	if section := m.blockerSection(ticket); len(section) > 0 {
		lines = append(lines, section...)
	}
	lines = append(lines, m.checksSection(ticket)...)
	if section := m.proposalSection(ticket); len(section) > 0 {
		lines = append(lines, section...)
	}
	lines = append(lines, "", m.sectionTitle("Text"), "")
	if strings.TrimSpace(ticket.Body) == "" {
		lines = append(lines, m.theme.Dim().Render("  (kein Text)"))
	} else {
		lines = append(lines, strings.Split(renderMarkdownThemed(ticket.Body, maxInt(10, m.width-2), m.theme), "\n")...)
	}
	lines = append(lines, m.sessionsSection(ticket)...)
	if section := m.attachmentsSection(ticket); len(section) > 0 {
		lines = append(lines, section...)
	}
	return lines
}

// diffTabLines zeigt Dateiliste und geladenen Diff.
func (m *Model) diffTabLines(ticket *TicketDetail) []string {
	lines := []string{m.sectionTitle("Diff") + m.theme.Dim().Render("   x öffnet die Dateiliste")}
	extras := m.detail.Extras
	switch {
	case m.detail.ExtrasLoading && extras == nil:
		lines = append(lines, m.theme.Dim().Render(m.spinner.View()+" Änderungen laden …"))
		return lines
	case m.detail.ExtrasErr != nil:
		lines = append(lines, m.theme.Bad().Render(m.detail.ExtrasErr.Error()))
		return lines
	case extras == nil || extras.Diff == nil:
		lines = append(lines, m.theme.Dim().Render("Keine Änderungsdaten."))
		return lines
	case extras.DiffErr != nil:
		lines = append(lines, m.theme.Dim().Render(extras.DiffErr.Error()))
		return lines
	}
	diff := extras.Diff
	if len(diff.Files) == 0 {
		lines = append(lines, m.theme.Dim().Render("Keine Datei geändert."))
		return lines
	}
	for index, file := range diff.Files {
		selected := index == m.diffCursor
		marker := "  "
		style := m.theme.Base()
		if selected {
			marker = "▸ "
			style = style.Bold(true)
		}
		line := marker + m.theme.Accented().Render(truncate(file.Path, maxInt(8, m.width-20)))
		if file.Binary {
			line += m.theme.Dim().Render("  binär")
		} else {
			line += m.theme.Good().Render(" +"+itoa(file.Added)) +
				m.theme.Bad().Render(" -"+itoa(file.Deleted))
		}
		lines = append(lines, style.Render(line))
	}
	lines = append(lines, "")
	if m.detail.DiffLoading {
		lines = append(lines, m.theme.Dim().Render(m.spinner.View()+" "+dash(m.detail.DiffPath)+" lädt …"))
		return lines
	}
	if m.detail.DiffErr != nil {
		lines = append(lines, m.theme.Bad().Render(m.detail.DiffErr.Error()))
		return lines
	}
	if strings.TrimSpace(m.detail.DiffText) == "" {
		lines = append(lines, m.theme.Dim().Render("Keine Diff-Datei geladen."))
		return lines
	}
	for _, line := range strings.Split(m.detail.DiffText, "\n") {
		lines = append(lines, m.diffLine(line))
	}
	return lines
}
