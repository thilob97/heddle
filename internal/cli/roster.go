package cli

// `roster` und `agents`: Leseansichten des Rosters samt laufender Sessions.

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/roster"
)

func init() {
	register("roster", cmdRoster)
	register("agents", cmdAgents)
}

// rosterUserError macht Roster-Fehler zu „Fehler: …“; alles andere (etwa eine
// Weitergabe) bleibt unverändert.
func rosterUserError(err error) error {
	var reported *roster.Error
	if errors.As(err, &reported) {
		return UserError{Msg: reported.Msg}
	}
	return err
}

// padRune füllt rechts auf; die Python-CLI zählt Zeichen, nicht Bytes.
func padRune(text string, width int) string {
	count := utf8.RuneCountInString(text)
	if count >= width {
		return text
	}
	return text + strings.Repeat(" ", width-count)
}

// number liest eine Zahl aus einem selbst gebauten Payload.
func number(value roster.Value) int {
	parsed, err := strconv.Atoi(value.Text)
	if err != nil {
		return 0
	}
	return parsed
}

// textValue entspricht str(wert) für die Textausgabe.
func textValue(value roster.Value) string {
	text, err := value.PyStr()
	if err != nil {
		return ""
	}
	return text
}

// strictText entspricht str(wert) für Textfelder. Objekte und Listen würde
// Python in eigener Syntax ausgeben; solche Werte gehen an die Python-CLI.
func strictText(value roster.Value) (string, error) {
	if value.Kind == roster.ObjectKind || value.Kind == roster.ArrayKind {
		return "", errDelegate
	}
	return value.PyStr()
}

// rawStatusText entspricht `status or 'ohne Status'` bei den rohen
// Statuswerten aus `hc ls`.
func rawStatusText(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "ohne Status", nil
	}
	return value.PyStr()
}

// statusWord entspricht `statuswort or 'ohne Status'`.
func statusWord(value roster.Value) string {
	if !value.Truthy() {
		return "ohne Status"
	}
	return value.Text
}

// stringList liest eine Liste von Strings aus einem Payload.
func stringList(value roster.Value) []string {
	items := make([]string, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, textValue(item))
	}
	return items
}

func cmdRoster(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	payload, err := roster.Payload(db, data, roster.LiveQuiet())
	if err != nil {
		return rosterUserError(err)
	}
	if p.switches["--json"] {
		return roster.WriteJSON(env.Stdout, payload)
	}
	fields := payload.Obj
	reviewer := textValue(fields.GetOr("reviewer"))
	if reviewer == "" {
		reviewer = "—"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Roster: %s · höchstens %d Sessions · Prüfer %s\n",
		textValue(fields.GetOr("path")), number(fields.GetOr("max_sessions")), reviewer)
	for _, item := range fields.GetOr("agents").Items {
		program := textValue(item.Obj.GetOr("program"))
		if program == "" {
			program = "—"
		}
		if model := textValue(item.Obj.GetOr("model")); model != "" {
			program = program + " (" + model + ")"
		}
		sessions := []string{}
		for _, row := range item.Obj.GetOr("sessions").Items {
			status, err := rawStatusText(row.Obj.GetOr("status"))
			if err != nil {
				return errDelegate
			}
			name, err := strictText(row.Obj.GetOr("name"))
			if err != nil {
				return err
			}
			terminal, err := strictText(row.Obj.GetOr("terminal"))
			if err != nil {
				return err
			}
			sessions = append(sessions, fmt.Sprintf("%s (%s, %s)", name, terminal, status))
		}
		if len(sessions) == 0 {
			sessions = []string{"läuft nicht"}
		}
		fmt.Fprintf(&out, "%s %s %s %s offen %d · %s\n",
			padRune(textValue(item.Obj.GetOr("name")), 10),
			padRune(textValue(item.Obj.GetOr("role")), 10),
			padRune(textValue(item.Obj.GetOr("color")), 4),
			padRune(program, 28),
			number(item.Obj.GetOr("open_tickets")),
			strings.Join(sessions, ", "))
	}
	program := strings.Join(stringList(fields.GetOr("orchestrator").Obj.GetOr("argv")), " ")
	if program == "" {
		program = "kein Programm"
	}
	fmt.Fprintln(&out, "Orchestrator: "+program)
	_, err = io.WriteString(env.Stdout, out.String())
	return err
}

// agentSession ist eine Session, wie `fab agents` sie zeigt.
type agentSession struct {
	Ticket   string // leer bei Terminals ohne Ticket
	Agent    roster.Value
	Name     roster.Value
	Terminal roster.Value
	Live     bool
	Status   roster.Value // Statuswort oder null
	started  float64      // nur für den Vergleich je Terminal
}

