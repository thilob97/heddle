// Zeilenaufbau des Ticketdetails: Kopf, Liegezeiten, Blocker, Prüflauf,
// Vorschläge, Text, Verlauf, Sitzungen mit Subagentenbaum, Anhänge und
// Änderungen. Reine Lesefunktionen; geschrieben wird nur über Aktionen.
package tui

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/thilob97/heddle/internal/subagents"
)

// fullDetailLines baut alle Abschnitte eines geladenen Tickets.
func (m *Model) fullDetailLines(ticket *TicketDetail) []string {
	lines := make([]string, 0, 128)

	title := ticket.ID + "  " + ticket.Title
	lines = append(lines, m.theme.Strong().Render(truncate(title, m.width)))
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
		lines = append(lines, strings.Split(renderMarkdownThemed(ticket.Body, m.width-2, m.theme), "\n")...)
	}

	lines = append(lines, m.historySection(ticket)...)
	lines = append(lines, m.sessionsSection(ticket)...)
	if section := m.attachmentsSection(ticket); len(section) > 0 {
		lines = append(lines, section...)
	}
	lines = append(lines, m.changesSection(ticket)...)
	for index := range lines {
		lines[index] = ansi.Truncate(lines[index], maxInt(1, m.width), "…")
	}
	return lines
}

func (m *Model) sectionTitle(text string) string {
	return m.theme.Accented().Bold(true).Render(text)
}

func (m *Model) headerStatusLine(ticket *TicketDetail) string {
	status := m.theme.StatusStyle(ticket.Status).Bold(true).
		Render("● " + StatusLabel(ticket.Status))
	person := "—"
	if strings.TrimSpace(ticket.Assignee) != "" {
		person = m.theme.AgentStyle(&m.snapshot.Index, ticket.Assignee).Render(ticket.Assignee)
	}
	return status + m.theme.Dim().Render("   Zuständig ") + person
}

func (m *Model) headerOrgLine(ticket *TicketDetail) string {
	entry, hasEntry := m.ticketEntry(ticket.ID)
	team, fabric := "—", "—"
	if hasEntry {
		if entry.Team != "" {
			team = entry.Team
		}
		if entry.Fabric != "" {
			fabric = entry.Fabric
		}
	}
	line := m.theme.Dim().Render("Team ") + m.theme.Base().Render(team)
	line += m.theme.Dim().Render("   Fabric ") + m.theme.Base().Render(fabric)
	if cost := m.headerCostLine(ticket); cost != "" {
		line += m.theme.Dim().Render("   ") + cost
	}
	return line
}

func (m *Model) headerMetaLine(ticket *TicketDetail) string {
	repo := "—"
	if ticket.Repo != "" {
		repo = shortPath(ticket.Repo)
	}
	line := m.theme.Dim().Render("Repo ") + m.theme.Base().Render(repo)
	line += m.theme.Dim().Render("   Branch ") + m.theme.Base().Render(dash(ticket.Branch))
	line += m.theme.Dim().Render("   Basis ") + m.theme.Base().Render(dash(ticket.Base))
	return line
}

func (m *Model) headerWorktreeLine(ticket *TicketDetail) string {
	return m.theme.Dim().Render("Worktree ") +
		m.theme.Base().Render(dash(shortPathOrEmpty(ticket.Worktree)))
}

func (m *Model) headerPathLine(ticket *TicketDetail) string {
	createdBy := dash(ticket.CreatedBy)
	line := m.theme.Dim().Render("Angelegt ") + m.theme.Base().Render(timeText(ticket.CreatedAt)) +
		m.theme.Dim().Render(" von ") + m.theme.Base().Render(createdBy) +
		m.theme.Dim().Render("   Stand ") + m.theme.Base().Render(timeText(ticket.UpdatedAt))
	return line
}

func (m *Model) headerCostLine(ticket *TicketDetail) string {
	parts := []string{}
	if ticket.MaxCost != nil {
		parts = append(parts, "max "+formatCost(*ticket.MaxCost))
	}
	entry, ok := m.ticketEntry(ticket.ID)
	if ok && entry.Cost != nil {
		parts = append(parts, "bisher "+formatCost(entry.Cost.Total))
	}
	if ticket.PR != nil && ticket.PR.URL != "" {
		parts = append(parts, "PR "+ticket.PR.State)
	}
	if len(parts) == 0 {
		return ""
	}
	return m.theme.Dim().Render(strings.Join(parts, "   "))
}

