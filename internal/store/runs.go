// Pipeline-Läufe, ihre Schritte, das Autopilotlog und offene
// Workflow-Freigaben aus der SQLite-Ablage.
package store

import (
	"database/sql"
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
