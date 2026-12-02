// Die schreibenden Autopilot-Aktionen und `alarm ack`.
package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/ops"
	"github.com/thilob97/heddle/internal/store"
)

// autopilotStart startet den Autopiloten bis `--until` und baut das Lesemodell neu.
func autopilotStart(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--until", "--repo"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	until := "done"
	if value, ok := p.values["--until"]; ok {
		until = value
	}
	repo := p.values["--repo"]
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	result, err := ops.Start(db, until, cwd, repo)
	if err != nil {
		return wakeError(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	}); err != nil {
		return wakeError(err)
	}
	if result.Team != "" {
		fmt.Fprintf(env.Stdout,
			"Autopilot gestartet in %s (bis %s; %s ist kein Git-Repository, Repo aus Team %s)\n",
			result.Repo, until, cwd, result.Team)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Autopilot gestartet in %s (bis %s)\n", result.Repo, until)
	return nil
}

// autopilotStop entspricht dem stop-Zweig.
func autopilotStop(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) > 0 {
		return errUsage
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
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := ops.Resume(db)
	if err != nil {
		return wakeError(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	}); err != nil {
		return wakeError(err)
	}
	switch result.Outcome {
	case ops.ResumeResumed:
		fmt.Fprintln(env.Stdout, "Autopilot fortgesetzt")
	case ops.ResumeAlreadyRunning:
		fmt.Fprintln(env.Stdout, "Autopilot läuft bereits; nichts pausiert")
	case ops.ResumeRestarted:
		fmt.Fprintf(env.Stdout, "Autopilot war nicht aktiv, neu gestartet in %s\n", result.Repo)
	case ops.ResumeNotRunning:
		fmt.Fprintf(env.Stdout,
			"Autopilot ist nicht gestartet (%s); heddle autopilot start --repo PFAD\n", result.Reason)
	default:
		fmt.Fprintln(env.Stdout, "Autopilot: kein Status, nichts fortgesetzt")
	}
	return nil
}

// alarmAck quittiert die Alarme und gibt den neuen Status aus.
func alarmAck(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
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
		payload := jsonv.New().Set("acked", acked)
		for _, key := range state.Keys() {
			value, _ := state.Get(key)
			payload.Set(key, value)
		}
		text, err := jsonv.Marshal(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(text))
		return nil
	}
	if len(acked) > 0 {
		names := make([]string, 0, len(acked))
		for _, value := range acked {
			names = append(names, displayText(value))
		}
		fmt.Fprintln(env.Stdout, "Quittiert: "+strings.Join(names, ", "))
		return nil
	}
	fmt.Fprintln(env.Stdout, "Kein Alarm.")
	return nil
}
