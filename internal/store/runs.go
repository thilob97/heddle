// Pipeline-Läufe, ihre Schritte, das Autopilotlog und offene
// Workflow-Freigaben aus der SQLite-Ablage.
package store

import (
	"database/sql"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
)

// Run ist eine Zeile der Tabelle pipeline_runs.
type Run struct {
	ID         int64
	Ticket     sql.NullString
	Repo       sql.NullString
	Worktree   sql.NullString
	Branch     sql.NullString
	Head       sql.NullString
	Trigger    string
	State      string
	StartedAt  sql.NullInt64
	DurationMS sql.NullInt64
	Reason     string
}

// Step ist eine Zeile der Tabelle pipeline_steps.
type Step struct {
	Run        int64
	Position   int64
	Name       sql.NullString
	Command    sql.NullString
	State      sql.NullString
	DurationMS sql.NullInt64
	ExitCode   sql.NullInt64
	Stdout     sql.NullString
	Stderr     sql.NullString
}

const runColumns = "id,ticket,repo,worktree,branch,head,trigger,state,started_at,duration_ms,reason"

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var run Run
	var reason sql.NullString
	err := row.Scan(&run.ID, &run.Ticket, &run.Repo, &run.Worktree, &run.Branch,
		&run.Head, &run.Trigger, &run.State, &run.StartedAt, &run.DurationMS, &reason)
	if reason.Valid {
		run.Reason = reason.String
	}
	return run, err
}

