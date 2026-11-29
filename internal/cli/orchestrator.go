// `orchestrator start|stop|restart|status` – wie cli.cmd_orchestrator.
package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() { register("orchestrator", cmdOrchestrator) }

// cmdOrchestrator entspricht cli.cmd_orchestrator.
func cmdOrchestrator(args []string, env Env) error {
	p, err := parse(args, spec{
		switches: []string{"--json"},
		values:   []string{"--from"},
	})
	if err != nil || len(p.rest) < 1 || len(p.rest) > 2 {
		return errUsage
	}
	action := p.rest[0]
	if action != "start" && action != "stop" && action != "restart" && action != "status" {
		return errUsage
	}
	rawTeam := ""
	if len(p.rest) == 2 {
		rawTeam = p.rest[1]
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRoster(db)
	if err != nil {
		return wakeError(err)
	}
	team, err := resolveTeam(data, rawTeam)
	if err != nil {
		return wakeError(err)
	}
	if action == "status" {
		return orchestratorStatus(db, data, team, p.switches["--json"], env)
	}
	actor := ""
	if action == "restart" {
		actor = strings.TrimSpace(p.values["--from"])
		if actor == "" {
			return UserError{Msg: "--from NAME fehlt: wer schreibt?"}
		}
	}
	switch action {
	case "restart":
		return orchestratorRestart(db, data, team, actor, env)
	case "start":
		return orchestratorStart(db, data, team, env)
	default:
		return orchestratorStop(db, data, team, env)
	}
}

// resolveTeam entspricht cli._resolve_team.
func resolveTeam(data *roster.Data, raw string) (wake.Team, error) {
	if raw != "" {
		return wake.TeamByName(data, raw)
	}
	repo := ""
	if cwd, err := os.Getwd(); err == nil {
		if top, ok := reports.GitCheckout(cwd); ok {
			repo = top
		}
	}
	if repo != "" {
		entry, err := data.TeamForRepo(repo)
		if err != nil {
			return wake.Team{}, err
		}
		if entry.Truthy() {
			name, err := entry.Obj.GetOr("name").PyStr()
			if err != nil {
				return wake.Team{}, err
			}
			return wake.TeamByName(data, name)
		}
	}
	team, ok, err := wake.FirstTeam(data)
	if err != nil {
		return wake.Team{}, err
	}
	if !ok || team.Name == "" {
		return wake.Team{}, &roster.Error{Msg: "Kein Team im Roster; heddle team add …"}
	}
	return team, nil
}

// orchestratorStatus entspricht dem status-Zweig von cli.cmd_orchestrator.
func orchestratorStatus(db *store.DB, data *roster.Data, team wake.Team, jsonOut bool, env Env) error {
	state, err := orchestratorState(db, data, team)
	if err != nil {
		return wakeError(err)
	}
	start, _ := state.Get(START_KEY)
	failed := false
	if value, ok := start.(pyjson.Value); ok && value.IsObject() {
		failed = value.Obj.GetOr("state").Text == "failed"
	}
	liveValue, _ := state.Get("live")
	live := truthyLive(liveValue)
	if jsonOut {
		encoded, err := pyjson.Marshal(pyjson.ObjectValue(valueObjectOf(state)))
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "%s\n", encoded)
		return nil
	}
	name := team.Name
	if live {
		terminalValue, _ := state.Get("terminal")
		terminal := valueText(terminalValue)
		if failed {
			fmt.Fprintf(env.Stdout, "Orchestrator %s läuft (%s) · Start ohne Antwort\n",
				name, terminal)
			return nil
		}
		statusText := "ohne Status"
		if value, ok := state.Get("status"); ok {
			if text, ok := value.(pyjson.Value); ok && text.Truthy() {
				statusText = valueText(text)
			}
		}
		fmt.Fprintf(env.Stdout, "Orchestrator %s läuft (%s) · %s\n", name, terminal, statusText)
		return nil
	}
	text := "Orchestrator " + name + " läuft nicht"
	if failed {
		text += " · Start ohne Antwort"
	}
	fmt.Fprintln(env.Stdout, text)
	return nil
}

