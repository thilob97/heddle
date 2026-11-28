package cli

// `--team` für `list` und `inbox`: das Team eines Tickets ergibt sich aus
// seinem Repo, ohne Repo aus dem ersten Team (wie cli._ticket_team).

import (
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// teamOfTicket entspricht cli._ticket_team; der zweite Wert ist falsch, wenn
// das Ticket zu keinem Team gehört.
func teamOfTicket(rosterData *roster.Data, repo string) (string, bool, error) {
	entry, err := rosterData.TicketTeam(roster.Ticket{Repo: repo})
	if err != nil {
		return "", false, rosterUserError(err)
	}
	if !entry.IsObject() {
		return "", false, nil
	}
	name := entry.Obj.GetOr("name")
	if !name.Truthy() {
		return "", false, nil
	}
	text, err := name.PyStr()
	if err != nil {
		return "", false, errDelegate
	}
	return text, true, nil
}

// checkTeam entspricht `teams.team(roster, name)`: unbekannte Teams melden
// denselben Fehler wie die Python-CLI.
func checkTeam(rosterData *roster.Data, team string) error {
	_, found, err := rosterData.TeamEntry(team)
	if err != nil {
		return rosterUserError(err)
	}
	if !found {
		// Der leere Name hat in der Python-CLI eine eigene Meldung; die
		// gehört ihr.
		return errDelegate
	}
	return nil
}

// teamNamesByTicket liefert je Ticket-ID das Team, wie `list --team` und
// `inbox --team` es zum Filtern brauchen.
func teamNamesByTicket(db *store.DB, rosterData *roster.Data) (map[string]string, error) {
	tickets, err := roster.Tickets(db)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(tickets))
	for _, ticket := range tickets {
		name, ok, err := teamOfTicket(rosterData, ticket.Repo)
		if err != nil {
			return nil, err
		}
		if ok {
			names[ticket.ID] = name
		}
	}
	return names, nil
}

// entryTicketID entspricht `item.get("ticket")` eines Inbox-Eintrags; alles,
// was keine Zeichenkette ist, gehört zu keinem Ticket.
func entryTicketID(entry *pyjson.Object) (string, bool) {
	value, ok := entry.Get("ticket")
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}
