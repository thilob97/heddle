package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/toolpath"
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

// autopilotStatus gibt den gespeicherten Autopilot-Status aus, als JSON oder Text.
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
		text, err := jsonv.MarshalString(state)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	status, _ := state.Get("state")
	if !isSet(status) {
		fmt.Fprintln(env.Stdout, "Autopilot: kein Status (nicht gestartet)")
		return nil
	}
	live := "nicht aktiv"
	if autopilotLive() {
		live = "läuft"
	}
	reason := ""
	if value, _ := state.Get("reason"); isSet(value) {
		reason = " · " + displayText(value)
	}
	end := "offen"
	if value, _ := state.Get("end"); isSet(value) {
		end = displayText(value)
	}
	fmt.Fprintf(env.Stdout, "Autopilot: %s%s · Ende %s · %s\n", displayText(status), reason, end, live)
	if value, _ := state.Get("last_action"); isSet(value) {
		fmt.Fprintln(env.Stdout, "Zuletzt: "+displayText(value))
	}
	return nil
}

// autopilotLog gibt die letzten Autopilot-Protokollzeilen aus, als JSON oder Text.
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
		items := make(jsonv.Array, 0, len(rows))
		for _, row := range rows {
			var at any
			if row.At.Valid {
				at = row.At.Int64
			}
			items = append(items, jsonv.New().
				Set("id", row.ID).
				Set("at", at).
				Set("line", row.Line))
		}
		text, err := jsonv.MarshalString(items)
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
		text, err := jsonv.MarshalString(state)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	active, _ := state.Get("active")
	if !isSet(active) {
		fmt.Fprintln(env.Stdout, "Kein Alarm.")
		return nil
	}
	alarms, _ := state.Get("alarms")
	if array, ok := alarms.(jsonv.Array); ok {
		for _, value := range array {
			alarm, _ := value.(*jsonv.Object)
			text, _ := alarm.Get("text")
			fmt.Fprintln(env.Stdout, displayText(text))
		}
	}
	return nil
}

// autopilotLive prüft, ob das Terminal `autopilot` läuft. Fehlt `hc` oder
// antwortet es nicht, gilt es als nicht aktiv.
func autopilotLive() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	output, err := proc.CommandContext(ctx, toolpath.Resolve(toolpath.Hc), "ls", "--json").Output()
	if err != nil {
		return false
	}
	parsed, err := jsonv.Parse(output)
	if err != nil {
		return false
	}
	object, ok := parsed.(*jsonv.Object)
	if !ok {
		return false
	}
	terminals, _ := object.Get("terminals")
	array, ok := terminals.(jsonv.Array)
	if !ok {
		return false
	}
	for _, value := range array {
		row, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		name, _ := row.Get("name")
		state, _ := row.Get("state")
		if text, ok := name.(string); ok && text == "autopilot" && displayText(state) == "live" {
			return true
		}
	}
	return false
}

// displayText gibt einen Statuswert als Text aus.
func displayText(value any) string {
	text, err := scalarText(value)
	if err != nil {
		return ""
	}
	return text
}
