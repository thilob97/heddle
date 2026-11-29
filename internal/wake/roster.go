// Package wake bildet fablib/wake.py, fablib/agents.py und fablib/orchestrator.py
// nach: Erwähnungen wecken Agenten, starten Sessions und pflegen den
// Orchestrator. Alles läuft in derselben Transaktion wie der Befehl, der es
// auslöst – wie in der Python-CLI.
package wake

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// reserved sind die Namen, die immer eine Erwähnung sind.
var reserved = []string{"orchestrator", "mensch"}

// LoadRoster entspricht agents.load: Roster samt abgeleiteten Feldern; eine
// Altform migriert roster.Load.
func LoadRoster(db *store.DB) (*roster.Data, error) {
	data, err := roster.Load(db)
	if err != nil {
		return nil, err
	}
	if _, err := data.Expansion(); err != nil {
		return nil, err
	}
	return data, nil
}

// LoadRosterOptional entspricht agents.load(required=False): fehlt der
// Roster, kommt nil.
func LoadRosterOptional(db *store.DB) (*roster.Data, error) {
	_, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return LoadRoster(db)
}

// Agent ist ein aufgelöster Agent eines Teams (mit Team-Übersteuerungen).
type Agent struct {
	Name   string
	Role   string
	Prompt string
	Argv   []string
}

// Team ist ein aufgelöster Team-Eintrag. Die Felder stammen aus
// teams.team_rows; damit gilt für Start und Limits dieselbe Expansion wie in
// der Python-CLI.
type Team struct {
	Name               string
	Repos              []string
	Brief              string
	Reviewer           string
	ReviewerSet        bool
	MaxSessions        int
	Dispatches         int
	IdleMinutes        int
	OrchestratorArgv   []string
	OrchestratorPrompt string
	Agents             []Agent
}

// strOr entspricht `str(value or "")`.
func strOr(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "", nil
	}
	return value.PyStr()
}

// strList entspricht teams._strings: Liste von Zeichenketten, sonst Fehler.
func strList(value roster.Value) ([]string, error) {
	if value.Kind == pyjson.NullKind {
		return nil, nil
	}
	if value.Kind != pyjson.ArrayKind && value.Truthy() {
		return nil, fmt.Errorf("Roster-Feld muss eine JSON-Liste sein")
	}
	out := []string{}
	for _, item := range value.ItemsOrNil() {
		if item.Kind != pyjson.StringKind {
			return nil, fmt.Errorf("Roster-Feld enthält keinen Text: %s", string(pyjson.Dump(item)))
		}
		out = append(out, item.Text)
	}
	return out, nil
}

// teamFromRow baut ein Team aus einer Zeile von team_rows.
func teamFromRow(row roster.Value) (Team, error) {
	name, err := strOr(row.Obj.GetOr("name"))
	if err != nil {
		return Team{}, err
	}
	repos, err := strList(row.Obj.GetOr("repos"))
	if err != nil {
		return Team{}, err
	}
	brief, err := strOr(row.Obj.GetOr("brief"))
	if err != nil {
		return Team{}, err
	}
	reviewer, err := strOr(row.Obj.GetOr("reviewer"))
	if err != nil {
		return Team{}, err
	}
	maxSessions := 0
	if raw := row.Obj.GetOr("max_sessions"); raw.Kind == pyjson.NumberKind {
		if value, err := strconv.Atoi(raw.Text); err == nil {
			maxSessions = value
		}
	}
	orchestrator := row.Obj.GetOr("orchestrator")
	argv, err := strList(orchestrator.Obj.GetOr("argv"))
	if err != nil {
		return Team{}, err
	}
	prompt, err := strOr(orchestrator.Obj.GetOr("prompt"))
	if err != nil {
		return Team{}, err
	}
	agents := []Agent{}
	for _, value := range row.Obj.GetOr("agents").ItemsOrNil() {
		if !value.IsObject() {
			continue
		}
		agent := Agent{}
		if agent.Name, err = strOr(value.Obj.GetOr("name")); err != nil {
			return Team{}, err
		}
		if agent.Role, err = strOr(value.Obj.GetOr("role")); err != nil {
			return Team{}, err
		}
		if agent.Prompt, err = strOr(value.Obj.GetOr("prompt")); err != nil {
			return Team{}, err
		}
		if agent.Argv, err = strList(value.Obj.GetOr("argv")); err != nil {
			return Team{}, err
		}
		agents = append(agents, agent)
	}
	return Team{
		Name: name, Repos: repos, Brief: brief, Reviewer: reviewer,
		MaxSessions: maxSessions, Dispatches: defaultDispatches,
		IdleMinutes: defaultIdleMinutes, OrchestratorArgv: argv,
		OrchestratorPrompt: prompt, Agents: agents,
	}, nil
}

