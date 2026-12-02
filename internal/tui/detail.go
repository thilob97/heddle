// Ticketdetail: Kopf, Markdown-Body, Prüfstand und Verlauf. Die Detailansicht
// ist in dieser Ausbaustufe ein vollständiger Einstieg; Sessions, Subagenten
// und Diff hängen sich später an dieselbe Zeilenliste.
package tui

import (
	"errors"
	"strconv"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/x/ansi"
)

func (m *Model) detailView(height int) string {
	lines := m.detailLines()
	start := 0
	if m.detail != nil {
		start = clampInt(m.detail.Scroll, 0, maxInt(0, len(lines)-1))
	}
	end := start + height
	if end > len(lines) {
		end = len(lines)
	}
	return frame(strings.Join(lines[start:end], "\n"), height)
}

// detailLines baut die Zeilen des geöffneten Tickets und zwischenspeichert sie
// je Breite und Stand.
func (m *Model) detailLines() []string {
	if m.detail == nil {
		return []string{m.theme.Dim().Render("Kein Ticket geöffnet.")}
	}
	ticket := m.detail.Ticket
	key := "loading|" + m.detail.ID
	if ticket != nil {
		key = strconv.Itoa(m.width) + "|" + ticket.ID + "|" + ticket.Status + "|" +
			strconv.FormatInt(ticket.UpdatedAt, 10) + "|" +
			strconv.Itoa(len(ticket.Comments)) + "|" + ticket.Body
	} else if entry, ok := m.ticketEntry(m.detail.ID); ok {
		key += "|" + entry.Title + "|" + entry.Status + "|" +
			strconv.FormatInt(entry.UpdatedAt, 10)
	}
	if ticket == nil {
		key += "|lade:" + strconv.FormatBool(m.detail.Loading)
		if m.detail.Err != nil {
			key += "|" + m.detail.Err.Error()
		}
	}
	if m.detail.cacheKey == key && m.detail.cacheWidth == m.width {
		return m.detail.lines
	}
	m.detail.cacheKey = key
	m.detail.cacheWidth = m.width

	if ticket == nil {
		if entry, ok := m.ticketEntry(m.detail.ID); ok {
			ticket = &TicketDetail{
				ID:        entry.ID,
				Title:     entry.Title,
				Status:    entry.Status,
				Assignee:  entry.Assignee,
				Repo:      entry.Repo,
				Branch:    entry.Branch,
				UpdatedAt: entry.UpdatedAt,
			}
		}
	}

	lines := make([]string, 0, 64)
	if ticket == nil {
		lines = append(lines, m.theme.Strong().Render("Ticket "+m.detail.ID))
		if m.detail.Err != nil && !errors.Is(m.detail.Err, ErrTicketNotFound) {
			lines = append(lines, m.theme.Bad().Render("  "+m.detail.Err.Error()))
		} else if m.detail.Loading {
			lines = append(lines, m.theme.Dim().Render("  "+m.spinner.View()+" Ticket lädt …"))
		} else {
			lines = append(lines, m.theme.Dim().Render("  Kein Lesemodell für dieses Ticket."))
		}
		m.detail.lines = lines
		return lines
	}

	title := ticket.ID + "  " + ticket.Title
	lines = append(lines, m.theme.Strong().Render(truncate(title, m.width)))

	status := m.theme.StatusStyle(ticket.Status).Bold(true).Render("● " + StatusLabel(ticket.Status))
	person := "—"
	if strings.TrimSpace(ticket.Assignee) != "" {
		person = m.theme.AgentStyle(&m.snapshot.Index, ticket.Assignee).Render(ticket.Assignee)
	}
	meta := status + m.theme.Dim().Render("   Zuständig ") + person
	if entry, ok := m.ticketEntry(ticket.ID); ok {
		if entry.Team != "" {
			meta += m.theme.Dim().Render("   Team ") + m.theme.Base().Render(entry.Team)
		}
		if entry.Fabric != "" {
			meta += m.theme.Dim().Render("   Fabric ") + m.theme.Base().Render(entry.Fabric)
		}
	}
	lines = append(lines, meta)

	repo := "—"
	if ticket.Repo != "" {
		repo = shortPath(ticket.Repo)
	}
	branch := ticket.Branch
	if branch == "" {
		branch = "—"
	}
	lines = append(lines, m.theme.Dim().Render(
		"Repo "+repo+"   Branch "+branch+"   Stand "+timeText(ticket.UpdatedAt)))

	if ticket.Checks != nil || ticket.Verdict != nil {
		checks := ""
		if ticket.Checks != nil {
			state := ticket.Checks.State
			checks = "Prüflauf " + m.theme.Style(m.theme.CheckColor(state)).Bold(true).Render(state)
			if ticket.Checks.At > 0 {
				checks += m.theme.Dim().Render(" (" + timeText(ticket.Checks.At) + ")")
			}
		}
		if ticket.Verdict != nil {
			if checks != "" {
				checks += m.theme.Dim().Render("   ")
			}
			checks += "Urteil " + m.theme.Style(m.theme.CheckColor(ticket.Verdict.State)).Bold(true).
				Render(ticket.Verdict.State)
			if ticket.Verdict.Summary != "" {
				checks += m.theme.Dim().Render(" · " + truncate(ticket.Verdict.Summary, m.width/2))
			}
		}
		lines = append(lines, checks)
	}
	if ticket.Stall != nil && ticket.Stall.Attention {
		lines = append(lines, m.theme.Warn().Render("Achtung: "+ticket.Stall.Reason))
	}

	lines = append(lines, "", m.theme.Accented().Bold(true).Render("Text"), "")
	if strings.TrimSpace(ticket.Body) == "" {
		lines = append(lines, m.theme.Dim().Render("  (kein Text)"))
	} else {
		lines = append(lines, strings.Split(renderMarkdown(ticket.Body, m.width-2, m.theme.Enabled), "\n")...)
	}

	lines = append(lines, "")
	lines = append(lines, m.theme.Accented().Bold(true).Render(
		"Verlauf  "+m.theme.Dim().Render(strconv.Itoa(len(ticket.Comments))+" Kommentare")))
	if len(ticket.Comments) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Noch keine Kommentare."))
	}
	for _, comment := range ticket.Comments {
		author := comment.Author
		if strings.TrimSpace(author) == "" {
			author = "heddle"
		}
		lines = append(lines, "", "  "+m.theme.AgentStyle(&m.snapshot.Index, author).Render(author)+
			m.theme.Dim().Render("  "+timeText(comment.At)))
		if strings.TrimSpace(comment.Text) == "" {
			continue
		}
		lines = append(lines, strings.Split(renderMarkdown(comment.Text, m.width-4, m.theme.Enabled), "\n")...)
	}

	m.detail.lines = lines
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

// renderMarkdown rendert Markdown mit Glamour und ruhigen Überschriften.
// Ohne Farbe wird die Ausgabe von Steuerzeichen befreit.
func renderMarkdown(text string, width int, color bool) string {
	if width <= 0 {
		width = 20
	}
	style := styles.DarkStyleConfig
	style.H1.Prefix = ""
	style.H1.Suffix = ""
	style.H1.BackgroundColor = nil
	style.H2.Prefix = ""
	style.H3.Prefix = ""
	style.H4.Prefix = ""
	style.H5.Prefix = ""
	style.H6.Prefix = ""
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(style),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return fallbackMarkdown(text, width)
	}
	out, err := renderer.Render(text)
	if err != nil {
		return fallbackMarkdown(text, width)
	}
	if !color {
		out = ansi.Strip(out)
	}
	out = strings.TrimRight(out, "\n")
	lines := strings.Split(out, "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " ")
	}
	return strings.Join(lines, "\n")
}

func fallbackMarkdown(text string, width int) string {
	lines := wordWrap(text, width, 0)
	return strings.Join(lines, "\n")
}
