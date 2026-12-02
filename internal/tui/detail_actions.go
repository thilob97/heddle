// Aktionen und Overlays des Ticketdetails: Status, Zuweisen, Prüfen,
// Beauftragen, Wecken, Abnehmen, Zurückweisen, Verwerfen, Vorschläge,
// Anhänge, Prüflauf und der Diff-Betrachter. Geschrieben wird ausschließlich
// über self-exec-Aktionen; die Overlays sammeln nur Eingaben.
package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// overlayKind benennt die Art des Detail-Overlays.
type overlayKind int

const (
	overlayStatus overlayKind = iota
	overlayAssign
	overlayDispatch
	overlayWakeAgent
	overlayWakeText
	overlayAccept
	overlayReject
	overlayDrop
	overlayConfirm
	overlayDiffList
	overlayDiffFile
	overlayAttachments
	overlayProposals
	overlayChecks
)

// overlayOption ist eine Zeile in einer Auswahlliste.
type overlayOption struct {
	label string
	value string
}

// detailOverlay ist eine modale Eingabe über dem Ticketdetail.
type detailOverlay struct {
	kind     overlayKind
	title    string
	subtitle string

	cursor  int
	scroll  int
	options []overlayOption

	input    textinput.Model
	hasInput bool

	pending   Action
	confirm   string
	prOnly    bool
	path      string
	text      string
	loading   bool
	err       error
	wakeAgent string
}

// inputActive meldet, ob das Overlay eine Texteingabe besitzt.
func (o *detailOverlay) inputActive() bool {
	if o == nil {
		return false
	}
	switch o.kind {
	case overlayAssign, overlayWakeText, overlayReject, overlayDrop:
		return true
	}
	return false
}

// handleDetailActionKey verteilt die Detailtasten und meldet, ob sie gehört
// wurden. Die Navigation (j/k, g/G, pgup/pgdn) bleibt in model.go.
func (m *Model) handleDetailActionKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.detail == nil {
		return nil, false
	}
	switch {
	case key.Matches(msg, m.keys.DetailStatus):
		m.openStatusOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailAssign):
		m.openAssignOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailReject):
		m.openRejectOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailVerify):
		cmd := m.startAction(VerifyAction(m.detail.ID))
		return cmd, true
	case key.Matches(msg, m.keys.DetailDispatch):
		m.openDispatchOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailWake):
		m.openWakeOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailAccept):
		m.openAcceptOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailDrop):
		m.openDropOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailDiff):
		m.openDiffOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailAttach):
		m.openAttachmentOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailProposals):
		m.openProposalOverlay()
		return nil, true
	case key.Matches(msg, m.keys.DetailChecks):
		m.openChecksOverlay()
		return nil, true
	}
	return nil, false
}

// --- Overlays öffnen -------------------------------------------------------

func (m *Model) openStatusOverlay() {
	current := ""
	if m.detail.Ticket != nil {
		current = m.detail.Ticket.Status
	}
	options := []overlayOption{}
	for _, status := range StatusOrder {
		if status == current {
			continue
		}
		options = append(options, overlayOption{label: StatusLabel(status) + "  " + status, value: status})
	}
	if len(options) == 0 {
		m.setToast("Kein anderer Status übrig", false)
		return
	}
	m.overlay = &detailOverlay{
		kind: overlayStatus, title: "Status setzen",
		subtitle: "j/k wählen · enter setzen · esc zurück",
		options:  options,
	}
}

func (m *Model) openAssignOverlay() {
	value := ""
	if m.detail.Ticket != nil {
		value = m.detail.Ticket.Assignee
	}
	m.overlay = &detailOverlay{
		kind: overlayAssign, title: "Zuweisen",
		subtitle: "Name eingeben · enter zuweisen · esc zurück",
		input:    m.newOverlayInput("Agent oder Mensch", value),
		hasInput: true,
	}
}

func (m *Model) openRejectOverlay() {
	m.overlay = &detailOverlay{
		kind: overlayReject, title: "Zurückweisen",
		subtitle: "Feedback eingeben · enter zurückweisen · esc zurück",
		input:    m.newOverlayInput("Was muss anders werden?", ""),
		hasInput: true,
	}
}

