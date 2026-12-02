// LazyGit-artiger Bildschirmaufbau: Rahmen, Maße, Kopf- und Statuszeile
// sowie die gestapelten Seitenleisten. Die Innenansichten liefern nur Zeilen;
// hier werden sie gesetzt.
package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// --- Rahmen und Maße -------------------------------------------------------

// sidebarWidth liefert die Breite der Seitenleiste; unter 72 Spalten wird
// gestapelt (Porträt wie bei LazyGit).
func (m *Model) sidebarWidth() int {
	if m.width < 72 {
		return m.width
	}
	switch {
	case m.width >= 140:
		return 40
	case m.width >= 100:
		return 34
	default:
		return 28
	}
}

// portrait meldet, ob Seitenleiste und Hauptfenster untereinander stehen.
func (m *Model) portrait() bool { return m.width < 72 }

// sidebarHeights verteilt die verfügbare Höhe auf die fünf Leisten. Die
// aktive Leiste wächst, der Rest teilt den Rest gleichmäßig.
func (m *Model) sidebarHeights(total int) []int {
	minimum := [panelCount]int{6, 4, 6, 4, 4}
	sum := 0
	for _, value := range minimum {
		sum += value
	}
	heights := make([]int, panelCount)
	if total < 20 {
		for index := range heights {
			heights[index] = 3
		}
		return heights
	}
	if total < sum {
		for index := range heights {
			heights[index] = 4
		}
		heights[panelStatus] += total - 4*panelCount
		return heights
	}
	copy(heights, minimum[:])
	extra := total - sum
	active := int(m.panel)
	grow := minInt(extra, 8)
	heights[active] += grow
	extra -= grow
	for extra > 0 {
		for index := 0; index < panelCount && extra > 0; index++ {
			heights[index]++
			extra--
		}
	}
	return heights
}

// atWidth liefert eine Kopie für Innenansichten, die auf eine Breite rechnen.
func (m *Model) atWidth(width int) *Model {
	copy := *m
	copy.width = width
	return &copy
}

// box zeichnet einen Rahmen mit Titel in der oberen Kante und exakt
// width×height Zeichen. active färbt Rahmen und Titel.
func (m *Model) box(title string, width, height int, active bool, lines []string) string {
	if width < 3 || height < 1 {
		return ""
	}
	inner := width - 2
	borderStyle := m.theme.Style(m.theme.Border)
	titleStyle := m.theme.Dim()
	if active {
		borderStyle = m.theme.Style(m.theme.Success)
		titleStyle = m.theme.Good().Bold(true)
	}
	title = titleStyle.Render(title)
	title = ansi.Truncate(title, maxInt(0, width-6), "…")
	titleWidth := ansi.StringWidth(title)
	fill := width - titleWidth - 5
	if fill < 0 {
		fill = 0
	}
	top := borderStyle.Render("╭─ ") + title + borderStyle.Render(" "+strings.Repeat("─", fill)+"╮")
	out := make([]string, 0, height)
	out = append(out, top)
	innerHeight := height - 2
	for row := 0; row < innerHeight; row++ {
		text := ""
		if row < len(lines) {
			text = lines[row]
		}
		text = ansi.Truncate(text, inner, "…")
		body := text + strings.Repeat(" ", maxInt(0, inner-ansi.StringWidth(text)))
		out = append(out, borderStyle.Render("│")+body+borderStyle.Render("│"))
	}
	if height >= 2 {
		out = append(out, borderStyle.Render("╰"+strings.Repeat("─", inner)+"╯"))
	}
	return strings.Join(out[:height], "\n")
}

// centerPopup legt ein Popup mittig über den vorhandenen Bildschirm.
func (m *Model) centerPopup(base, popup string, width, height int) string {
	baseLines := strings.Split(base, "\n")
	popupLines := strings.Split(popup, "\n")
	if len(popupLines) == 0 {
		return base
	}
	popupWidth := 0
	for _, line := range popupLines {
		popupWidth = maxInt(popupWidth, ansi.StringWidth(line))
	}
	top := maxInt(0, (height-len(popupLines))/2)
	left := maxInt(0, (width-popupWidth)/2)
	for index, line := range popupLines {
		row := top + index
		if row < 0 || row >= len(baseLines) {
			continue
		}
		baseLines[row] = strings.Repeat(" ", left) + line
	}
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}
	return strings.Join(baseLines[:height], "\n")
}