// PipelineRunList entspricht store.pipeline_run_list; `ticket` filtert
// exakt (ohne Normalisierung) wie die Python-CLI.
func (db *DB) PipelineRunList(ticket *string) ([]Run, error) {
	sqlText := "SELECT " + runColumns + " FROM pipeline_runs ORDER BY id"
	var args []any
	if ticket != nil {
		sqlText = "SELECT " + runColumns + " FROM pipeline_runs WHERE ticket=? ORDER BY id"
		args = append(args, *ticket)
	}
	rows, err := db.SQL.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// PipelineRunLoad entspricht store.pipeline_run_load; `false` heißt, der
// Lauf existiert nicht.
func (db *DB) PipelineRunLoad(id int64) (Run, bool, error) {
	row := db.SQL.QueryRow("SELECT "+runColumns+" FROM pipeline_runs WHERE id=?", id)
	run, err := scanRun(row)
	if err == sql.ErrNoRows {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, err
	}
	return run, true, nil
}

// PipelineSteps entspricht store.pipeline_steps.
func (db *DB) PipelineSteps(runID int64) ([]Step, error) {
	rows, err := db.SQL.Query(
		"SELECT run,position,name,command,state,duration_ms,exit_code,stdout,stderr "+
			"FROM pipeline_steps WHERE run=? ORDER BY position", runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Step
	for rows.Next() {
		var step Step
		if err := rows.Scan(&step.Run, &step.Position, &step.Name, &step.Command,
			&step.State, &step.DurationMS, &step.ExitCode, &step.Stdout, &step.Stderr); err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

// LogRow ist eine Zeile des Autopilotlogs.
type LogRow struct {
	ID   int64
	At   sql.NullInt64
	Line string
}

// AutopilotLogRows entspricht store.autopilot_log_rows: ohne Grenze alle
// Zeilen, sonst die neuesten `limit` (höchstens 0: keine) – älteste zuerst.
func (db *DB) AutopilotLogRows(limit *int) ([]LogRow, error) {
	if limit == nil {
		return db.queryLogRows("SELECT id,at,line FROM autopilot_log ORDER BY id")
	}
	if *limit <= 0 {
		return nil, nil
	}
	rows, err := db.queryLogRows(
		"SELECT id,at,line FROM autopilot_log ORDER BY id DESC LIMIT ?", *limit)
	if err != nil {
		return nil, err
	}
	for left, right := 0, len(rows)-1; left < right; left, right = left+1, right-1 {
		rows[left], rows[right] = rows[right], rows[left]
	}
	return rows, nil
}

func (db *DB) queryLogRows(sqlText string, args ...any) ([]LogRow, error) {
	rows, err := db.SQL.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogRow
	for rows.Next() {
		var row LogRow
		if err := rows.Scan(&row.ID, &row.At, &row.Line); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// FlowApproval ist ein pausierter Workflow-Lauf, der auf Freigabe wartet.
type FlowApproval struct {
	ID        int64
	Workflow  string
	Reason    sql.NullString
	Data      sql.NullString
	UpdatedAt sql.NullInt64
}

// PausedFlowRuns entspricht store.flow_approvals: nur Läufe, die genau an
// einem Freigabe-Knoten pausieren.
func (db *DB) PausedFlowRuns() ([]FlowApproval, error) {
	rows, err := db.SQL.Query(
		"SELECT id,workflow,status,reason,data,updated_at FROM flow_runs " +
			"WHERE status='paused' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlowApproval
	for rows.Next() {
		var row FlowApproval
		var status string
		if err := rows.Scan(&row.ID, &row.Workflow, &status, &row.Reason, &row.Data, &row.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// RunNew sind die Felder eines neuen Pipeline-Laufs; nil heißt NULL.
type RunNew struct {
	Trigger  string
	Ticket   *string
	Repo     string
	Worktree string
	Branch   string
	Head     string
	State    string
}

// PipelineRunNew entspricht store.pipeline_run_new.
func (db *DB) PipelineRunNew(in RunNew) (int64, error) {
	at, err := clock.NowMS()
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.Locked(func(tx *Tx) error {
		result, err := tx.Exec(
			"INSERT INTO pipeline_runs("+
				"ticket,repo,worktree,branch,head,trigger,state,started_at,duration_ms) "+
				"VALUES (?,?,?,?,?,?,?,?,?)",
			in.Ticket, in.Repo, in.Worktree, in.Branch, in.Head, in.Trigger, in.State, at, 0)
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		return err
	})
	return id, err
}

// PipelineRunStart entspricht store.pipeline_run_start.
func (db *DB) PipelineRunStart(runID int64) error {
	return db.Locked(func(tx *Tx) error {
		_, err := tx.Exec("UPDATE pipeline_runs SET state='running' WHERE id=?", runID)
		return err
	})
}

// PipelineRunFinish entspricht store.pipeline_run_finish.
func (db *DB) PipelineRunFinish(runID int64, state string, durationMS int64, reason string) error {
	return db.Locked(func(tx *Tx) error {
		_, err := tx.Exec(
			"UPDATE pipeline_runs SET state=?, duration_ms=?, reason=? WHERE id=?",
			state, durationMS, reason, runID)
		return err
	})
}

// PipelineRunFinishIfOpen entspricht store.pipeline_run_finish_if_open.
func (db *DB) PipelineRunFinishIfOpen(runID int64, state string, durationMS int64, reason string) (bool, error) {
	changed := false
	err := db.Locked(func(tx *Tx) error {
		result, err := tx.Exec(
			"UPDATE pipeline_runs SET state=?, duration_ms=?, reason=? "+
				"WHERE id=? AND state IN ('queued','running')",
			state, durationMS, reason, runID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		changed = affected > 0
		return err
	})
	return changed, err
}

// PipelineStepAdd entspricht store.pipeline_step_add mit den Vorgaben der
// aufrufenden Stellen (keine Dauer/Exit, leere Ausgaben).
func (db *DB) PipelineStepAdd(runID, position int64, name, command, state string) error {
	return db.Locked(func(tx *Tx) error {
		_, err := tx.Exec(
			"INSERT INTO pipeline_steps("+
				"run,position,name,command,state,duration_ms,exit_code,stdout,stderr) "+
				"VALUES (?,?,?,?,?,?,?,?,?)",
			runID, position, name, command, state, nil, nil, "", "")
		return err
	})
}

// StepFields sind die änderbaren Felder eines Schritts; nil bleibt unberührt.
type StepFields struct {
	State      *string
	DurationMS *int64
	ExitCode   *int64
	Stdout     *string
	Stderr     *string
}

// PipelineStepUpdate entspricht store.pipeline_step_update.
func (db *DB) PipelineStepUpdate(runID, position int64, fields StepFields) (bool, error) {
	assignments := make([]string, 0, 5)
	values := make([]any, 0, 7)
	if fields.State != nil {
		assignments = append(assignments, "state=?")
		values = append(values, *fields.State)
	}
	if fields.DurationMS != nil {
		assignments = append(assignments, "duration_ms=?")
		values = append(values, *fields.DurationMS)
	}
	if fields.ExitCode != nil {
		assignments = append(assignments, "exit_code=?")
		values = append(values, *fields.ExitCode)
	}
	if fields.Stdout != nil {
		assignments = append(assignments, "stdout=?")
		values = append(values, *fields.Stdout)
	}
	if fields.Stderr != nil {
		assignments = append(assignments, "stderr=?")
		values = append(values, *fields.Stderr)
	}
	if len(assignments) == 0 {
		return false, nil
	}
	values = append(values, runID, position)
	query := "UPDATE pipeline_steps SET " + strings.Join(assignments, ", ") +
		" WHERE run=? AND position=?"
	err := db.Locked(func(tx *Tx) error {
		_, err := tx.Exec(query, values...)
		return err
	})
	return err == nil, err
}

// PipelineStepTransition entspricht store.pipeline_step_transition.
func (db *DB) PipelineStepTransition(runID, position int64, source, target string) (bool, error) {
	changed := false
	err := db.Locked(func(tx *Tx) error {
		result, err := tx.Exec(
			"UPDATE pipeline_steps SET state=? WHERE run=? AND position=? AND state=?",
			target, runID, position, source)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		changed = affected > 0
		return err
	})
	return changed, err
}
