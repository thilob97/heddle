// Ticketdetail: Kopf, Markdown-Body, Prüfstand und Verlauf. Die Detailansicht
// ist in dieser Ausbaustufe ein vollständiger Einstieg; Sessions, Subagenten
// und Diff hängen sich später an dieselbe Zeilenliste.
package tui

import (
	"errors"
	"strconv"
	"strings"
)

func (m *Model) detailView(height int) string {
	if m.overlay != nil {
		return m.overlayView(height)
	}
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
	lines = m.fullDetailLines(ticket)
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
