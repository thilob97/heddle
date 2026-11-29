package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/pyjson"
)

func init() {
	register("autopilot", cmdAutopilot)
	register("alarm", cmdAlarm)
}

// cmdAutopilot: `autopilot status|log [--json]`, start|stop|resume und die
// interne Schleife `run` (autopilot_run.go).
func cmdAutopilot(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "status":
		p, err := parse(args[1:], spec{switches: []string{"--json"}})
		if err != nil || len(p.rest) > 0 {
			return errUsage
		}
		return autopilotStatus(env, p)
	case "log":
		p, err := parse(args[1:], spec{switches: []string{"--json"}, values: []string{"--limit"}})
		if err != nil || len(p.rest) > 0 {
			return errUsage
		}
		limit := 200
		if value, ok := p.values["--limit"]; ok {
			number, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return errUsage
			}
			limit = number
		}
		return autopilotLog(env, p, limit)
	case "start":
		return autopilotStart(args[1:], env)
	case "stop":
		return autopilotStop(args[1:], env)
	case "resume":
		return autopilotResume(args[1:], env)
	case "run":
		return autopilotRun(args[1:], env)
	}
	return errUsage
}

// autopilotStatus entspricht cmd_autopilot für die Aktion `status`.
func autopilotStatus(env Env, p parsed) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	state, err := index.AutopilotState(db)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := pyjson.MarshalString(state)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	status, _ := state.Get("state")
	if !truthyValue(status) {
		fmt.Fprintln(env.Stdout, "Autopilot: kein Status (nicht gestartet)")
		return nil
	}
	live := "nicht aktiv"
	if autopilotLive() {
		live = "läuft"
	}
	reason := ""
	if value, _ := state.Get("reason"); truthyValue(value) {
		reason = " · " + pyValue(value)
	}
	end := "offen"
	if value, _ := state.Get("end"); truthyValue(value) {
		end = pyValue(value)
	}
	fmt.Fprintf(env.Stdout, "Autopilot: %s%s · Ende %s · %s\n", pyValue(status), reason, end, live)
	if value, _ := state.Get("last_action"); truthyValue(value) {
		fmt.Fprintln(env.Stdout, "Zuletzt: "+pyValue(value))
	}
	return nil
}

// autopilotLog entspricht cmd_autopilot für die Aktion `log`.
func autopilotLog(env Env, p parsed, limit int) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.AutopilotLogRows(&limit)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		items := make(pyjson.Array, 0, len(rows))
		for _, row := range rows {
			var at any
			if row.At.Valid {
				at = row.At.Int64
			}
			items = append(items, pyjson.New().
				Set("id", row.ID).
				Set("at", at).
				Set("line", row.Line))
		}
		text, err := pyjson.MarshalString(items)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	for _, row := range rows {
		fmt.Fprintln(env.Stdout, row.Line)
	}
	return nil
}

// cmdAlarm: `alarm status|ack [--json]`.
func cmdAlarm(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	if args[0] == "ack" {
		return alarmAck(args[1:], env)
	}
	if args[0] != "status" {
		return errUsage
	}
	p, err := parse(args[1:], spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	state, err := index.AlarmStatus(db, now)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := pyjson.MarshalString(state)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	active, _ := state.Get("active")
	if !truthyValue(active) {
		fmt.Fprintln(env.Stdout, "Kein Alarm.")
		return nil
	}
	alarms, _ := state.Get("alarms")
	if array, ok := alarms.(pyjson.Array); ok {
		for _, value := range array {
			alarm, _ := value.(*pyjson.Object)
			text, _ := alarm.Get("text")
			fmt.Fprintln(env.Stdout, pyValue(text))
		}
	}
	return nil
}

// autopilotLive entspricht autopilot.is_live: Läuft das Terminal
// `autopilot`? Fehlt `hc` oder antwortet es nicht, gilt es als nicht aktiv.
func autopilotLive() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	output, err := proc.CommandContext(ctx, "hc", "ls", "--json").Output()
	if err != nil {
		return false
	}
	parsed, err := pyjson.Parse(output)
	if err != nil {
		return false
	}
	object, ok := parsed.(*pyjson.Object)
	if !ok {
		return false
	}
	terminals, _ := object.Get("terminals")
	array, ok := terminals.(pyjson.Array)
	if !ok {
		return false
	}
	for _, value := range array {
		row, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		name, _ := row.Get("name")
		state, _ := row.Get("state")
		if text, ok := name.(string); ok && text == "autopilot" && pyValue(state) == "live" {
			return true
		}
	}
	return false
}

// truthyValue bildet Pythons Wahrheitswert für Statusfelder ab.
func truthyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	}
	return true
}

// pyValue entspricht str() für die Statusausgabe.
func pyValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return pyjson.Float(typed)
	}
	return ""
}