func (m *Model) openDispatchOverlay() {
	options := []overlayOption{{label: "automatisch (Roster)", value: ""}}
	for _, name := range m.rosterNames() {
		options = append(options, overlayOption{label: name, value: name})
	}
	m.overlay = &detailOverlay{
		kind: overlayDispatch, title: "Beauftragen",
		subtitle: "j/k wählen · enter weiter · esc zurück",
		options:  options,
	}
}

func (m *Model) openWakeOverlay() {
	names := m.rosterNames()
	if m.detail.Ticket != nil {
		assignee := strings.TrimSpace(m.detail.Ticket.Assignee)
		if assignee != "" {
			found := false
			for _, name := range names {
				if name == assignee {
					found = true
					break
				}
			}
			if !found {
				names = append([]string{assignee}, names...)
			}
		}
	}
	if len(names) == 0 {
		m.setToast("Kein Agent im Roster", true)
		return
	}
	options := make([]overlayOption, 0, len(names))
	for _, name := range names {
		options = append(options, overlayOption{label: name, value: name})
	}
	m.overlay = &detailOverlay{
		kind: overlayWakeAgent, title: "Wecken",
		subtitle: "j/k wählen · enter weiter · esc zurück",
		options:  options,
	}
}

func (m *Model) openAcceptOverlay() {
	seen, total, open := m.changeGate()
	note := "Änderungen " + strconv.Itoa(seen) + "/" + strconv.Itoa(total) + " angesehen"
	if total == 0 {
		note = "keine Änderungen im Diff"
	}
	if !open {
		note += " · erst x ansehen"
	}
	m.overlay = &detailOverlay{
		kind: overlayAccept, title: "Abnehmen",
		subtitle: "enter bestätigen · p nur PR · esc zurück",
		confirm:  note,
	}
}

func (m *Model) openDropOverlay() {
	m.overlay = &detailOverlay{
		kind: overlayDrop, title: "Verwerfen",
		subtitle: "Grund eingeben · enter weiter · esc zurück",
		input:    m.newOverlayInput("Grund", ""),
		hasInput: true,
	}
}

func (m *Model) openDiffOverlay() {
	if m.detail.ExtrasLoading && m.detail.Extras == nil {
		m.setToast("Änderungen laden noch", false)
		return
	}
	extras := m.detail.Extras
	if extras == nil {
		m.setToast("Keine Änderungsdaten", true)
		return
	}
	if extras.DiffErr != nil {
		m.setToast(extras.DiffErr.Error(), true)
		return
	}
	if extras.Diff == nil || len(extras.Diff.Files) == 0 {
		m.setToast("Keine Änderungen", false)
		return
	}
	options := make([]overlayOption, 0, len(extras.Diff.Files))
	for _, file := range extras.Diff.Files {
		label := "+" + strconv.Itoa(file.Added) + " -" + strconv.Itoa(file.Deleted) + " " + file.Path
		if file.Binary {
			label = "binär " + file.Path
		}
		if m.detail.Viewed[file.Path] {
			label = "✓ " + label
		}
		options = append(options, overlayOption{label: label, value: file.Path})
	}
	m.overlay = &detailOverlay{
		kind: overlayDiffList, title: "Änderungen",
		subtitle: "j/k wählen · enter Diff ansehen · esc zurück",
		options:  options,
	}
}

func (m *Model) openAttachmentOverlay() {
	options := []overlayOption{}
	if m.detail.Extras != nil {
		for _, item := range m.detail.Extras.Attachments {
			label := item.Name
			if !item.Exists {
				label += "  (fehlt)"
			}
			label += "  " + shortPathOrEmpty(item.Path)
			options = append(options, overlayOption{label: label, value: item.Path})
		}
	}
	if len(options) == 0 && m.detail.Ticket != nil {
		for _, item := range m.detail.Ticket.Attachments {
			options = append(options, overlayOption{
				label: item.Name + "  " + shortPathOrEmpty(item.Path), value: item.Path,
			})
		}
	}
	if len(options) == 0 {
		m.setToast("Keine Anhänge", false)
		return
	}
	m.overlay = &detailOverlay{
		kind: overlayAttachments, title: "Anhänge",
		subtitle: "j/k wählen · enter öffnen · esc zurück",
		options:  options,
	}
}