// value baut die JSON-Form der Session.
func (s agentSession) value() roster.Value {
	ticket := roster.Nil()
	if s.Ticket != "" {
		ticket = roster.String(s.Ticket)
	}
	return roster.Fields(
		"ticket", ticket,
		"agent", s.Agent,
		"name", s.Name,
		"terminal", s.Terminal,
		"live", roster.Boolean(s.Live),
		"status", s.Status,
	)
}

// sessionKey entspricht `session.get("name") or session.get("terminal")`.
func sessionKey(data roster.Value) (string, bool, error) {
	key := data.Obj.GetOr("name")
	if !key.Truthy() {
		key = data.Obj.GetOr("terminal")
	}
	if !key.Truthy() {
		return "", false, nil
	}
	if key.Kind != roster.StringKind {
		return "", false, errDelegate
	}
	return key.Text, true, nil
}

// startedAt entspricht `session.get("started_at") or 0`.
func startedAt(data roster.Value) (float64, error) {
	value := data.Obj.GetOr("started_at")
	if !value.Truthy() {
		return 0, nil
	}
	if value.Kind != roster.NumberKind {
		return 0, errDelegate
	}
	seconds, err := strconv.ParseFloat(value.Text, 64)
	if err != nil {
		return 0, errDelegate
	}
	return seconds, nil
}

// mergeTicketSessions entspricht der Zusammenführung je Ticket: pro Terminal
// gewinnt der jüngste Eintrag.
func mergeTicketSessions(sessions []roster.Session, live map[string]roster.Value) ([]*agentSession, error) {
	rows := []*agentSession{}
	index := map[string]int{}
	group := ""
	reset := func() {
		index = map[string]int{}
	}
	for _, session := range sessions {
		if session.Ticket != group {
			group = session.Ticket
			reset()
		}
		key, ok, err := sessionKey(session.Data)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		fresh, err := startedAt(session.Data)
		if err != nil {
			return nil, err
		}
		name := session.Data.Obj.GetOr("name")
		terminal := session.Data.Obj.GetOr("terminal")
		agent := session.Data.Obj.GetOr("agent")
		_, isLive := live[key]
		status := roster.Nil()
		if isLive {
			word, ok, err := roster.SessionStatus(live[key])
			if err != nil {
				return nil, err
			}
			if ok {
				status = roster.String(word)
			}
		}
		row := &agentSession{
			Ticket:   session.Ticket,
			Agent:    agent,
			Name:     name,
			Terminal: terminal,
			Live:     isLive,
			Status:   status,
			started:  fresh,
		}
		position, known := index[key]
		if known {
			if fresh < rows[position].started {
				continue
			}
			rows[position] = row
			continue
		}
		index[key] = len(rows)
		rows = append(rows, row)
	}
	return rows, nil
}