// START_KEY ist der JSON-Schlüssel des Startzustands in der Statusausgabe.
const START_KEY = "start"

// orchestratorState entspricht cli._orchestrator_state.
func orchestratorState(db *store.DB, data *roster.Data, team wake.Team) (*pyjson.Object, error) {
	targets := data.OrchestratorTargets(team.Name)
	actual := ""
	if len(targets) > 0 {
		actual = targets[0]
	}
	var row pyjson.Value
	hasRow := false
	rows, err := hc.Ls(false)
	if err != nil {
		rows = nil
	}
	for _, item := range rows {
		if !item.IsObject() {
			continue
		}
		name := item.Obj.GetOr("name")
		if name.Kind != pyjson.StringKind || !containsName(targets, name.Text) {
			continue
		}
		if item.Obj.GetOr("state").Kind != pyjson.StringKind ||
			item.Obj.GetOr("state").Text != "live" {
			continue
		}
		row = item
		hasRow = true
		actual = name.Text
	}
	var started any
	if hasRow {
		events, err := db.EventRows()
		if err != nil {
			return nil, err
		}
		for index := len(events) - 1; index >= 0; index-- {
			event := events[index]
			if !event.Kind.Valid || event.Kind.String != "orchestrator" {
				continue
			}
			target := ""
			if event.Target.Valid {
				target = event.Target.String
			}
			if target != "" && target != team.Name {
				continue
			}
			text := ""
			if event.Text.Valid {
				text = event.Text.String
			}
			matches := text == "gestartet" || text == "neu gestartet" ||
				strings.HasPrefix(text, "gestartet (") ||
				strings.HasPrefix(text, "neu gestartet (")
			if !matches {
				continue
			}
			if event.At.Valid {
				started = event.At.Int64
			}
			break
		}
	}
	terminal := pyjson.Nil()
	status := pyjson.Nil()
	if hasRow {
		terminal = row.Obj.GetOr("address")
		status = row.Obj.GetOr("status")
	}
	startedValue := pyjson.Nil()
	if started != nil {
		startedValue = pyjson.Value{Kind: pyjson.NumberKind,
			Text: fmt.Sprintf("%d", started.(int64))}
	}
	stateValue, err := wakeStartState(db, team)
	if err != nil {
		return nil, err
	}
	start := startValueOrNil(stateValue)
	return pyjson.New().
		Set("team", team.Name).
		Set("live", hasRow).
		Set("name", actual).
		Set("terminal", terminal).
		Set("status", status).
		Set("started_at", startedValue).
		Set("start", start), nil
}

// wakeStartState liest den Startzustand als `any`-Wert.
func wakeStartState(db *store.DB, team wake.Team) (pyjson.Value, error) {
	return wake.StartState(db, team)
}

// startValueOrNil wandelt den Startzustand in das Ausgabemodell.
func startValueOrNil(state pyjson.Value) pyjson.Value {
	if !state.IsObject() {
		return pyjson.Nil()
	}
	return state
}

// valueObjectOf wandelt ein Ausgabeobjekt in das geordnete Modell.
func valueObjectOf(object *pyjson.Object) *pyjson.ValueObject {
	out := pyjson.NewValueObject()
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		out.Set(key, orderedValue(value))
	}
	return out
}

// orderedValue wandelt einen `any`-Wert in das geordnete Modell.
func orderedValue(value any) pyjson.Value {
	switch typed := value.(type) {
	case string:
		return pyjson.String(typed)
	case int:
		return pyjson.Integer(typed)
	case int64:
		return pyjson.Value{Kind: pyjson.NumberKind, Text: fmt.Sprintf("%d", typed)}
	case bool:
		return pyjson.Boolean(typed)
	case pyjson.Value:
		return typed
	case nil:
		return pyjson.Nil()
	}
	return pyjson.Nil()
}

// truthyLive liest das live-Feld.
func truthyLive(value any) bool {
	if typed, ok := value.(bool); ok {
		return typed
	}
	return false
}

// valueText entspricht `str(value)` für die Statusausgabe.
func valueText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case pyjson.Value:
		switch typed.Kind {
		case pyjson.StringKind, pyjson.NumberKind:
			return typed.Text
		case pyjson.BoolKind:
			if typed.Flag {
				return "True"
			}
			return "False"
		}
	}
	return "None"
}

