package roster

// Die Leseansicht des Rosters für `heddle roster`.

import (
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

// Payload liefert den kompletten Roster mit abgeleiteten Feldern. `live` sind
// die laufenden Terminals, darf aber leer sein.
func Payload(db *store.DB, d *Data, live map[string]Value) (Value, error) {
	expansion, err := d.Expansion()
	if err != nil {
		return Value{}, err
	}
	tickets, err := Tickets(db)
	if err != nil {
		return Value{}, err
	}
	openCounts := OpenTicketCounts(tickets)
	rows := []Value{}
	for _, entry := range expansion.Agents {
		name, err := entry.Obj.GetOr("name").ScalarText()
		if err != nil {
			return Value{}, err
		}
		role, err := orEmpty(entry.Obj.GetOr("role"))
		if err != nil {
			return Value{}, err
		}
		color, err := orEmpty(entry.Obj.GetOr("color"))
		if err != nil {
			return Value{}, err
		}
		teams, err := stringsOf(entry.Obj.GetOr("teams"))
		if err != nil {
			return Value{}, err
		}
		argv, err := stringsOf(entry.Obj.GetOr("argv"))
		if err != nil {
			return Value{}, err
		}
		prompt, err := entry.Obj.GetOr("prompt").ScalarText()
		if err != nil {
			return Value{}, err
		}
		program, model, flags := SplitArgv(argv)
		sessions, err := agentSessions(name, live)
		if err != nil {
			return Value{}, err
		}
		rows = append(rows, Fields(
			"name", String(name),
			"role", String(role),
			"color", String(color),
			"teams", StringList(teams),
			"argv", StringList(argv),
			"prompt", String(prompt),
			"program", String(program),
			"model", String(model),
			"flags", StringList(flags),
			"open_tickets", Integer(openCounts[name]),
			"sessions", List(sessions),
		))
	}
	blueprints, err := d.BlueprintRows()
	if err != nil {
		return Value{}, err
	}
	teams, err := d.TeamRows()
	if err != nil {
		return Value{}, err
	}
	fabrics, err := d.FabricRows(nil, false)
	if err != nil {
		return Value{}, err
	}
	return Fields(
		"path", String("heddle.db/config.roster"),
		"max_sessions", Integer(expansion.MaxSessions),
		"max_sessions_total", Integer(expansion.MaxSessionsTotal),
		"max_verify", Integer(expansion.MaxVerify),
		"reviewer", String(expansion.Reviewer),
		"orchestrator", Fields(
			"argv", StringList(expansion.Orchestrator.Argv),
			"prompt", String(expansion.Orchestrator.Prompt),
		),
		"team", expansion.Team,
		"agents", List(rows),
		"blueprints", List(blueprints),
		"teams", List(teams),
		"fabrics", List(fabrics),
	), nil
}

// agentSessions liefert die Terminals eines Agenten.
func agentSessions(name string, live map[string]Value) ([]Value, error) {
	prefix := "heddle-" + strings.ToLower(name) + "-"
	rows := []Value{}
	for terminal, row := range live {
		matched := strings.HasPrefix(terminal, prefix)
		if !matched {
			label, err := agentLabel(row)
			if err != nil {
				return nil, err
			}
			matched = label == name
		}
		if !matched {
			continue
		}
		address := Value{Kind: NullKind}
		status := Value{Kind: NullKind}
		if row.IsObject() {
			address = row.Obj.GetOr("address")
			status = row.Obj.GetOr("status")
		}
		if !address.IsTruthy() {
			address = String(terminal)
		}
		rows = append(rows, Fields(
			"name", String(terminal),
			"terminal", address,
			"status", status,
		))
	}
	sort.Slice(rows, func(left, right int) bool {
		return rows[left].Obj.At("name").Text < rows[right].Obj.At("name").Text
	})
	return rows, nil
}

// agentLabel liest `heddle.agent` aus den Labels.
func agentLabel(row Value) (string, error) {
	if !row.IsObject() {
		return "", nil
	}
	labels := row.Obj.GetOr("labels")
	if !labels.IsObject() {
		return "", nil
	}
	value := labels.Obj.GetOr("heddle.agent")
	if !value.IsTruthy() {
		return "", nil
	}
	return value.ScalarText()
}