func (m *Model) waitsSection(ticket *TicketDetail) []string {
	waits := ticket.Waits
	if waits == nil {
		if entry, ok := m.ticketEntry(ticket.ID); ok {
			waits = entry.Waits
		}
	}
	if waits == nil {
		return nil
	}
	lines := []string{"", m.sectionTitle("Liegezeiten") + m.theme.Dim().Render(
		"   gesamt "+durationText(waits.TotalMS))}
	if len(waits.Stages) == 0 {
		return append(lines, m.theme.Dim().Render("  Keine Stufen erfasst."))
	}
	for _, stage := range waits.Stages {
		label := stage.Label
		if label == "" {
			label = stage.Key
		}
		marker := " "
		if stage.Open {
			marker = m.theme.Warn().Render("●")
		}
		line := "  " + marker + " " + m.theme.Base().Render(pad(label, 18)) +
			m.theme.Base().Render(padLeft(durationText(stage.MS), 12))
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) blockerSection(ticket *TicketDetail) []string {
	blocked := nonEmpty(ticket.BlockedBy)
	waiting := nonEmpty(ticket.Waiting)
	if len(blocked) == 0 && len(waiting) == 0 {
		if entry, ok := m.ticketEntry(ticket.ID); ok {
			blocked = nonEmpty(entry.BlockedBy)
			waiting = nonEmpty(entry.Waiting)
		}
	}
	if len(blocked) == 0 && len(waiting) == 0 {
		return nil
	}
	lines := []string{"", m.sectionTitle("Blocker")}
	if len(blocked) > 0 {
		lines = append(lines, "  "+m.theme.Bad().Render("wartet auf ")+
			m.theme.Base().Render(strings.Join(blocked, ", ")))
	}
	if len(waiting) > 0 {
		lines = append(lines, "  "+m.theme.Warn().Render("liegt bei ")+
			m.theme.Base().Render(strings.Join(waiting, ", ")))
	}
	return lines
}

func (m *Model) checksSection(ticket *TicketDetail) []string {
	lines := []string{}
	if ticket.Checks != nil || ticket.Verdict != nil {
		parts := []string{}
		if ticket.Checks != nil {
			state := ticket.Checks.State
			part := "Prüflauf " +
				m.theme.Style(m.theme.CheckColor(state)).Bold(true).Render(state)
			if ticket.Checks.At > 0 {
				part += m.theme.Dim().Render(" (" + timeText(ticket.Checks.At) + ")")
			}
			parts = append(parts, part)
		}
		if ticket.Verdict != nil {
			state := ticket.Verdict.State
			part := "Urteil " + m.theme.Style(m.theme.CheckColor(state)).Bold(true).Render(state)
			if ticket.Verdict.By != "" {
				part += m.theme.Dim().Render(" von ") +
					m.theme.AgentStyle(&m.snapshot.Index, ticket.Verdict.By).Render(ticket.Verdict.By)
			}
			if ticket.Verdict.Summary != "" {
				part += m.theme.Dim().Render(" · " +
					truncate(ticket.Verdict.Summary, maxInt(20, m.width/2)))
			}
			parts = append(parts, part)
		}
		line := strings.Join(parts, m.theme.Dim().Render("   "))
		if ticket.Checks != nil {
			line += m.theme.Dim().Render("   C zeigt den Lauf")
		}
		lines = append(lines, line)
	}
	if done, total := acceptanceCounts(ticket.Body); total > 0 {
		color := m.theme.Warning
		if done == total {
			color = m.theme.Success
		}
		lines = append(lines, m.theme.Dim().Render("Abnahmekriterien ")+
			m.theme.Style(color).Bold(true).Render(strconv.Itoa(done)+"/"+strconv.Itoa(total)))
	}
	return lines
}

func (m *Model) proposalSection(ticket *TicketDetail) []string {
	decisions := ticket.DecisionProposals
	lessons := ticket.LessonProposals
	if len(decisions) == 0 && len(lessons) == 0 {
		return nil
	}
	lines := []string{"", m.sectionTitle("Vorschläge") + m.theme.Dim().Render(
		"   V öffnet die Liste")}
	appendProposal := func(label string, proposal Proposal) {
		head := "  ▌ " + m.theme.Strong().Render(label+" "+proposal.ID)
		if proposal.By != "" {
			head += m.theme.Dim().Render(" von ") +
				m.theme.AgentStyle(&m.snapshot.Index, proposal.By).Render(proposal.By)
		}
		if proposal.At > 0 {
			head += m.theme.Dim().Render(" · " + timeText(proposal.At))
		}
		lines = append(lines, head)
		if text := strings.TrimSpace(proposal.Text); text != "" {
			for _, wrapped := range wordWrap(text, m.width-6, 0) {
				lines = append(lines, "    "+m.theme.Base().Render(wrapped))
			}
		}
		if reason := strings.TrimSpace(proposal.Reason); reason != "" {
			for _, wrapped := range wordWrap("Grund: "+reason, m.width-6, 0) {
				lines = append(lines, "    "+m.theme.Dim().Render(wrapped))
			}
		}
	}
	for _, proposal := range decisions {
		appendProposal("Entscheidung", proposal)
	}
	for _, proposal := range lessons {
		appendProposal("Lehre", proposal)
	}
	return lines
}

// historyEntry ist ein Verlaufseintrag aus Kommentar oder Ereignis.
type historyEntry struct {
	at      int64
	comment *Comment
	event   *EventItem
}

func (m *Model) historySection(ticket *TicketDetail) []string {
	entries := make([]historyEntry, 0, len(ticket.Comments))
	for index := range ticket.Comments {
		entries = append(entries, historyEntry{at: ticket.Comments[index].At,
			comment: &ticket.Comments[index]})
	}
	if m.detail != nil && m.detail.Extras != nil {
		for index := range m.detail.Extras.Events {
			// Kommentare stehen bereits als eigener Block im Verlauf; das
			// Ereignis derselben Nachricht würde sie nur wiederholen.
			if m.detail.Extras.Events[index].Kind == "comment" {
				continue
			}
			entries = append(entries, historyEntry{at: m.detail.Extras.Events[index].At,
				event: &m.detail.Extras.Events[index]})
		}
	}
	sort.SliceStable(entries, func(left, right int) bool {
		return entries[left].at < entries[right].at
	})

	lines := []string{"", m.sectionTitle("Verlauf") + m.theme.Dim().Render(
		"   "+strconv.Itoa(len(ticket.Comments))+" Kommentare")}
	if len(entries) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Noch kein Verlauf."))
		return lines
	}
	if m.detail != nil && m.detail.ExtrasLoading && len(ticket.Comments) == 0 {
		lines = append(lines, m.theme.Dim().Render("  "+m.spinner.View()+" Ereignisse laden …"))
	}
	if m.detail != nil && m.detail.ExtrasErr != nil {
		lines = append(lines, m.theme.Bad().Render("  "+m.detail.ExtrasErr.Error()))
	}
	if m.detail != nil && m.detail.Extras != nil && m.detail.Extras.EventsErr != nil {
		lines = append(lines, m.theme.Dim().Render(
			"  Ereignisse nicht lesbar: "+m.detail.Extras.EventsErr.Error()))
	}
	for _, entry := range entries {
		if entry.comment != nil {
			lines = append(lines, m.commentLines(*entry.comment)...)
			continue
		}
		lines = append(lines, m.eventLine(*entry.event))
	}
	return lines
}

