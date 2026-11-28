// Die schreibenden Autopilot-Aktionen und `alarm ack` aus cli.cmd_autopilot
// bzw. cmd_alarm.
package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/ops"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// autopilotStart entspricht dem start-Zweig von cmd_autopilot.
func autopilotStart(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--until"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	until := "done"
	if value, ok := p.values["--until"]; ok {
		until = value
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	result, err := ops.Start(db, until, cwd)
	if err != nil {
		return wakeError(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	}); err != nil {
		return wakeError(err)
	}
	fmt.Fprintf(env.Stdout, "Autopilot gestartet in %s (bis %s)\n", result.Repo, until)
	return nil
}

// autopilotStop entspricht dem stop-Zweig.
func autopilotStop(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := ops.Stop(db); err != nil {
		return wakeError(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	}); err != nil {
		return wakeError(err)
	}
	fmt.Fprintln(env.Stdout, "Autopilot gestoppt")
	return nil
}

// autopilotResume entspricht dem resume-Zweig.
func autopilotResume(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	outcome, err := ops.Resume(db)
	if err != nil {
		return wakeError(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	}); err != nil {
		return wakeError(err)
	}
	switch outcome {
	case "resumed":
		fmt.Fprintln(env.Stdout, "Autopilot fortgesetzt")
	case "not-paused":
		fmt.Fprintln(env.Stdout, "Autopilot: nichts pausiert, Status bleibt")
	default:
		fmt.Fprintln(env.Stdout, "Autopilot: kein Status, nichts fortgesetzt")
	}
	return nil
}

// alarmAck entspricht dem ack-Zweig von cmd_alarm.
func alarmAck(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	acked, state, err := ops.AlarmAck(db)
	if err != nil {
		return wakeError(err)
	}
	if p.switches["--json"] {
		payload := pyjson.New().Set("acked", acked)
		for _, key := range state.Keys() {
			value, _ := state.Get(key)
			payload.Set(key, value)
		}
		text, err := pyjson.Marshal(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(text))
		return nil
	}
	if len(acked) > 0 {
		names := make([]string, 0, len(acked))
		for _, value := range acked {
			names = append(names, pyValue(value))
		}
		fmt.Fprintln(env.Stdout, "Quittiert: "+strings.Join(names, ", "))
		return nil
	}
	fmt.Fprintln(env.Stdout, "Kein Alarm.")
	return nil
}