// teams liest alle Teams in der expandierten Form von team_rows.
func teams(data *roster.Data) ([]Team, error) {
	rows, err := data.TeamRows()
	if err != nil {
		return nil, err
	}
	out := make([]Team, 0, len(rows))
	for _, row := range rows {
		team, err := teamFromRow(row)
		if err != nil {
			return nil, err
		}
		if err := applyPolicy(data, &team); err != nil {
			return nil, err
		}
		out = append(out, team)
	}
	return out, nil
}

// applyPolicy liest den Orchestrator-Zähler aus dem Roh-Eintrag des Teams.
func applyPolicy(data *roster.Data, team *Team) error {
	for _, entry := range data.Root().GetOr("teams").ItemsOrNil() {
		if !entry.IsObject() {
			continue
		}
		name, err := strOr(entry.Obj.GetOr("name"))
		if err != nil {
			return err
		}
		if name != team.Name {
			continue
		}
		reviewer := entry.Obj.GetOr("reviewer")
		team.ReviewerSet = reviewer.Kind != pyjson.NullKind
		raw := entry.Obj.GetOr("orchestrator")
		if !raw.IsObject() {
			return nil
		}
		team.Dispatches = numberOr(raw.Obj.GetOr("dispatches"), defaultDispatches, 100)
		team.IdleMinutes = numberOr(raw.Obj.GetOr("idle_minutes"), defaultIdleMinutes, 1440)
		return nil
	}
	return nil
}

// TeamByName entspricht teams.team samt Liste der vorhandenen Teams.
func TeamByName(data *roster.Data, name string) (Team, error) {
	all, err := teams(data)
	if err != nil {
		return Team{}, err
	}
	for _, team := range all {
		if team.Name == name {
			return team, nil
		}
	}
	known := make([]string, 0, len(all))
	for _, team := range all {
		if team.Name != "" {
			known = append(known, team.Name)
		}
	}
	listed := "leer"
	if len(known) > 0 {
		listed = strings.Join(known, ", ")
	}
	return Team{}, &roster.Error{Msg: "Unbekanntes Team: " + name + " (vorhanden: " + listed + ")"}
}

// FirstTeam entspricht teams.first_team in expandierter Form.
func FirstTeam(data *roster.Data) (Team, bool, error) {
	all, err := teams(data)
	if err != nil {
		return Team{}, false, err
	}
	if len(all) == 0 {
		return Team{}, false, nil
	}
	return all[0], true, nil
}

// ticketRepo liest `ticket["repo"]` als Zeichenkette oder "".
func ticketRepo(ticket *pyjson.Object) (string, error) {
	raw, _ := ticket.Get("repo")
	if raw == nil {
		return "", nil
	}
	text, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("Ticket-Repo ist kein Text (%T)", raw)
	}
	return text, nil
}

// TeamForTicket entspricht agents.ticket_team: Team des Ticket-Repos, ohne
// Repo das erste Team. ok ist falsch, wenn es kein Team gibt.
func TeamForTicket(data *roster.Data, ticket *pyjson.Object) (Team, bool, error) {
	repo, err := ticketRepo(ticket)
	if err != nil {
		return Team{}, false, err
	}
	if repo == "" {
		return FirstTeam(data)
	}
	entry, err := data.TeamForRepo(repo)
	if err != nil {
		return Team{}, false, err
	}
	if !entry.Truthy() {
		return Team{}, false, nil
	}
	name, err := strOr(entry.Obj.GetOr("name"))
	if err != nil {
		return Team{}, false, err
	}
	team, err := TeamByName(data, name)
	if err != nil {
		return Team{}, false, err
	}
	return team, true, nil
}