func (m *Model) openProposalOverlay() {
	ticket := m.detail.Ticket
	if ticket == nil {
		m.setToast("Ticket lädt noch", false)
		return
	}
	options := []overlayOption{}
	for _, proposal := range ticket.DecisionProposals {
		options = append(options, overlayOption{
			label: proposalLabel("Entscheidung", proposal), value: "decision:" + proposal.ID,
		})
	}
	for _, proposal := range ticket.LessonProposals {
		options = append(options, overlayOption{
			label: proposalLabel("Lehre", proposal), value: "lesson:" + proposal.ID,
		})
	}
	if len(options) == 0 {
		m.setToast("Keine offenen Vorschläge", false)
		return
	}
	m.overlay = &detailOverlay{
		kind: overlayProposals, title: "Vorschläge",
		subtitle: "j/k wählen · enter bestätigen · x verwerfen · esc zurück",
		options:  options,
	}
}

func (m *Model) openChecksOverlay() {
	ticket := m.detail.Ticket
	if ticket == nil || (ticket.Checks == nil && ticket.Verdict == nil) {
		m.setToast("Kein Prüflauf erfasst", false)
		return
	}
	lines := []string{}
	if checks := ticket.Checks; checks != nil {
		lines = append(lines, "Prüflauf "+checks.State+"   Lauf "+
			strconv.FormatInt(checks.RunID, 10)+"   "+timeText(checks.At))
		if strings.TrimSpace(checks.Head) != "" {
			lines = append(lines, "", "Kopf", "")
			lines = append(lines, strings.Split(checks.Head, "\n")...)
		}
		if strings.TrimSpace(checks.Tail) != "" {
			lines = append(lines, "", "Ende", "")
			lines = append(lines, strings.Split(checks.Tail, "\n")...)
		}
		if strings.TrimSpace(checks.Head) == "" && strings.TrimSpace(checks.Tail) == "" {
			lines = append(lines, "", "Keine Ausgabe gespeichert.")
		}
	}
	if verdict := ticket.Verdict; verdict != nil {
		lines = append(lines, "", "Urteil "+verdict.State)
		if verdict.By != "" {
			lines = append(lines, "von "+verdict.By)
		}
		if verdict.Summary != "" {
			lines = append(lines, verdict.Summary)
		}
	}
	m.overlay = &detailOverlay{
		kind: overlayChecks, title: "Prüflauf",
		subtitle: "j/k blättern · g/G Anfang/Ende · esc zurück",
		text:     strings.Join(lines, "\n"),
	}
}

func proposalLabel(kind string, proposal Proposal) string {
	label := kind + " " + proposal.ID
	if proposal.By != "" {
		label += " von " + proposal.By
	}
	if text := strings.TrimSpace(proposal.Text); text != "" {
		label += " · " + oneLine(text)
	}
	return label
}

func (m *Model) newOverlayInput(placeholder, value string) textinput.Model {
	input := textinput.New()
	input.Placeholder = placeholder
	input.Prompt = "› "
	input.CharLimit = 4000
	input.Width = maxInt(20, m.width-10)
	if value != "" {
		input.SetValue(value)
	}
	input.Focus()
	return input
}