func (m *Model) commentLines(comment Comment) []string {
	author := comment.Author
	if strings.TrimSpace(author) == "" {
		author = "heddle"
	}
	head := "  " + m.theme.AgentStyle(&m.snapshot.Index, author).Render(author) +
		m.theme.Dim().Render("  "+timeText(comment.At))
	lines := []string{"", head}
	if strings.TrimSpace(comment.Text) == "" {
		return lines
	}
	rendered := renderMarkdownThemed(comment.Text, m.width-4, m.theme)
	names := comment.Mentions
	if len(names) == 0 {
		names = mentionNames(comment.Text)
	}
	rendered = m.highlightMentions(rendered, names)
	lines = append(lines, strings.Split(rendered, "\n")...)
	return lines
}

func (m *Model) eventLine(event EventItem) string {
	stamp := timeText(event.At)
	kind := EventKindLabel(event.Kind)
	parts := []string{m.theme.Dim().Render(stamp), m.theme.Accented().Render(pad(kind, 10))}
	actor := event.Actor
	if actor == "" {
		actor = event.Target
	}
	if actor != "" {
		parts = append(parts, m.theme.AgentStyle(&m.snapshot.Index, actor).Render(actor))
	}
	text := event.Text
	if text == "" {
		text = event.Reason
	}
	if text != "" {
		parts = append(parts, m.theme.Base().Render(truncate(text, m.width-32)))
	}
	if event.Reason != "" && event.Text != "" {
		parts = append(parts, m.theme.Dim().Render(truncate(event.Reason, m.width/3)))
	}
	return "  " + strings.Join(parts, " ")
}

