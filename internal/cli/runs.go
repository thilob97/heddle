package cli

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("runs", cmdRuns)
	register("run", cmdRun)
}

// cmdRuns: `runs [--ticket ID] [--json]` – wie cli.cmd_runs.
func cmdRuns(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--ticket"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	var ticket *string
	if value, ok := p.values["--ticket"]; ok {
		ticket = &value
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.PipelineRunList(ticket)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		items := make(pyjson.Array, 0, len(rows))
		for _, row := range rows {
			items = append(items, runObject(row))
		}
		text, err := pyjson.MarshalString(items)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(rows) == 0 {
		fmt.Fprintln(env.Stdout, "Keine Läufe.")
		return nil
	}
	for _, row := range rows {
		fmt.Fprintln(env.Stdout, runLine(row))
	}
	return nil
}

// cmdRun: `run show LAUF [--step NAME] [--json]` und `run rerun LAUF`.
func cmdRun(args []string, env Env) error {
	if len(args) > 0 && args[0] == "rerun" {
		return runRerun(args[1:], env)
	}
	if len(args) == 0 || args[0] != "show" {
		return errDelegate
	}
	p, err := parse(args[1:], spec{switches: []string{"--json"}, values: []string{"--step"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	runID, err := runNumber(p.rest[0])
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	run, ok, err := db.PipelineRunLoad(runID)
	if err != nil {
		return err
	}
	if !ok {
		return UserError{fmt.Sprintf("Pipeline-Lauf %d existiert nicht", runID)}
	}
	steps, err := db.PipelineSteps(runID)
	if err != nil {
		return err
	}
	if name, ok := p.values["--step"]; ok {
		filtered := make([]store.Step, 0, len(steps))
		for _, step := range steps {
			if step.Name.Valid && step.Name.String == name {
				filtered = append(filtered, step)
			}
		}
		if len(filtered) == 0 {
			names := make([]string, 0, len(steps))
			for _, step := range steps {
				names = append(names, step.Name.String)
			}
			available := strings.Join(names, ", ")
			if available == "" {
				available = "—"
			}
			return UserError{fmt.Sprintf("Unbekannter Schritt %s; vorhanden: %s",
				pyjson.Repr(name), available)}
		}
		steps = filtered
	}
	if p.switches["--json"] {
		items := make(pyjson.Array, 0, len(steps))
		for _, step := range steps {
			items = append(items, stepObject(step))
		}
		payload := pyjson.New().Set("run", runObject(run)).Set("steps", items)
		text, err := pyjson.MarshalString(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	fmt.Fprintln(env.Stdout, runHeader(run))
	if run.Reason != "" {
		fmt.Fprintln(env.Stdout, "Grund: "+run.Reason)
	}
	for _, step := range steps {
		fmt.Fprintf(env.Stdout, "[%d] %s · %s · Exit %s · %s ms\n",
			step.Position+1, stepText(step.Name), stepText(step.State),
			intText(step.ExitCode), intText(step.DurationMS))
		if stdout := strings.TrimSpace(stepText(step.Stdout)); stdout != "" {
			fmt.Fprintln(env.Stdout, strings.TrimRightFunc(stepText(step.Stdout), unicode.IsSpace))
		}
		if stderr := strings.TrimSpace(stepText(step.Stderr)); stderr != "" {
			fmt.Fprintln(env.Stdout, strings.TrimRightFunc(stepText(step.Stderr), unicode.IsSpace))
		}
	}
	return nil
}

// runRerun entspricht cli.cmd_run für `rerun`.
func runRerun(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	old, err := runNumber(p.rest[0])
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := pipeline.Rerun(db, old, nil, env.Stderr)
	if err != nil {
		return asUserError(err)
	}
	if err := rebuildIndex(db); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Lauf #%d → #%d: %s (Exit %d)\n",
		old, result.RunID, result.State, result.Code)
	if result.State != "pass" {
		return ExitError{Code: 1}
	}
	return nil
}

// runNumber entspricht cli._run_number.
func runNumber(raw string) (int64, error) {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "#") {
		text = text[1:]
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil || text == "" || strings.ContainsAny(text, "+-") {
		return 0, UserError{fmt.Sprintf("Ungültige Laufnummer %s; Beispiel: 12 oder #12",
			pyjson.Repr(raw))}
	}
	return value, nil
}

func runStateWord(state string) string {
	if state == "queued" {
		return "Warteschlange"
	}
	return state
}

func runLine(run store.Run) string {
	return fmt.Sprintf("#%d · %s · %s · %s · %s · %s ms",
		run.ID, run.Trigger, runStateWord(run.State),
		orDash(runFieldString(run.Ticket)),
		truncateText(orDash(runFieldString(run.Head)), 8),
		intText(run.DurationMS))
}

// runHeader entspricht cli._run_line („Lauf #…“).
func runHeader(run store.Run) string {
	return "Lauf " + runLine(run)
}

func runObject(run store.Run) *pyjson.Object {
	return pyjson.New().
		Set("id", run.ID).
		Set("ticket", runFieldString(run.Ticket)).
		Set("repo", runFieldString(run.Repo)).
		Set("worktree", runFieldString(run.Worktree)).
		Set("branch", runFieldString(run.Branch)).
		Set("head", runFieldString(run.Head)).
		Set("trigger", run.Trigger).
		Set("state", run.State).
		Set("started_at", runFieldInt(run.StartedAt)).
		Set("duration_ms", runFieldInt(run.DurationMS)).
		Set("reason", run.Reason)
}

func stepObject(step store.Step) *pyjson.Object {
	return pyjson.New().
		Set("run", step.Run).
		Set("position", step.Position).
		Set("name", runFieldString(step.Name)).
		Set("command", runFieldString(step.Command)).
		Set("state", runFieldString(step.State)).
		Set("duration_ms", runFieldInt(step.DurationMS)).
		Set("exit_code", runFieldInt(step.ExitCode)).
		Set("stdout", runFieldString(step.Stdout)).
		Set("stderr", runFieldString(step.Stderr))
}

// runFieldString liefert null für fehlende Werte.
func runFieldString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// runFieldInt liefert null für fehlende Werte.
func runFieldInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

// stepText entspricht str() für Schrittfelder; fehlende Werte heißen „None“.
func stepText(value sql.NullString) string {
	if !value.Valid {
		return "None"
	}
	return value.String
}

func intText(value sql.NullInt64) string {
	if !value.Valid {
		return "None"
	}
	return strconv.FormatInt(value.Int64, 10)
}

func orDash(value any) string {
	if value == nil {
		return "—"
	}
	text, ok := value.(string)
	if !ok {
		return "—"
	}
	if text == "" {
		return "—"
	}
	return text
}

func truncateText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
