// Mittige Popups über dem Bild: Hilfe, Filter, Suche, Kommentar,
// Detailaktionen, Palette, Formular, Pager und Befehlsprotokoll.
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// --- Befehlsprotokoll ------------------------------------------------------

func (m *Model) commandLogLines(width, height int) []string {
	if len(m.commandLog) == 0 {
		return []string{m.theme.Dim().Render("Noch kein Befehl ausgeführt.")}
	}
	entries := m.commandLog
	start := maxInt(0, len(entries)-height)
	lines := make([]string, 0, height)
	for _, entry := range entries[start:] {
		mark := m.theme.Good().Render("✓")
		if !entry.OK {
			mark = m.theme.Bad().Render("✗")
		}
		stamp := m.theme.Dim().Render(entry.At.Format("15:04"))
		label := m.theme.Base().Render(truncate(entry.Label, maxInt(8, width-22)))
		line := stamp + " " + mark + " " + label
		if entry.Message != "" {
			rest := width - textWidth(line) - 2
			if rest >= 4 {
				line += " " + m.theme.Dim().Render(truncate(entry.Message, rest))
			}
		}
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) commandLogView(height int) string {
	lines := m.commandLogLines(m.width-2, height-2)
	return m.box("Befehlsprotokoll · @ schließt", m.width, height, false, lines)
}

// --- Popups ---------------------------------------------------------------

func (m *Model) popupHelp() string {
	width, height := m.dialogSize(88, 36)
	innerWidth := width - 2
	innerHeight := height - 2
	content := m.helpLinesForWidth(innerWidth)
	top := clampInt(m.helpScroll, 0, maxInt(0, len(content)-1))
	if top > 0 {
		content = content[top:]
	}
	if len(content) > innerHeight {
		content = content[:innerHeight]
	}
	return m.popupFrame("Hilfe · "+fmt.Sprintf("[%d] %s", m.panel.number(), m.panel.label())+
		" · j/k blättert", width, height, content)
}

func (m *Model) popupFilter() string {
	width, height := m.dialogSize(58, 12)
	lines := m.filterPopupLines(width - 2)
	return m.popupFrame("Filter", width, height, lines)
}

func (m *Model) popupSearch() string {
	width, _ := m.dialogSize(72, 5)
	content := strings.Split(m.search.input.View(), "\n")
	lines := []string{m.theme.Dim().Render("Titel, ID, Agent, Team …"), ""}
	lines = append(lines, content...)
	lines = append(lines, "", m.theme.Dim().Render("enter sucht · esc schließt"))
	return m.popupFrame("Suche", width, 7, lines)
}

func (m *Model) popupComposer() string {
	width, height := m.dialogSize(76, 6)
	lines := []string{m.composer.input.View(), "", m.theme.Dim().Render("enter senden · esc abbrechen")}
	return m.popupFrame("Kommentar", width, height, lines)
}

// popupOverlay rahmt eine Detailaktion mittig ein.
func (m *Model) popupOverlay() string {
	overlay := m.overlay
	width, height := m.dialogSize(maxInt(40, minInt(96, m.width-4)), maxInt(8, minInt(24, m.bodyHeight()-2)))
	innerWidth, innerHeight := width-2, height-2
	content := m.atWidth(innerWidth).overlayView(innerHeight)
	lines := strings.Split(content, "\n")
	if len(lines) > 0 {
		lines = lines[1:] // eigener Titel entfällt; der Rahmen trägt ihn
	}
	return m.popupFrame(overlay.title, width, height, lines)
}

// popupPalette rahmt die Kommandopalette ein.
func (m *Model) popupPalette() string {
	width, height := m.dialogSize(84, 20)
	content := m.palettePopupLines(width-2, height-2)
	return m.popupFrame("Kommandopalette", width, height, content)
}

// popupNewTicket rahmt das Formular ein.
func (m *Model) popupNewTicket() string {
	width, height := m.dialogSize(84, maxInt(12, minInt(24, m.bodyHeight()-2)))
	inner := m.atWidth(width - 2)
	content := inner.newTicketView(height - 2)
	lines := strings.Split(content, "\n")
	if len(lines) > 0 {
		lines = lines[1:]
	}
	return m.popupFrame("Neues Ticket", width, height, lines)
}

// popupPager rahmt die Befehlsausgabe ein.
func (m *Model) popupPager() string {
	width, height := m.dialogSize(maxInt(40, minInt(110, m.width-4)), maxInt(8, m.bodyHeight()-2))
	inner := m.atWidth(width - 2)
	content := inner.pagerView(height - 2)
	lines := strings.Split(content, "\n")
	if len(lines) > 0 {
		lines = lines[1:]
	}
	return m.popupFrame("Ausgabe", width, height, lines)
}

// helpOrder stellt die Tasten der fokussierten Leiste nach vorn.
func (m *Model) helpOrder() []HelpSection {
	sections := m.keys.HelpSections()
	priority := ""
	switch m.panel {
	case panelInbox, panelTickets:
		priority = "Ticket"
	case panelAgents:
		priority = "Posteingang und Listen"
	case panelAutopilot:
		priority = "Autopilot"
	case panelStatus:
		priority = "Allgemein"
	}
	if priority == "" {
		return sections
	}
	ordered := make([]HelpSection, 0, len(sections))
	for _, section := range sections {
		if section.Title == priority {
			ordered = append(ordered, section)
			break
		}
	}
	for _, section := range sections {
		if section.Title != priority {
			ordered = append(ordered, section)
		}
	}
	return ordered
}

// helpLinesForWidth baut die Hilfe zweispaltig für eine feste Breite.
func (m *Model) helpLinesForWidth(width int) []string {
	focus := fmt.Sprintf("Fokus: [%d] %s — %s", m.panel.number(), m.panel.label(),
		m.footerHints())
	sections := m.helpOrder()
	columnWidth := maxInt(24, (width-2)/2)
	half := (len(sections) + 1) / 2
	left := m.helpColumn(sections[:half], columnWidth)
	right := m.helpColumn(sections[half:], columnWidth)
	rows := maxInt(len(left), len(right))
	lines := make([]string, 0, rows+2)
	lines = append(lines, m.theme.Accented().Render(ansi.Truncate(focus, width, "…")), "")
	for row := 0; row < rows; row++ {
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

// wordWrapText bricht Text weich für eine Breite.
func wordWrapText(text string, width int) string {
	return strings.Join(wordWrap(text, width, 0), "\n")
}