func cmdAgents(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	expansion, err := data.Expansion()
	if err != nil {
		return rosterUserError(err)
	}
	live, err := roster.Live()
	if err != nil {
		return err // HcError: dieselbe Meldung wie die Python-CLI
	}
	sessions, err := roster.Sessions(db)
	if err != nil {
		return err
	}
	rows, err := mergeTicketSessions(sessions, live)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, row := range rows {
		if row.Name.Kind == roster.StringKind {
			known[row.Name.Text] = true
		}
	}
	running := map[string]roster.Value{}
	runningNames := []string{}
	for name, row := range live {
		if !strings.HasPrefix(name, "fab-") || roster.IsOrchestrator(name) {
			continue
		}
		running[name] = row
		runningNames = append(runningNames, name)
	}
	sort.Strings(runningNames)
	for _, name := range runningNames {
		if known[name] {
			continue
		}
		row := running[name]
		agent := roster.Nil()
		if row.IsObject() {
			if labels := row.Obj.GetOr("labels"); labels.IsObject() {
				if label := labels.Obj.GetOr("fab.agent"); label.Truthy() {
					agent = label
				}
			}
		}
		if !agent.Truthy() {
			for _, item := range expansion.Agents {
				candidate := textValue(item.Obj.GetOr("name"))
				if strings.HasPrefix(name, "fab-"+candidate+"-") || strings.Contains(name, "-"+candidate+"-") {
					agent = roster.String(candidate)
					break
				}
			}
		}
		terminal := roster.Nil()
		if row.IsObject() {
			terminal = row.Obj.GetOr("address")
		}
		status := roster.Nil()
		word, ok, err := roster.SessionStatus(row)
		if err != nil {
			return err
		}
		if ok {
			status = roster.String(word)
		}
		rows = append(rows, &agentSession{
			Agent:    agent,
			Name:     roster.String(name),
			Terminal: terminal,
			Live:     true,
			Status:   status,
		})
	}
	runningByAgent := map[string][]roster.Value{}
	for _, item := range expansion.Agents {
		name := textValue(item.Obj.GetOr("name"))
		seen := map[string]bool{}
		entries := []roster.Value{}
		for _, row := range rows {
			if row.Agent.Kind != roster.StringKind || row.Agent.Text != name {
				continue
			}
			if _, ok := running[textValue(row.Name)]; !ok {
				continue
			}
			key := textValue(row.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			entries = append(entries, row.value())
		}
		runningByAgent[name] = entries
	}
	first, hasTeam := data.FirstTeam()
	if p.switches["--json"] {
		state := roster.OrchestratorState{Terminal: roster.Nil()}
		if hasTeam {
			state, err = roster.OrchestratorStatus(data, first)
			if err != nil {
				return rosterUserError(err)
			}
		}
		name := roster.Nil()
		teamName := roster.Nil()
		if hasTeam {
			name = roster.String(state.Name)
			teamName = roster.String(state.Team)
		}
		agents := []roster.Value{}
		for _, item := range expansion.Agents {
			agentName := textValue(item.Obj.GetOr("name"))
			agents = append(agents, roster.Fields(
				"name", roster.String(agentName),
				"role", roster.String(textValue(item.Obj.GetOr("role"))),
				"color", roster.String(textValue(item.Obj.GetOr("color"))),
				"teams", roster.StringList(stringList(item.Obj.GetOr("teams"))),
				"running", roster.List(runningByAgent[agentName]),
			))
		}
		sessionValues := []roster.Value{}
		for _, row := range rows {
			if row.Live {
				sessionValues = append(sessionValues, row.value())
			}
		}
		payload := roster.Fields(
			"max_sessions", roster.Integer(expansion.MaxSessions),
			"reviewer", roster.String(expansion.Reviewer),
			"orchestrator", roster.Fields(
				"name", name,
				"team", teamName,
				"live", roster.Boolean(state.Live),
				"terminal", state.Terminal,
			),
			"agents", roster.List(agents),
			"sessions", roster.List(sessionValues),
		)
		return roster.WriteJSON(env.Stdout, payload)
	}
	reviewer := expansion.Reviewer
	if reviewer == "" {
		reviewer = "—"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Roster: %s · höchstens %d Sessions · Prüferin %s\n",
		"fabric.db/config.roster", expansion.MaxSessions, reviewer)
	for _, item := range expansion.Agents {
		name := textValue(item.Obj.GetOr("name"))
		mine := []string{}
		for _, row := range rows {
			if row.Agent.Kind != roster.StringKind || row.Agent.Text != name {
				continue
			}
			terminal, err := strictText(row.Terminal)
			if err != nil {
				return err
			}
			sessionName, err := strictText(row.Name)
			if err != nil {
				return err
			}
			ticket := "—"
			if row.Ticket != "" {
				ticket = row.Ticket
			}
			if row.Live {
				mine = append(mine, fmt.Sprintf("%s (%s, %s, %s)",
					sessionName, terminal, ticket, statusWord(row.Status)))
				continue
			}
			mine = append(mine, fmt.Sprintf("%s (%s, %s) · beendet",
				sessionName, terminal, ticket))
		}
		if len(mine) == 0 {
			mine = []string{"läuft nicht"}
		}
		teams := stringList(item.Obj.GetOr("teams"))
		teamsText := "—"
		if len(teams) > 0 {
			teamsText = strings.Join(teams, ", ")
		}
		fmt.Fprintf(&out, "%s %s %s %s · Teams: %s\n",
			padRune(name, 10),
			padRune(textValue(item.Obj.GetOr("role")), 10),
			padRune(textValue(item.Obj.GetOr("color")), 4),
			strings.Join(mine, ", "),
			teamsText)
	}
	state := roster.OrchestratorState{Terminal: roster.Nil()}
	if hasTeam {
		state, err = roster.OrchestratorStatus(data, first)
		if err != nil {
			return rosterUserError(err)
		}
	}
	if state.Live {
		fmt.Fprintf(&out, "Orchestrator: läuft (%s)\n", textValue(state.Terminal))
	} else {
		fmt.Fprintln(&out, "Orchestrator: läuft nicht")
	}
	_, err = io.WriteString(env.Stdout, out.String())
	return err
}