func (m *Model) sessionsSection(ticket *TicketDetail) []string {
	lines := []string{"", m.sectionTitle("Sitzungen")}
	trees := map[string][]*subagents.Node{}
	rendered := map[string]bool{}
	if m.detail != nil && m.detail.Extras != nil {
		for _, entry := range m.detail.Extras.Sessions {
			if entry.Session != "" {
				trees[entry.Session] = entry.Subagents
			}
			if entry.Address != "" {
				trees[entry.Address] = entry.Subagents
			}
		}
	}
	sessions := ticket.Sessions
	if len(sessions) == 0 {
		if entry, ok := m.ticketEntry(ticket.ID); ok {
			sessions = entry.Sessions
		}
	}
	for _, session := range sessions {
		lines = append(lines, m.sessionLine(session))
		rendered[session.Name] = true
		rendered[session.Terminal] = true
		nodes := trees[session.Name]
		if len(nodes) == 0 {
			nodes = trees[session.Terminal]
		}
		lines = append(lines, m.subagentLines(nodes, "    ")...)
	}
	if m.detail != nil && m.detail.Extras != nil {
		for _, entry := range m.detail.Extras.Sessions {
			if rendered[entry.Session] || rendered[entry.Address] {
				continue
			}
			lines = append(lines, m.entryLine(entry))
			lines = append(lines, m.subagentLines(entry.Subagents, "    ")...)
		}
	}
	if len(sessions) == 0 && !m.hasExtrasSessions() {
		lines = append(lines, m.theme.Dim().Render("  Keine Sitzung erfasst."))
	}
	if m.detail != nil && m.detail.Extras != nil && m.detail.Extras.SessionsErr != nil {
		lines = append(lines, m.theme.Dim().Render(
			"  Subagenten nicht lesbar: "+m.detail.Extras.SessionsErr.Error()))
	}
	return lines
}

// hasExtrasSessions meldet, ob laufende Sitzungen aus den Protokollen kamen.
func (m *Model) hasExtrasSessions() bool {
	return m.detail != nil && m.detail.Extras != nil && len(m.detail.Extras.Sessions) > 0
}

// entryLine beschreibt eine laufende Sitzung aus dem subagents-Paket.
func (m *Model) entryLine(entry subagents.Entry) string {
	agent := entry.Agent
	if agent == "" {
		agent = "—"
	}
	line := "  " + m.theme.AgentStyle(&m.snapshot.Index, agent).Render(agent)
	if entry.Session != "" {
		line += m.theme.Dim().Render(" " + entry.Session)
	}
	if entry.Team != "" {
		line += m.theme.Dim().Render(" · " + entry.Team)
	}
	if entry.Program != "" {
		line += m.theme.Dim().Render(" · " + entry.Program)
	}
	return line
}

func (m *Model) sessionLine(session Session) string {
	agent := session.Agent
	if agent == "" {
		agent = session.Name
	}
	line := "  " + m.theme.AgentStyle(&m.snapshot.Index, agent).Render(dash(agent))
	if session.Name != "" && session.Name != agent {
		line += m.theme.Dim().Render(" " + session.Name)
	}
	if session.Status != "" {
		line += m.theme.Dim().Render(" · ") + m.theme.Base().Render(session.Status)
	}
	if session.Terminal != "" {
		line += m.theme.Dim().Render(" · Terminal " + session.Terminal)
	}
	if session.Cost > 0 {
		line += m.theme.Dim().Render(" · " + formatCost(session.Cost))
	}
	return line
}