// popupFrame baut eine mittige Box fester Größe aus Innenzeilen.
func (m *Model) popupFrame(title string, width, height int, lines []string) string {
	width = clampInt(width, 12, maxInt(12, m.width-2))
	height = clampInt(height, 3, maxInt(3, m.bodyHeight()))
	return m.box(title, width, height, true, lines)
}

// dialogSize liefert die Maße eines mittigen Dialogs.
func (m *Model) dialogSize(maxWidth, maxHeight int) (int, int) {
	width := minInt(maxWidth, maxInt(20, m.width-6))
	height := minInt(maxHeight, maxInt(5, m.bodyHeight()-2))
	return width, height
}

// --- Bildschirm ------------------------------------------------------------

// headerLine zeigt Marke, Lage und Revision.
func (m *Model) headerLine() string {
	parts := []string{m.theme.Accented().Bold(true).Render("heddle")}
	tickets := len(m.snapshot.Index.Tickets)
	if tickets > 0 {
		parts = append(parts, m.theme.Dim().Render("·")+" "+
			m.theme.Base().Render(fmt.Sprintf("%d Tickets", tickets)))
	}
	counts := map[string]int{}
	for _, ticket := range m.snapshot.Index.Tickets {
		counts[ticket.Status]++
	}
	if counts["review"] > 0 {
		parts = append(parts, m.theme.StatusStyle("review").Render("◆ "+
			fmt.Sprintf("%d Prüfung", counts["review"])))
	}
	if counts["doing"] > 0 {
		parts = append(parts, m.theme.StatusStyle("doing").Render("◐ "+
			fmt.Sprintf("%d Arbeit", counts["doing"])))
	}
	left := strings.Join(parts, " ")
	if m.filter.Active() {
		left += m.theme.Dim().Render("  Filter ") + m.theme.Base().Render(m.filter.Summary())
	}

	right := m.theme.Dim().Render("rev " + itoa(int(m.rev)))
	if m.loading || m.revPolling {
		right = m.theme.Dim().Render("↻ ") + right
	}
	if m.snapshot.Index.Paused {
		right = m.theme.Warn().Render("pausiert") + m.theme.Dim().Render(" · ") + right
	}
	if m.revErr != nil {
		right = m.theme.Bad().Render("!") + " " + right
	}
	left = ansi.Truncate(left, maxInt(8, m.width-ansi.StringWidth(right)-2), "…")
	gap := maxInt(1, m.width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return left + strings.Repeat(" ", gap) + right
}

// footerView zeigt Aktion, Meldung oder die Tastenhinweise der Lage.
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
	if m.loadErr != nil {
		return m.theme.Bad().Render(truncate(
			"Laden fehlgeschlagen: "+m.loadErr.Error()+" · r neu laden", m.width))
	}
	if m.revErr != nil {
		return m.theme.Dim().Render("Ablage nicht erreichbar · r neu laden")
	}
	hints := m.footerHints()
	right := "? Hilfe"
	left := ansi.Truncate(hints, maxInt(8, m.width-ansi.StringWidth(right)-1), "…")
	gap := maxInt(1, m.width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return m.theme.Dim().Render(left) + strings.Repeat(" ", gap) +
		m.theme.Accented().Render(right)
}

func (m *Model) footerHints() string {
	if m.boardOpen {
		return "h/l: Spalte | j/k: Ticket | enter: öffnen | /: Suche | b: zurück | @: Log"
	}
	if m.panel == panelAutopilot {
		if m.autopilot != nil && m.autopilot.start != nil {
			return "tab: Feld | h/l: Repo | enter: starten | esc: abbrechen"
		}
		return "S: starten · E: stoppen · u: fortsetzen · r: neu laden | 1–5: Panel | @: Log"
	}
	if m.mainFocused {
		switch m.mainTab {
		case tabHistory:
			return "[ ]: Reiter | c: kommentieren | j/k: blättern | esc: Seitenleiste"
		case tabChanges:
			return "[ ]: Reiter | x: Diff-Betrachter | A: abnehmen | j/k: blättern | esc: zurück"
		case tabDiff:
			return "[ ]: Reiter | x: Dateien | j/k: blättern | esc: Seitenleiste"
		default:
			return "j/k: blättern | [ ]: Reiter | c: kommentieren | s: Status | v: prüfen | A: abnehmen | x: Diff | esc: zurück"
		}
	}
	switch m.panel {
	case panelStatus:
		return "1–5: Panel | enter: Hauptfenster | f: Filter | /: Suche | b: Board | : Palette"
	case panelAgents:
		return "j/k: Agent | enter: Hauptfenster | /: Suche | b: Board | @: Log | : Palette"
	case panelTickets:
		return "enter: öffnen | c: kommentieren | v: prüfen | s: Status | a: zuweisen | x: Diff | /: Suche | b: Board"
	default:
		return "enter: öffnen | c: kommentieren | v: prüfen | s: Status | a: zuweisen | x: Diff | /: Suche | b: Board"
	}
}

// shell baut Seitenleiste und Hauptfenster für die verfügbare Höhe.
func (m *Model) shell(height int) string {
	if m.portrait() {
		return m.portraitShell(height)
	}
	sidebarWidth := m.sidebarWidth()
	mainWidth := m.width - sidebarWidth - 1
	if mainWidth < 16 {
		return m.portraitShell(height)
	}
	sidebar := m.sidebarView(sidebarWidth, height)
	main := m.mainView(mainWidth, height)
	rows := make([]string, 0, height)
	left := strings.Split(sidebar, "\n")
	right := strings.Split(main, "\n")
	for index := 0; index < height; index++ {
		leftLine, rightLine := "", ""
		if index < len(left) {
			leftLine = left[index]
		}
		if index < len(right) {
			rightLine = right[index]
		}
		rows = append(rows, padRightStyled(leftLine, sidebarWidth)+" "+rightLine)
	}
	return strings.Join(rows, "\n")
}

// portraitShell stapelt Leiste und Hauptfenster untereinander.
func (m *Model) portraitShell(height int) string {
	selector := m.panelSelectorLine(m.width)
	sideHeight := minInt(maxInt(6, height/3), maxInt(6, height-5))
	if sideHeight > height-3 {
		sideHeight = maxInt(3, height-3)
	}
	mainHeight := maxInt(3, height-sideHeight-1)
	side := m.sidebarPanelView(m.panel, m.width, sideHeight, true)
	main := m.mainView(m.width, mainHeight)
	return strings.Join([]string{selector, side, main}, "\n")
}

// panelSelectorLine zeigt im Porträt die Panels als Reiter.
func (m *Model) panelSelectorLine(width int) string {
	parts := make([]string, 0, panelCount)
	for index := 0; index < panelCount; index++ {
		panel := panelKind(index)
		label := fmt.Sprintf("%d %s", panel.number(), panel.label())
		if panel == m.panel {
			parts = append(parts, m.theme.Good().Bold(true).Render("»"+label))
		} else {
			parts = append(parts, m.theme.Dim().Render(label))
		}
	}
	return ansi.Truncate(strings.Join(parts, " "), width, "…")
}

// sidebarView stapelt alle Leisten oder zeigt bei knapper Höhe nur die aktive.
func (m *Model) sidebarView(width, height int) string {
	if height < 20 {
		return m.sidebarPanelView(m.panel, width, height, true)
	}
	heights := m.sidebarHeights(height)
	parts := make([]string, 0, panelCount)
	for index := 0; index < panelCount; index++ {
		panel := panelKind(index)
		parts = append(parts, m.sidebarPanelView(panel, width, heights[index], panel == m.panel))
	}
	return strings.Join(parts, "\n")
}

// sidebarPanelView zeichnet eine Leiste samt Inhalt.
func (m *Model) sidebarPanelView(panel panelKind, width, height int, active bool) string {
	title := fmt.Sprintf("[%d] %s", panel.number(), panel.label())
	innerWidth, innerHeight := width-2, height-2
	var lines []string
	switch panel {
	case panelStatus:
		lines = m.statusPanelLines(innerWidth)
	case panelInbox:
		lines = m.inboxPanelLines(innerWidth, innerHeight)
	case panelTickets:
		lines = m.ticketsPanelLines(innerWidth, innerHeight)
	case panelAgents:
		lines = m.agentsPanelLines(innerWidth, innerHeight)
	case panelAutopilot:
		lines = m.autopilotPanelLines(innerWidth)
	}
	return m.box(title, width, height, active, lines)
}

// windowSelected wählt den Ausschnitt so, dass die gewählte Zeile sichtbar ist.
func windowSelected(lines []string, selected, height int) []string {
	if height <= 0 || len(lines) == 0 {
		return nil
	}
	selected = clampInt(selected, 0, len(lines)-1)
	top := 0
	if selected >= height {
		top = selected - height + 1
	}
	end := minInt(len(lines), top+height)
	return lines[top:end]
}
