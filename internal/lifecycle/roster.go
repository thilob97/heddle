// Roster-Lesen für die schreibenden Ticketbefehle: dieselben Prüfungen wie
// beim Laden und Auflösen der Teams.
package lifecycle

import (
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// loadRoster lädt den Roster; fehlt er und ist er nicht Pflicht, kommt nil.
// Eine nötige Migration meldet einen Fehler.
func loadRoster(db *store.DB, required bool) (*roster.Data, error) {
	if !required {
		_, found, err := db.ConfigGet(store.RosterKey)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, nil
		}
	}
	data, err := roster.Load(db)
	if err != nil {
		return nil, err
	}
	// Expansion baut die abgeleiteten Felder mit; ungültige Zahlen dort
	// sind Fehler.
	if _, err := data.Expansion(); err != nil {
		return nil, err
	}
	return data, nil
}

// noTeamMessage baut den Fehler für ein Repo ohne Team.
func noTeamMessage(repo string) error {
	shown := repo
	if shown == "" {
		shown = "—"
	}
	return failf("Repo „%s“ gehört keinem Team; heddle team edit <team> --repo %s --from mensch",
		shown, shown)
}

// teamForTicket liefert das Team des Repos oder noTeamMessage.
func teamForTicket(data *roster.Data, repo string) (roster.Value, error) {
	entry, err := data.TicketTeam(roster.Ticket{Repo: repo})
	if err != nil {
		return roster.Value{}, err
	}
	if !entry.IsTruthy() {
		return roster.Value{}, noTeamMessage(repo)
	}
	return entry, nil
}

// agentInTeam prüft, ob der Agent zum Team gehört, und nennt sonst die
// Mitglieder.
func agentInTeam(data *roster.Data, team roster.Value, name string) error {
	if !team.IsObject() {
		return failf("Team ist kein JSON-Objekt")
	}
	teamName, err := stringOrEmpty(team.Obj.GetOr("name"))
	if err != nil {
		return err
	}
	if teamName == "" {
		return failf("Team ohne Namen")
	}
	rows, err := data.TeamRows()
	if err != nil {
		return err
	}
	members := []string{}
	found := false
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		rowName, err := stringOrEmpty(row.Obj.GetOr("name"))
		if err != nil {
			return err
		}
		if rowName != teamName {
			continue
		}
		for _, agent := range row.Obj.GetOr("agents").ItemsOrNil() {
			if !agent.IsObject() {
				continue
			}
			agentName, err := stringOrEmpty(agent.Obj.GetOr("name"))
			if err != nil {
				return err
			}
			members = append(members, agentName)
			if agentName == name {
				found = true
			}
		}
		break
	}
	if found {
		return nil
	}
	known := "leer"
	if len(members) > 0 {
		known = joinNames(members)
	}
	return failf("Agent %s gehört nicht zu Team %s (Mitglieder: %s)",
		name, teamName, known)
}

// joinNames verbindet Namen mit ", ".
func joinNames(names []string) string {
	text := ""
	for index, name := range names {
		if index > 0 {
			text += ", "
		}
		text += name
	}
	return text
}

// stringOrEmpty liefert den Text eines Roster-Werts oder einen leeren Text.
func stringOrEmpty(value roster.Value) (string, error) {
	if !value.IsTruthy() {
		return "", nil
	}
	return value.ScalarText()
}