// TeamForTicketStrict entspricht agents.team_for_ticket samt
// no_team_message.
func TeamForTicketStrict(data *roster.Data, ticket *pyjson.Object) (Team, error) {
	team, ok, err := TeamForTicket(data, ticket)
	if err != nil {
		return Team{}, err
	}
	if !ok {
		repo, err := ticketRepo(ticket)
		if err != nil {
			return Team{}, err
		}
		shown := repo
		if shown == "" {
			shown = "—"
		}
		return Team{}, &roster.Error{Msg: "Repo „" + shown + "“ gehört keinem Team; " +
			"heddle team edit <team> --repo " + shown + " --from mensch"}
	}
	return team, nil
}

// LegacyTeamName entspricht teams.legacy_team_name.
func LegacyTeamName(data *roster.Data) (string, error) {
	entry, ok := data.FirstTeam()
	if !ok {
		return "", nil
	}
	name, err := strOr(entry.Obj.GetOr("name"))
	if err != nil {
		return "", err
	}
	return name, nil
}

// KnownNames entspricht wake.known_names.
func KnownNames(data *roster.Data) (map[string]bool, error) {
	names := map[string]bool{}
	for _, name := range reserved {
		names[name] = true
	}
	if data == nil {
		return names, nil
	}
	expansion, err := data.Expansion()
	if err != nil {
		return nil, err
	}
	for _, entry := range expansion.Agents {
		if !entry.IsObject() {
			continue
		}
		name, err := strOr(entry.Obj.GetOr("name"))
		if err != nil {
			return nil, err
		}
		if name != "" {
			names[strings.ToLower(name)] = true
		}
	}
	all, err := teams(data)
	if err != nil {
		return nil, err
	}
	for _, team := range all {
		for _, agent := range team.Agents {
			if agent.Name != "" {
				names[strings.ToLower(agent.Name)] = true
			}
		}
	}
	return names, nil
}

// AgentInTeam entspricht agents.agent_in_team: der aufgelöste Agent oder ein
// Fehler mit den Mitgliedern.
func AgentInTeam(team Team, name string) (Agent, error) {
	members := make([]string, 0, len(team.Agents))
	for _, agent := range team.Agents {
		members = append(members, agent.Name)
		if agent.Name == name {
			return agent, nil
		}
	}
	listed := "leer"
	if len(members) > 0 {
		listed = strings.Join(members, ", ")
	}
	return Agent{}, &roster.Error{Msg: "Agent " + name + " gehört nicht zu Team " +
		team.Name + " (Mitglieder: " + listed + ")"}
}

// Status entspricht agents.status: Statuswort einer Session; ok ist falsch,
// wenn das Programm keins meldet.
func Status(row pyjson.Value) (string, bool, error) {
	raw := pyjson.Nil()
	if row.IsObject() {
		raw = row.Obj.GetOr("status")
	}
	if raw.IsObject() {
		raw = raw.Obj.GetOr("state")
	}
	if !raw.Truthy() {
		return "", false, nil
	}
	text, err := raw.PyStr()
	if err != nil {
		return "", false, err
	}
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return "", false, nil
	}
	return text, true, nil
}

// Busy entspricht agents.busy: ohne Statuswort gilt die Session als
// beschäftigt.
func Busy(row pyjson.Value) bool {
	word, ok, err := Status(row)
	if err != nil || !ok {
		return true
	}
	return word == "working" || word == "blocked"
}

// Running entspricht agents.running: heddle-* ohne Orchestratoren.
func Running(live map[string]pyjson.Value) map[string]pyjson.Value {
	rows := map[string]pyjson.Value{}
	for name, row := range live {
		if strings.HasPrefix(name, "heddle-") && !hc.IsOrchestrator(name) {
			rows[name] = row
		}
	}
	return rows
}

// tickets liest alle Tickets als geordnete Objekte.
func tickets(db *store.DB) ([]*pyjson.Object, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	out := make([]*pyjson.Object, 0, len(rows))
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		out = append(out, ticket)
	}
	return out, nil
}