// orchestratorStart entspricht dem start-Zweig.
func orchestratorStart(db *store.DB, data *roster.Data, team wake.Team, env Env) error {
	message := ""
	warning := ""
	err := db.Locked(func(tx *store.Tx) error {
		live := quietLive()
		if name, _, ok := wake.LiveOrchestrator(data, team.Name, live); ok {
			return UserError{Msg: "Orchestrator läuft schon (" + name + ")"}
		}
		started, err := wake.StartOrchestrator(db, tx, data, team.Name)
		if err != nil {
			return err
		}
		warning = started.Warning
		text := "gestartet"
		if warning != "" {
			text += " (" + warning + ")"
		}
		if err := db.AppendEvent(tx, "orchestrator", "", "heddle", team.Name, text, ""); err != nil {
			return err
		}
		if err := config.RebuildIndex(db, tx); err != nil {
			return err
		}
		if err := wake.ClearStart(db, tx, team); err != nil {
			return err
		}
		message = "Orchestrator " + team.Name + " gestartet (" + started.Name + ")"
		return nil
	})
	if err != nil {
		return wakeError(err)
	}
	fmt.Fprintln(env.Stdout, message)
	if warning != "" {
		fmt.Fprintln(env.Stdout, warning)
	}
	return nil
}

// orchestratorStop entspricht dem stop-Zweig.
func orchestratorStop(db *store.DB, data *roster.Data, team wake.Team, env Env) error {
	message := ""
	err := db.Locked(func(tx *store.Tx) error {
		live := quietLive()
		name, _, ok := wake.LiveOrchestrator(data, team.Name, live)
		if !ok {
			message = "Orchestrator " + team.Name + " läuft nicht"
			return nil
		}
		hc.Kill(name)
		if err := db.AppendEvent(tx, "orchestrator", "", "heddle", team.Name, "beendet", ""); err != nil {
			return err
		}
		if err := config.RebuildIndex(db, tx); err != nil {
			return err
		}
		if err := wake.ClearStart(db, tx, team); err != nil {
			return err
		}
		message = "Orchestrator " + team.Name + " beendet"
		return nil
	})
	if err != nil {
		return wakeError(err)
	}
	fmt.Fprintln(env.Stdout, message)
	return nil
}

// orchestratorRestart entspricht dem restart-Zweig.
func orchestratorRestart(db *store.DB, data *roster.Data, team wake.Team, actor string, env Env) error {
	message := ""
	warning := ""
	err := db.Locked(func(tx *store.Tx) error {
		live := quietLive()
		for _, target := range data.OrchestratorTargets(team.Name) {
			if _, ok := live[target]; ok && !hc.Kill(target) {
				return UserError{Msg: "Orchestrator " + team.Name +
					" ließ sich nicht beenden (hc kill " + target + ")"}
			}
		}
		started, err := wake.StartOrchestrator(db, tx, data, team.Name)
		if err != nil {
			return err
		}
		warning = started.Warning
		text := "neu gestartet"
		if warning != "" {
			text += " (" + warning + ")"
		}
		if err := db.AppendEvent(tx, "orchestrator", "", actor, team.Name, text, ""); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "config", "", actor, "",
			"Orchestrator "+team.Name+" neu gestartet", ""); err != nil {
			return err
		}
		if err := config.RebuildIndex(db, tx); err != nil {
			return err
		}
		if err := wake.ClearStart(db, tx, team); err != nil {
			return err
		}
		message = "Orchestrator " + team.Name + " neu gestartet (" + started.Name + ")"
		return nil
	})
	if err != nil {
		return wakeError(err)
	}
	fmt.Fprintln(env.Stdout, message)
	if warning != "" {
		fmt.Fprintln(env.Stdout, warning)
	}
	return nil
}

// quietLive entspricht `hc.live()` mit leerer Menge im Fehlerfall.
func quietLive() map[string]pyjson.Value {
	live, err := hc.Live()
	if err != nil {
		return map[string]pyjson.Value{}
	}
	return live
}