func (m *Model) subagentLines(nodes []*subagents.Node, indent string) []string {
	lines := []string{}
	for _, node := range nodes {
		status := node.Status
		color := m.theme.Muted
		switch status {
		case subagents.StatusRunning:
			color = m.theme.Accent
		case subagents.StatusDone:
			color = m.theme.Success
		case subagents.StatusFailed:
			color = m.theme.Danger
		}
		line := indent + m.theme.Style(color).Render("● ") + m.theme.Base().Render(node.Name) +
			m.theme.Dim().Render(" ["+status+"]")
		stamp := node.UpdatedAt
		if node.EndedAt != nil {
			stamp = *node.EndedAt
		}
		if stamp > 0 {
			line += m.theme.Dim().Render(" " + timeText(stamp))
		}
		if node.Summary != nil && *node.Summary != "" {
			line += m.theme.Dim().Render("  " + truncate(*node.Summary, maxInt(10, m.width/2)))
		}
		lines = append(lines, line)
		lines = append(lines, m.subagentLines(node.Children, indent+"  ")...)
	}
	return lines
}

func (m *Model) attachmentsSection(ticket *TicketDetail) []string {
	attachments := ticket.Attachments
	if m.detail != nil && m.detail.Extras != nil && len(m.detail.Extras.Attachments) > 0 {
		attachments = nil
	}
	lines := []string{}
	if len(attachments) == 0 {
		if m.detail != nil && m.detail.Extras != nil {
			for _, item := range m.detail.Extras.Attachments {
				lines = append(lines, m.attachmentLine(item.Name, item.Path, item.Exists))
			}
		}
		if len(lines) == 0 {
			return nil
		}
	} else {
		for _, item := range attachments {
			lines = append(lines, m.attachmentLine(item.Name, item.Path, fileExists(item.Path)))
		}
	}
	head := []string{"", m.sectionTitle("Anhänge") + m.theme.Dim().Render("   o öffnet die Liste")}
	return append(head, lines...)
}

func (m *Model) attachmentLine(name, path string, exists bool) string {
	marker := "•"
	style := m.theme.Base()
	if !exists {
		marker = "×"
		style = m.theme.Dim()
	}
	return "  " + m.theme.Dim().Render(marker) + " " + style.Render(dash(name)) +
		m.theme.Dim().Render("  "+shortPathOrEmpty(path))
}

func (m *Model) changesSection(ticket *TicketDetail) []string {
	lines := []string{"", m.sectionTitle("Änderungen") + m.theme.Dim().Render("   x zeigt den Diff")}
	var extras *DetailExtras
	if m.detail != nil {
		extras = m.detail.Extras
	}
	switch {
	case m.detail != nil && m.detail.ExtrasLoading && extras == nil:
		lines = append(lines, m.theme.Dim().Render("  "+m.spinner.View()+" Änderungen laden …"))
		return lines
	case extras == nil && m.detail != nil && m.detail.ExtrasErr != nil:
		lines = append(lines, m.theme.Bad().Render("  "+m.detail.ExtrasErr.Error()))
		return lines
	case extras == nil:
		lines = append(lines, m.theme.Dim().Render("  Keine Änderungsdaten."))
		return lines
	case extras.DiffErr != nil:
		lines = append(lines, m.theme.Dim().Render("  "+extras.DiffErr.Error()))
		return lines
	case extras.Diff == nil:
		lines = append(lines, m.theme.Dim().Render("  Keine Änderungsdaten."))
		return lines
	}
	diff := extras.Diff
	head := diff.Branch + " → " + diff.Base
	if diff.Head != "" {
		short := diff.Head
		if len(short) > 7 {
			short = short[:7]
		}
		head += "  HEAD " + short
	}
	lines = append(lines, m.theme.Dim().Render("  "+head))
	if len(diff.Files) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Keine Dateien geändert."))
	}
	for _, file := range diff.Files {
		if file.Binary {
			lines = append(lines, "  "+m.theme.Dim().Render("binär ")+
				m.theme.Base().Render(file.Path))
			continue
		}
		line := "  " + m.theme.Good().Render("+"+strconv.Itoa(file.Added)) + " " +
			m.theme.Bad().Render("-"+strconv.Itoa(file.Deleted)) + " " +
			m.theme.Base().Render(file.Path)
		if m.detail.Viewed[file.Path] {
			line += m.theme.Good().Render(" ✓")
		}
		lines = append(lines, line)
	}
	if len(diff.Files) > 0 {
		seen, total, _ := m.changeGate()
		lines = append(lines, m.theme.Dim().Render(
			"  angesehen "+strconv.Itoa(seen)+"/"+strconv.Itoa(total)))
	}
	if len(diff.Commits) > 0 {
		lines = append(lines, "", m.theme.Dim().Render("  Commits"))
		for _, commit := range diff.Commits {
			short := commit.Short
			if short == "" && len(commit.Hash) > 7 {
				short = commit.Hash[:7]
			}
			lines = append(lines, "    "+m.theme.Accented().Render(pad(short, 8))+" "+
				m.theme.Base().Render(truncate(commit.Subject, m.width-30))+
				m.theme.Dim().Render("  "+commit.Author))
		}
	}
	return lines
}