// ClosedSessionNames entspricht agents.closed_session_names.
func ClosedSessionNames(db *store.DB) (map[string]bool, error) {
	rows, err := tickets(db)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, ticket := range rows {
		status, _ := ticket.Get("status")
		text, _ := status.(string)
		if text != "done" && text != "dropped" {
			continue
		}
		for _, session := range arrayOfField(ticket, "sessions") {
			name, _ := session.Get("name")
			if text, ok := name.(string); ok && text != "" {
				names[text] = true
			}
		}
	}
	return names, nil
}

// sessionTeams entspricht agents._session_teams.
func sessionTeams(db *store.DB, data *roster.Data) (map[string]string, error) {
	owners := map[string]string{}
	if data == nil {
		return owners, nil
	}
	rows, err := tickets(db)
	if err != nil {
		return nil, err
	}
	for _, ticket := range rows {
		team, ok, err := TeamForTicket(data, ticket)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, session := range arrayOfField(ticket, "sessions") {
			if name, ok := session.Get("name"); ok {
				if text, ok := name.(string); ok && text != "" {
					owners[text] = team.Name
				}
			}
		}
	}
	return owners, nil
}

// teamOf entspricht agents._team_of.
func teamOf(name string, row pyjson.Value, data *roster.Data, owners map[string]string) (string, error) {
	if row.IsObject() {
		labels := row.Obj.GetOr("labels")
		if labels.IsObject() {
			team := labels.Obj.GetOr("heddle.team")
			if team.Truthy() {
				return team.PyStr()
			}
		}
	}
	if owner, ok := owners[name]; ok {
		return owner, nil
	}
	if data != nil {
		all, err := teams(data)
		if err != nil {
			return "", err
		}
		best := ""
		for _, team := range all {
			if team.Name == "" {
				continue
			}
			if strings.HasPrefix(name, "heddle-"+team.Name+"-") && len(team.Name) > len(best) {
				best = team.Name
			}
		}
		if best != "" {
			return best, nil
		}
		return LegacyTeamName(data)
	}
	return "", nil
}

// Active entspricht agents.active: Sessions, die einen Platz belegen.
func Active(db *store.DB, data *roster.Data, live map[string]pyjson.Value, team *string) (map[string]pyjson.Value, error) {
	closed, err := ClosedSessionNames(db)
	if err != nil {
		return nil, err
	}
	owners, err := sessionTeams(db, data)
	if err != nil {
		return nil, err
	}
	rows := map[string]pyjson.Value{}
	for name, row := range Running(live) {
		if closed[name] || !Busy(row) {
			continue
		}
		if team != nil {
			owner, err := teamOf(name, row, data, owners)
			if err != nil {
				return nil, err
			}
			if owner != *team {
				continue
			}
		}
		rows[name] = row
	}
	return rows, nil
}

// AtLimit entspricht agents.at_limit: globales und Team-Limit erreicht?
func AtLimit(db *store.DB, data *roster.Data, live map[string]pyjson.Value, team Team) (bool, error) {
	limit := team.MaxSessions
	expansion, err := data.Expansion()
	if err != nil {
		return false, err
	}
	total := expansion.MaxSessionsTotal
	if total == 0 {
		total = limit
	}
	everything, err := Active(db, data, live, nil)
	if err != nil {
		return false, err
	}
	if len(everything) >= total {
		return true, nil
	}
	own, err := Active(db, data, live, &team.Name)
	if err != nil {
		return false, err
	}
	return len(own) >= limit, nil
}

// OrphanedOrchestrators entspricht agents.orchestrator_live ohne Team: läuft
// irgendein Orchestrator-Terminal?
func AnyOrchestrator(live map[string]pyjson.Value) bool {
	for name := range live {
		if hc.IsOrchestrator(name) {
			return true
		}
	}
	return false
}

// LiveOrchestrator entspricht agents.live_orchestrator.
func LiveOrchestrator(data *roster.Data, teamName string, live map[string]pyjson.Value) (string, pyjson.Value, bool) {
	for _, target := range data.OrchestratorTargets(teamName) {
		if row, ok := live[target]; ok {
			return target, row, true
		}
	}
	return "", pyjson.Nil(), false
}
