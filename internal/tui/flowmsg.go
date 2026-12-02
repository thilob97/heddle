// Nachrichten der Flüsse (Palette, neues Ticket, Autopilot): Leseergebnisse
// und abgeschlossene Befehle. Die Fälle bleiben vor dem allgemeinen Update,
// damit der Pager und das Autopilot-Panel ihre eigene Fortsetzung bekommen.
package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *Model) handleFlowMsg(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case templatesMsg:
		if m.newTicket == nil {
			return nil, true
		}
		if msg.err != nil {
			m.newTicket.readErr = "Vorlagen: " + msg.err.Error()
			m.newTicket.templates = nil
		} else {
			m.newTicket.readErr = ""
			m.newTicket.templates = msg.names
		}
		return nil, true

	case issuesMsg:
		if m.newTicket == nil || msg.repo != m.newTicket.repo() {
			return nil, true
		}
		if msg.err != nil {
			m.newTicket.readErr = "Issues: " + msg.err.Error()
			m.newTicket.issues = nil
		} else {
			m.newTicket.readErr = ""
			m.newTicket.issues = msg.items
		}
		return nil, true

	case autopilotStatusMsg:
		if m.autopilot == nil {
			return nil, true
		}
		m.autopilot.loading = false
		if msg.err != nil {
			m.autopilot.err = msg.err.Error()
		} else {
			m.autopilot.err = ""
			m.autopilot.status = msg.status
			m.autopilot.statusKnown = true
		}
		m.autopilot.loadedAt = m.now()
		return nil, true

	case autopilotLogMsg:
		if m.autopilot == nil {
			return nil, true
		}
		if msg.err != nil {
			m.autopilot.err = msg.err.Error()
		} else {
			m.autopilot.err = ""
			m.autopilot.log = msg.lines
			m.autopilot.scroll = len(msg.lines)
			m.clampAutopilotScroll()
		}
		return nil, true

	case actionDoneMsg:
		// Befehle aus der Palette zeigen ihre Ausgabe im Pager.
		if m.pagerPending != nil {
			m.logCommand(msg.action, msg.result)
			pager := m.pagerPending
			m.pagerPending = nil
			m.busy = nil
			pager.Lines = pagerLines(msg.result)
			pager.Err = !msg.result.OK()
			m.pager = pager
			m.clampPager()
			if msg.result.OK() {
				return m.loadIndexCmd(), true
			}
			return nil, true
		}
		// Autopilot-Aktionen laden Status und Log neu.
		if m.panel == panelAutopilot && strings.HasPrefix(msg.action.Label, "Autopilot") {
			m.logCommand(msg.action, msg.result)
			m.busy = nil
			m.setToast(msg.result.Message(), !msg.result.OK())
			cmds := []tea.Cmd{m.loadAutopilotCmd()}
			if msg.result.OK() {
				cmds = append(cmds, m.loadIndexCmd())
			}
			return tea.Batch(cmds...), true
		}
	}
	return nil, false
}