func (m *Model) rosterNames() []string {
	seen := map[string]bool{}
	names := []string{}
	for _, agent := range m.snapshot.Index.Roster {
		name := strings.TrimSpace(agent.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// startConfirm öffnet die Bestätigung einer Aktion.
func (m *Model) startConfirm(action Action, title, detail string) {
	m.overlay = &detailOverlay{
		kind: overlayConfirm, title: title,
		subtitle: "enter ausführen · esc abbrechen",
		pending:  action, confirm: detail,
	}
}

// --- Overlay-Tastatur ------------------------------------------------------

func (m *Model) updateDetailOverlay(msg tea.KeyMsg) tea.Cmd {
	overlay := m.overlay
	if overlay == nil {
		return nil
	}
	if overlay.hasInput {
		switch msg.String() {
		case "esc", "ctrl+c":
			m.overlay = nil
			return nil
		case "enter":
			return m.submitOverlayInput()
		}
		var cmd tea.Cmd
		overlay.input, cmd = overlay.input.Update(msg)
		return cmd
	}

	switch msg.String() {
	case "esc", "ctrl+c":
		if overlay.kind == overlayDiffFile {
			m.overlay = nil
			m.openDiffOverlay()
			return nil
		}
		m.overlay = nil
		return nil
	case "p":
		if overlay.kind == overlayAccept {
			overlay.prOnly = !overlay.prOnly
			return nil
		}
	}
	if overlay.kind == overlayProposals && msg.String() == "x" {
		return m.rejectProposal()
	}

	switch {
	case key.Matches(msg, m.keys.Down), msg.String() == "j":
		if overlay.kind == overlayDiffFile || overlay.kind == overlayChecks {
			overlay.scroll++
			return nil
		}
		if overlay.cursor < len(overlay.options)-1 {
			overlay.cursor++
		}
	case key.Matches(msg, m.keys.Up), msg.String() == "k":
		if overlay.kind == overlayDiffFile || overlay.kind == overlayChecks {
			if overlay.scroll > 0 {
				overlay.scroll--
			}
			return nil
		}
		if overlay.cursor > 0 {
			overlay.cursor--
		}
	case key.Matches(msg, m.keys.Top):
		if overlay.kind == overlayDiffFile || overlay.kind == overlayChecks {
			overlay.scroll = 0
		} else {
			overlay.cursor = 0
		}
	case key.Matches(msg, m.keys.Bottom):
		if overlay.kind == overlayDiffFile || overlay.kind == overlayChecks {
			overlay.scroll = maxInt(0, len(strings.Split(overlay.text, "\n"))-1)
		} else if len(overlay.options) > 0 {
			overlay.cursor = len(overlay.options) - 1
		}
	case key.Matches(msg, m.keys.PageDown):
		overlay.scroll += m.bodyHeight()
	case key.Matches(msg, m.keys.PageUp):
		overlay.scroll -= m.bodyHeight()
		if overlay.scroll < 0 {
			overlay.scroll = 0
		}
	case key.Matches(msg, m.keys.Open), msg.String() == "enter":
		return m.activateOverlay()
	}
	return nil
}

func (m *Model) activateOverlay() tea.Cmd {
	overlay := m.overlay
	if overlay == nil {
		return nil
	}
	option, ok := overlay.selected()
	if !ok && overlay.kind != overlayAccept && overlay.kind != overlayConfirm {
		return nil
	}
	switch overlay.kind {
	case overlayStatus:
		m.overlay = nil
		return m.startAction(StatusAction(m.detail.ID, option.value))
	case overlayDispatch:
		m.overlay = nil
		label := "Beauftragen"
		detail := "Branch und Worktree anlegen, Agent starten?"
		if option.value == "" {
			detail = "Agent aus dem Roster wählen?"
		}
		m.startConfirm(DispatchAction(m.detail.ID, option.value), label, detail)
		return nil
	case overlayWakeAgent:
		m.overlay = &detailOverlay{
			kind: overlayWakeText, title: "Wecken · " + option.value,
			subtitle: "Text optional · enter wecken · esc zurück",
			input:    m.newOverlayInput("Wecktext", ""),
			hasInput: true, wakeAgent: option.value,
		}
		return nil
	case overlayAccept:
		if m.detail.ExtrasLoading && m.detail.Extras == nil {
			m.setToast("Änderungen laden noch", false)
			return nil
		}
		seen, total, open := m.changeGate()
		if !open {
			m.setToast("Erst alle Änderungen ansehen ("+strconv.Itoa(seen)+"/"+
				strconv.Itoa(total)+"); x öffnet den Diff", true)
			return nil
		}
		m.overlay = nil
		return m.startAction(AcceptActionWithPR(m.detail.ID, overlay.prOnly))
	case overlayConfirm:
		if overlay.pending.Label == "" {
			m.overlay = nil
			return nil
		}
		action := overlay.pending
		m.overlay = nil
		return m.startAction(action)
	case overlayDiffList:
		overlay.kind = overlayDiffFile
		overlay.title = "Änderungen · " + option.value
		overlay.subtitle = "j/k blättert · esc zurück"
		overlay.path = option.value
		overlay.text = ""
		overlay.err = nil
		overlay.loading = true
		overlay.scroll = 0
		return m.loadDiffFileCmd(option.value)
	case overlayAttachments:
		m.overlay = nil
		path := m.resolveAttachmentPath(option.value)
		return openPathCmd(path)
	case overlayProposals:
		kind, id, _ := strings.Cut(option.value, ":")
		m.overlay = nil
		if kind == "decision" {
			return m.startAction(DecideAction("confirm", m.detail.ID, id))
		}
		return m.startAction(LessonAction("confirm", m.detail.ID, id))
	}
	return nil
}

func (m *Model) submitOverlayInput() tea.Cmd {
	overlay := m.overlay
	if overlay == nil {
		return nil
	}
	text := strings.TrimSpace(overlay.input.Value())
	switch overlay.kind {
	case overlayAssign:
		if text == "" {
			m.setToast("Name fehlt", true)
			return nil
		}
		m.overlay = nil
		return m.startAction(AssignAction(m.detail.ID, text))
	case overlayWakeText:
		agent := overlay.wakeAgent
		m.overlay = nil
		return m.startAction(WakeAction(m.detail.ID, agent, text))
	case overlayReject:
		if text == "" {
			m.setToast("Feedback fehlt", true)
			return nil
		}
		m.overlay = nil
		return m.startAction(RejectAction(m.detail.ID, text))
	case overlayDrop:
		if text == "" {
			m.setToast("Grund fehlt", true)
			return nil
		}
		m.overlay = nil
		m.startConfirm(DropAction(m.detail.ID, text), "Verwerfen",
			"Ticket "+m.detail.ID+" verwerfen? Grund: "+text)
		return nil
	}
	return nil
}

func (m *Model) rejectProposal() tea.Cmd {
	overlay := m.overlay
	if overlay == nil {
		return nil
	}
	option, ok := overlay.selected()
	if !ok {
		return nil
	}
	kind, id, _ := strings.Cut(option.value, ":")
	m.overlay = nil
	if kind == "decision" {
		return m.startAction(DecideAction("reject", m.detail.ID, id))
	}
	return m.startAction(LessonAction("discard", m.detail.ID, id))
}

func (o *detailOverlay) selected() (overlayOption, bool) {
	if o == nil || o.cursor < 0 || o.cursor >= len(o.options) {
		return overlayOption{}, false
	}
	return o.options[o.cursor], true
}

// --- Overlay-Zeichnung -----------------------------------------------------

func (m *Model) overlayView(height int) string {
	overlay := m.overlay
	if overlay == nil {
		return m.detailView(height)
	}
	lines := []string{m.theme.Accented().Bold(true).Render(overlay.title)}
	if overlay.subtitle != "" {
		lines = append(lines, m.theme.Dim().Render(overlay.subtitle))
	}
	lines = append(lines, "")

	switch overlay.kind {
	case overlayAccept:
		lines = append(lines, m.acceptOverlayLines(overlay)...)
	case overlayConfirm:
		lines = append(lines, m.confirmOverlayLines(overlay)...)
	case overlayDiffFile, overlayChecks:
		lines = append(lines, m.scrollOverlayLines(overlay, height-len(lines))...)
	default:
		if overlay.hasInput {
			lines = append(lines, overlay.input.View())
		} else {
			lines = append(lines, m.optionOverlayLines(overlay, height-len(lines))...)
		}
	}
	for index := range lines {
		lines[index] = clipStyled(lines[index], m.width)
	}
	return frame(strings.Join(lines, "\n"), height)
}

// clipStyled kürzt mit ANSI-Bewusstsein auf die Anzeigebreite.
func clipStyled(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(text, width, "…")
}

func (m *Model) acceptOverlayLines(overlay *detailOverlay) []string {
	seen, total, open := m.changeGate()
	note := overlay.confirm
	if note == "" {
		note = "Änderungen " + strconv.Itoa(seen) + "/" + strconv.Itoa(total) + " angesehen"
	}
	style := m.theme.Good()
	if !open {
		style = m.theme.Warn()
	}
	mode := "lokal mergen"
	if overlay.prOnly {
		mode = "nur PR (--pr-only)"
	}
	return []string{
		m.theme.Base().Render("Ticket " + m.detail.ID + " abnehmen?"),
		m.theme.Dim().Render("Modus: ") + m.theme.Base().Render(mode) +
			m.theme.Dim().Render("   (p wechselt)"),
		style.Render(note),
		"",
		m.theme.Dim().Render("enter bestätigt · esc bricht ab"),
	}
}

func (m *Model) confirmOverlayLines(overlay *detailOverlay) []string {
	lines := []string{m.theme.Base().Render(overlay.pending.Label)}
	if overlay.confirm != "" {
		for _, wrapped := range wordWrap(overlay.confirm, m.width-4, 0) {
			lines = append(lines, m.theme.Dim().Render(wrapped))
		}
	}
	return append(lines, "", m.theme.Dim().Render("enter ausführen · esc abbrechen"))
}

func (m *Model) optionOverlayLines(overlay *detailOverlay, height int) []string {
	if len(overlay.options) == 0 {
		return []string{m.theme.Dim().Render("  Nichts zur Auswahl.")}
	}
	visible := maxInt(1, height)
	top := 0
	if overlay.cursor >= visible {
		top = overlay.cursor - visible + 1
	}
	lines := []string{}
	for index, option := range overlay.options[top:] {
		if len(lines) >= visible {
			break
		}
		selected := top+index == overlay.cursor
		line := gutter(selected) + m.theme.Base().Bold(selected).
			Render(truncate(option.label, m.width-2))
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) scrollOverlayLines(overlay *detailOverlay, height int) []string {
	if overlay.loading {
		return []string{m.theme.Dim().Render("  " + m.spinner.View() + " Diff laden …")}
	}
	if overlay.err != nil {
		return []string{m.theme.Bad().Render("  " + overlay.err.Error())}
	}
	if strings.TrimSpace(overlay.text) == "" {
		return []string{m.theme.Dim().Render("  (leer)")}
	}
	lines := strings.Split(overlay.text, "\n")
	visible := maxInt(1, height-1)
	maximum := maxInt(0, len(lines)-visible)
	start := clampInt(overlay.scroll, 0, maximum)
	end := start + visible
	if end > len(lines) {
		end = len(lines)
	}
	out := make([]string, 0, visible+1)
	for index := start; index < end; index++ {
		if overlay.kind == overlayChecks {
			line := strings.ReplaceAll(lines[index], "\t", "    ")
			out = append(out, m.theme.Base().Render(clipWidth(line, m.width)))
			continue
		}
		out = append(out, m.diffLine(lines[index]))
	}
	if overlay.kind == overlayDiffFile {
		out = append(out, m.theme.Dim().Render(
			"  "+strconv.Itoa(start+1)+"–"+strconv.Itoa(end)+" von "+
				strconv.Itoa(len(lines))+" · esc zurück"))
	}
	return out
}

// diffLine färbt eine Zeile eines vereinheitlichten Diffs.
func (m *Model) diffLine(line string) string {
	line = strings.ReplaceAll(line, "\t", "    ")
	clipped := clipWidth(line, m.width)
	switch {
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		return m.theme.Accented().Bold(true).Render(clipped)
	case strings.HasPrefix(line, "@@"):
		return m.theme.Accented().Render(clipped)
	case strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "):
		return m.theme.Dim().Render(clipped)
	case strings.HasPrefix(line, "+"):
		return m.theme.Good().Render(clipped)
	case strings.HasPrefix(line, "-"):
		return m.theme.Bad().Render(clipped)
	}
	return m.theme.Base().Render(clipped)
}

// clipWidth kürzt ohne Leerzeichen zusammenzufassen.
func clipWidth(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if runewidth.StringWidth(text) <= width {
		return text
	}
	return runewidth.Truncate(text, width, "…")
}