// acceptanceCounts zählt erledigte und alle Kästchen im Text.
func acceptanceCounts(body string) (done, total int) {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "- [x]"), strings.HasPrefix(trimmed, "- [X]"),
			strings.HasPrefix(trimmed, "* [x]"), strings.HasPrefix(trimmed, "* [X]"):
			done++
			total++
		case strings.HasPrefix(trimmed, "- [ ]"), strings.HasPrefix(trimmed, "* [ ]"):
			total++
		}
	}
	return done, total
}

// highlightMentions färbt @Namen im gerenderten Text mit der Agentenfarbe.
func (m *Model) highlightMentions(rendered string, names []string) string {
	names = append([]string{}, names...)
	sort.SliceStable(names, func(left, right int) bool {
		return len(names[left]) > len(names[right])
	})
	for _, name := range names {
		name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
		if name == "" {
			continue
		}
		styled := m.theme.AgentStyle(&m.snapshot.Index, name).Render("@" + name)
		rendered = strings.ReplaceAll(rendered, "@"+name, styled)
	}
	return rendered
}

// mentionNames liest @Namen aus einem Text.
func mentionNames(text string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, field := range strings.Fields(text) {
		if !strings.HasPrefix(field, "@") || len(field) == 1 {
			continue
		}
		name := strings.Trim(field[1:], `.,;:!?()[]{}<>"'`+"`")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// EventKindLabel übersetzt häufige Ereignisarten.
func EventKindLabel(kind string) string {
	switch kind {
	case "wake":
		return "Wecken"
	case "status":
		return "Status"
	case "assign":
		return "Zuweisen"
	case "comment":
		return "Kommentar"
	case "verify":
		return "Prüfen"
	case "dispatch":
		return "Beauftragt"
	case "accept":
		return "Abnahme"
	case "reject":
		return "Zurück"
	case "drop":
		return "Verworfen"
	case "handover":
		return "Übergabe"
	case "edited":
		return "Bearbeitet"
	case "decide":
		return "Entscheidung"
	case "lesson":
		return "Lehre"
	case "attach":
		return "Anhang"
	}
	if kind == "" {
		return "—"
	}
	return kind
}

func durationText(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	duration := time.Duration(ms) * time.Millisecond
	switch {
	case duration < time.Minute:
		return strconv.Itoa(int(duration.Seconds())) + " s"
	case duration < time.Hour:
		return strconv.Itoa(int(duration.Minutes())) + " Min"
	case duration < 24*time.Hour:
		hours := int(duration.Hours())
		minutes := int(duration.Minutes()) % 60
		if minutes == 0 {
			return strconv.Itoa(hours) + " Std"
		}
		return strconv.Itoa(hours) + " Std " + strconv.Itoa(minutes) + " Min"
	default:
		days := int(duration.Hours() / 24)
		hours := int(duration.Hours()) % 24
		if hours == 0 {
			return strconv.Itoa(days) + " Tage"
		}
		return strconv.Itoa(days) + " Tage " + strconv.Itoa(hours) + " Std"
	}
}

func formatCost(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func dash(text string) string {
	if strings.TrimSpace(text) == "" {
		return "—"
	}
	return text
}

func shortPathOrEmpty(path string) string {
	if strings.TrimSpace(path) == "" {
		return "—"
	}
	return shortPath(path)
}

func nonEmpty(values []string) []string {
	out := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}
