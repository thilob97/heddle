// Roster-Lesen für die schreibenden Ticketbefehle: dieselben Prüfungen wie
// agents.load, teams.team_for_repo, teams.expand_team und teams.no_team_message.
package lifecycle

import (
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// loadRoster entspricht agents.load(required): fehlt der Roster und ist er
// nicht Pflicht, kommt nil. Eine Migration, die die Python-CLI erst
// schreiben müsste, führt zu store.ErrDelegate.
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
	// agents.load baut die abgeleiteten Felder mit; ungültige Zahlen dort
	// sind Fehler der Python-CLI.
	if _, err := data.Expansion(); err != nil {
		return nil, err
	}
	return data, nil
}

// noTeamMessage entspricht teams.no_team_message.
func noTeamMessage(repo string) error {
	shown := repo
	if shown == "" {
		shown = "—"
	}
	return failf("Repo „%s“ gehört keinem Team; fab team edit <team> --repo %s --from mensch",
		shown, shown)
}

// teamForTicket entspricht agents.team_for_ticket samt no_team_message.
func teamForTicket(data *roster.Data, repo string) (roster.Value, error) {
	entry, err := data.TicketTeam(roster.Ticket{Repo: repo})
	if err != nil {
		return roster.Value{}, err
	}
	if !entry.Truthy() {
		return roster.Value{}, noTeamMessage(repo)
	}
	return entry, nil
}

// agentInTeam entspricht agents.agent_in_team: der aufgelöste Agent des Teams
// oder ein Fehler mit den Mitgliedern.
func agentInTeam(data *roster.Data, team roster.Value, name string) error {
	if !team.IsObject() {
		return store.ErrDelegate
	}
	teamName, err := stringOrEmpty(team.Obj.GetOr("name"))
	if err != nil {
		return err
	}
	if teamName == "" {
		// Ohne Teamnamen listet die Python-CLI die Erweiterung direkt; diesen
		// Sonderfall übernimmt sie.
		return store.ErrDelegate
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

// joinNames entspricht `", ".join(names)`.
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

// stringOrEmpty entspricht `str(value or "")` für Roster-Felder.
func stringOrEmpty(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "", nil
	}
	return value.PyStr()
}
