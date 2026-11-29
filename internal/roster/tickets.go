package roster

// Ticketdaten, die die Roster-Ansichten lesen: offene Tickets je Agent,
// Sessions je Ticket und die Fabric-Zuordnung über das Repo.

import (
	"github.com/thilob97/heddle/internal/store"
)

// Ticket ist ein Ticket, soweit die Roster-Ansichten es brauchen.
type Ticket struct {
	ID       string
	Status   string
	Assignee string
	Repo     string
}

// Tickets liefert alle Tickets nach Nummer wie store.all_tickets.
func Tickets(db *store.DB) ([]Ticket, error) {
	rows, err := db.SQL.Query(`SELECT id, COALESCE(status,''), COALESCE(assignee,''),
		COALESCE(repo,'') FROM tickets ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tickets []Ticket
	for rows.Next() {
		var ticket Ticket
		if err := rows.Scan(&ticket.ID, &ticket.Status, &ticket.Assignee, &ticket.Repo); err != nil {
			return nil, err
		}
		tickets = append(tickets, ticket)
	}
	return tickets, rows.Err()
}

// Session ist eine gespeicherte Session eines Tickets.
type Session struct {
	Ticket string
	Data   Value
}

// Sessions liefert alle Sessions: erst nach Ticketnummer, dann nach Position.
func Sessions(db *store.DB) ([]Session, error) {
	rows, err := db.SQL.Query(`SELECT s.ticket, s.data FROM sessions s
		JOIN tickets t ON t.id = s.ticket ORDER BY t.number, s.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		var ticket, data string
		if err := rows.Scan(&ticket, &data); err != nil {
			return nil, err
		}
		value, err := Decode([]byte(data))
		if err != nil || !value.IsObject() {
			continue // die Python-CLI überspringt unlesbare Einträge
		}
		sessions = append(sessions, Session{Ticket: ticket, Data: value})
	}
	return sessions, rows.Err()
}

// OpenTicketCounts entspricht config.payload: offene Tickets je Zuständigem.
func OpenTicketCounts(tickets []Ticket) map[string]int {
	counts := map[string]int{}
	for _, ticket := range tickets {
		if ticket.Status == "done" || ticket.Status == "dropped" {
			continue
		}
		if ticket.Assignee != "" {
			counts[ticket.Assignee]++
		}
	}
	return counts
}

// FabricCounts entspricht config.fabric_rows: offene Tickets je Fabric.
func (d *Data) FabricCounts(tickets []Ticket) (map[string]int, error) {
	counts := map[string]int{}
	for _, ticket := range tickets {
		if ticket.Status == "done" || ticket.Status == "dropped" {
			continue
		}
		team, err := d.TicketTeam(ticket)
		if err != nil {
			return nil, err
		}
		name := fabricOfTeam(team)
		if name != "" {
			counts[name]++
		}
	}
	return counts, nil
}

// TicketTeam entspricht agents.ticket_team: Team des Ticket-Repos, ohne Repo
// das erste Team.
func (d *Data) TicketTeam(ticket Ticket) (Value, error) {
	if ticket.Repo == "" {
		entry, ok := d.firstTeam()
		if !ok {
			return Nil(), nil
		}
		return entry, nil
	}
	return d.TeamForRepo(ticket.Repo)
}

// TeamForRepo entspricht teams.team_for_repo; ein leerer oder ungültiger Pfad
// ergibt kein Team.
func (d *Data) TeamForRepo(repo string) (Value, error) {
	if repo == "" {
		return Nil(), nil
	}
	target, err := normalizeRepo(repo)
	if err != nil {
		return Nil(), nil
	}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		candidates, err := stringsOf(entry.Obj.GetOr("repos"))
		if err != nil {
			return Nil(), err
		}
		for _, candidate := range candidates {
			path, err := normalizeRepo(candidate)
			if err != nil {
				continue
			}
			if sameRepoPath(path, target) {
				return entry, nil
			}
		}
	}
	return Nil(), nil
}
