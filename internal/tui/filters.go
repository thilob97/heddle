// Filter für Tickets und Board: Fabric, Team, Repo, Zuständige und Suche.
// Alle gesetzten Bedingungen gelten zugleich; leere Werte filtern nicht.
package tui

import (
	"strings"
)

// Filter hält die aktiven Einschränkungen. Die leere Filter ist "Alle".
type Filter struct {
	Fabric   string
	Team     string
	Repo     string
	Assignee string
	Search   string
}

// Active meldet, ob irgendeine Einschränkung gesetzt ist.
func (f Filter) Active() bool {
	return f.Fabric != "" || f.Team != "" || f.Repo != "" ||
		f.Assignee != "" || strings.TrimSpace(f.Search) != ""
}

// Reset löscht alle Einschränkungen.
func (f Filter) Reset() Filter { return Filter{} }

// Match prüft ein Ticket gegen alle gesetzten Bedingungen.
func (f Filter) Match(ticket TicketEntry) bool {
	if f.Fabric != "" && ticket.Fabric != f.Fabric {
		return false
	}
	if f.Team != "" && ticket.Team != f.Team {
		return false
	}
	if f.Repo != "" && ticket.Repo != f.Repo {
		return false
	}
	if f.Assignee != "" && ticket.Assignee != f.Assignee {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(f.Search))
	if query == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		ticket.ID, ticket.Title, ticket.Assignee, ticket.Team,
		ticket.Fabric, ticket.Repo, ticket.Branch,
	}, "\n"))
	return strings.Contains(haystack, query)
}

// MatchAll filtert eine Ticketliste.
func (f Filter) MatchAll(tickets []TicketEntry) []TicketEntry {
	out := make([]TicketEntry, 0, len(tickets))
	for _, ticket := range tickets {
		if f.Match(ticket) {
			out = append(out, ticket)
		}
	}
	return out
}

// Summary beschreibt die aktiven Filter kurz für die Kopfzeile.
func (f Filter) Summary() string {
	parts := make([]string, 0, 5)
	if f.Fabric != "" {
		parts = append(parts, "Fabric "+f.Fabric)
	}
	if f.Team != "" {
		parts = append(parts, "Team "+f.Team)
	}
	if f.Repo != "" {
		parts = append(parts, "Repo "+shortPath(f.Repo))
	}
	if f.Assignee != "" {
		parts = append(parts, "Zuständig "+f.Assignee)
	}
	if search := strings.TrimSpace(f.Search); search != "" {
		parts = append(parts, "Suche "+search)
	}
	return strings.Join(parts, " · ")
}

// cycleFilterValue schaltet einen Wert durch Alle plus die erlaubten Werte.
func cycleFilterValue(current string, values []string) string {
	options := make([]string, 0, len(values)+1)
	options = append(options, "")
	options = append(options, values...)
	for index, value := range options {
		if value == current {
			return options[(index+1)%len(options)]
		}
	}
	if len(options) == 0 {
		return ""
	}
	return options[0]
}

// shortPath kürzt einen Repo-Pfad auf seine letzten beiden Teile.
func shortPath(path string) string {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) <= 2 {
		return path
	}
	return "…/" + strings.Join(parts[len(parts)-2:], "/")
}
