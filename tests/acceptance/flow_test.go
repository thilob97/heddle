package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/tests/acceptance"
)

const flowMinute = int64(60 * 1000)

// flowPath schreibt eine Workflow-Definition als JSON.
func flowPath(c *acceptance.Case, data map[string]any, name string) string {
	c.T.Helper()
	if name == "" {
		name = "workflow.json"
	}
	target := c.Path(name)
	text, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		c.T.Fatalf("Workflow-JSON: %v", err)
	}
	c.WriteFile(target, string(text))
	return target
}

func flowAdd(c *acceptance.Case, data map[string]any, name string) string {
	c.T.Helper()
	c.OK("flow", "add", flowPath(c, data, name))
	return data["name"].(string)
}

// flowBase ist die Standarddefinition aus test_flow.py.
func flowBase(c *acceptance.Case, name string, overrides map[string]any) map[string]any {
	data := map[string]any{
		"name":   name,
		"repo":   c.DefaultRepo(),
		"limits": map[string]any{},
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": "Prüfe",
				"prompt": "Bitte prüfen"},
			map[string]any{"id": "b", "type": "condition", "expr": "{{a.status}} == done"},
			map[string]any{"id": "ende", "type": "end"},
			map[string]any{"id": "ende_fail", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "b"},
			map[string]any{"from": "b", "to": "ende", "when": "pass"},
			map[string]any{"from": "b", "to": "ende_fail", "when": "fail"},
		},
	}
	for key, value := range overrides {
		data[key] = value
	}
	return data
}

func flowDone(c *acceptance.Case, tid, status string) {
	c.T.Helper()
	if status == "" {
		status = "done"
	}
	c.PatchTicket(tid, map[string]any{"status": status})
}

func flowTickets(c *acceptance.Case) []map[string]any {
	c.T.Helper()
	db, err := store.OpenHome(c.Home)
	if err != nil {
		c.T.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	rows, err := db.AllTicketData()
	if err != nil {
		c.T.Fatalf("Tickets: %v", err)
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		value := acceptance.DecodeAny(c, row.Data)
		ticket, _ := value.(map[string]any)
		if ticket != nil {
			out = append(out, ticket)
		}
	}
	return out
}

func flowRunRows(c *acceptance.Case) []map[string]any {
	c.T.Helper()
	return acceptance.DecodeJSON[[]map[string]any](c, c.OK("flow", "runs", "--json"))
}

func flowTicket(c *acceptance.Case, workflow string) map[string]any {
	c.T.Helper()
	for _, ticket := range flowTickets(c) {
		flow := acceptance.Get(ticket, "flow")
		if object, ok := flow.(map[string]any); ok &&
			acceptance.Str(object, "workflow") == workflow {
			return ticket
		}
	}
	return nil
}

func flowSteps(c *acceptance.Case, runID int64) []store.FlowStep {
	c.T.Helper()
	db, err := store.OpenHome(c.Home)
	if err != nil {
		c.T.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	steps, err := db.FlowSteps(runID)
	if err != nil {
		c.T.Fatalf("Schritte: %v", err)
	}
	return steps
}

func flowStepPairs(c *acceptance.Case, runID int64) [][2]string {
	c.T.Helper()
	out := [][2]string{}
	for _, step := range flowSteps(c, runID) {
		out = append(out, [2]string{step.Node, step.Status})
	}
	return out
}

func flowHasPair(pairs [][2]string, node, status string) bool {
	for _, pair := range pairs {
		if pair[0] == node && pair[1] == status {
			return true
		}
	}
	return false
}

func flowAssertRejected(c *acceptance.Case, data map[string]any, message string) {
	c.T.Helper()
	result := c.Run("flow", "add", flowPath(c, data, "workflow.json"))
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, message)
}

func TestFlow_add_list_edit_rm(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	listed := c.OK("flow", "list").Stdout
	c.Contains(listed, "beispiel")
	c.Contains(listed, "5 Knoten")

	edited := flowBase(c, "beispiel", nil)
	edited["nodes"] = []any{
		map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
		map[string]any{"id": "ende", "type": "end"},
	}
	edited["edges"] = []any{map[string]any{"from": "start", "to": "ende"}}
	c.OK("flow", "edit", "beispiel", flowPath(c, edited, "edit.json"))
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("flow", "list", "--json"))
	c.Equal(1, len(rows))
	c.Equal("beispiel", acceptance.Str(rows[0], "name"))
	c.Equal(2, len(acceptance.List(rows[0], "nodes")))

	c.OK("flow", "rm", "beispiel")
	c.Contains(c.OK("flow", "list").Stdout, "Keine Workflows.")
}

func TestFlow_edit_unknown_name_fails(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.Run("flow", "edit", "gibtsnicht", flowPath(c, flowBase(c, "beispiel", nil), ""))
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "gibt es nicht")
	c.Equal("Keine Workflows.", strings.TrimSpace(c.OK("flow", "list").Stdout))
}

func TestFlow_cycle_without_loop_limit_rejected(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	data["nodes"] = append(acceptance.List(data, "nodes"),
		map[string]any{"id": "schleife", "type": "action", "action": "notify", "text": "x"})
	data["edges"] = []any{
		map[string]any{"from": "start", "to": "a"},
		map[string]any{"from": "a", "to": "schleife"},
		map[string]any{"from": "schleife", "to": "a"},
	}
	flowAssertRejected(c, data, "Zyklus ohne Schleifenlimit")
}

func TestFlow_edge_to_unknown_node_rejected(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	data["edges"] = append(acceptance.List(data, "edges"),
		map[string]any{"from": "a", "to": "gibtsnicht"})
	flowAssertRejected(c, data, "unbekannten Knoten gibtsnicht")
}

func TestFlow_missing_trigger_rejected(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	var nodes []any
	for _, node := range acceptance.List(data, "nodes") {
		if acceptance.Str(node, "type") != "trigger" {
			nodes = append(nodes, node)
		}
	}
	data["nodes"] = nodes
	data["edges"] = []any{
		map[string]any{"from": "a", "to": "b"},
		map[string]any{"from": "b", "to": "ende", "when": "pass"},
	}
	flowAssertRejected(c, data, "Auslöser fehlt")
}

func TestFlow_missing_end_rejected(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	var nodes []any
	for _, node := range acceptance.List(data, "nodes") {
		if acceptance.Str(node, "type") != "end" {
			nodes = append(nodes, node)
		}
	}
	data["nodes"] = nodes
	data["edges"] = []any{
		map[string]any{"from": "start", "to": "a"},
		map[string]any{"from": "a", "to": "b"},
	}
	flowAssertRejected(c, data, "Ende fehlt")
}

func TestFlow_run_agent_condition_end(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	result := c.OK("flow", "run", "beispiel")
	c.Contains(result.Stdout, "Lauf 1")
	c.Contains(result.Stdout, "wartet auf Ticket T-1")

	ticket := c.Ticket("T-1")
	c.Equal("Prüfe", acceptance.Str(ticket, "title"))
	c.Equal("Bitte prüfen", acceptance.Str(ticket, "body"))
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.Equal("zap", acceptance.Str(ticket, "assignee"))
	c.Contains(c.OK("show", "T-1").Stdout,
		"gehört zu Workflow beispiel, Lauf 1, Schritt a")

	flowDone(c, "T-1", "")
	ticked := c.OK("tick").Stdout
	c.Contains(ticked, "Lauf 1: done")

	rows := flowRunRows(c)
	c.Equal("done", acceptance.Str(rows[0], "status"))
	c.Equal("ende", acceptance.Str(rows[0], "current"))
	pairs := flowStepPairs(c, 1)
	c.True(flowHasPair(pairs, "b", "pass"), "Schritt b: %v", pairs)
	c.True(flowHasPair(pairs, "ende", "done"), "Schritt ende: %v", pairs)
	c.False(flowHasPair(pairs, "ende_fail", "done"), "ende_fail lief")

	targets := map[string]bool{}
	for _, row := range c.Events() {
		if row.Kind == "flow" && (row.Target == "a" || row.Target == "b" || row.Target == "ende") {
			targets[row.Target] = true
		}
	}
	c.Equal(map[string]bool{"a": true, "b": true, "ende": true}, targets)
}

func TestFlow_condition_fail_branch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	for _, value := range acceptance.List(data, "nodes") {
		node, _ := value.(map[string]any)
		if acceptance.Str(node, "id") == "b" {
			node["expr"] = "{{a.status}} == dropped"
		}
	}
	flowAdd(c, data, "")
	c.OK("flow", "run", "beispiel")
	flowDone(c, "T-1", "")
	c.OK("tick")

	run := flowRunRows(c)[0]
	c.Equal("done", acceptance.Str(run, "status"))
	c.Equal("ende_fail", acceptance.Str(run, "current"))
	pairs := flowStepPairs(c, 1)
	c.True(flowHasPair(pairs, "b", "fail"), "Schritt b: %v", pairs)
	c.True(flowHasPair(pairs, "ende_fail", "done"), "Schritt ende_fail: %v", pairs)
	c.False(flowHasPair(pairs, "ende", "done"), "ende lief")
}

func TestFlow_placeholders_from_predecessor(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": "A",
				"prompt": "A-Prompt"},
			map[string]any{"id": "b", "type": "agent", "agent": "ada", "title": "B",
				"prompt": "Vorher: {{a.zusammenfassung}}"},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "b"},
			map[string]any{"from": "b", "to": "ende"},
		},
	})
	flowAdd(c, data, "")
	c.OK("flow", "run", "beispiel")
	c.AddEvents([]acceptance.EventSeed{{
		Kind: "handover", Ticket: "T-1", Actor: "zap", Text: "Antwort aus A",
	}})
	flowDone(c, "T-1", "")
	c.OK("tick")

	second := c.Ticket("T-2")
	c.Contains(acceptance.Str(second, "body"), "Antwort aus A")
	c.NotContains(acceptance.Str(second, "body"), "{{a.zusammenfassung}}")

	flowDone(c, "T-2", "")
	c.OK("tick")
	c.Equal("done", acceptance.Str(flowRunRows(c)[0], "status"))
}

func TestFlow_run_survives_process_restart(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	c.OK("flow", "run", "beispiel")
	c.Equal("running", acceptance.Str(flowRunRows(c)[0], "status"))
	flowDone(c, "T-1", "")
	c.OK("tick")
	c.Equal("done", acceptance.Str(flowRunRows(c)[0], "status"))
}

func TestFlow_runs_json_include_steps_and_outputs(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	c.OK("flow", "run", "beispiel")
	flowDone(c, "T-1", "")
	c.OK("tick")
	c.OK("flow", "run", "beispiel")

	rows := flowRunRows(c)
	c.Equal([]string{"done", "running"},
		[]string{acceptance.Str(rows[0], "status"), acceptance.Str(rows[1], "status")})
	for _, row := range rows {
		steps := acceptance.Objs(row, "steps")
		c.True(len(steps) > 0, "Schritte fehlen")
		var positions []int
		for _, step := range steps {
			positions = append(positions, acceptance.Int(step, "position"))
			c.True(acceptance.Str(step, "node") != "", "node fehlt")
			c.True(acceptance.Str(step, "kind") != "", "kind fehlt")
			c.True(acceptance.Str(step, "status") != "", "status fehlt")
			_, ok := acceptance.Get(step, "data").(map[string]any)
			c.True(ok, "data fehlt")
		}
		for index := 1; index < len(positions); index++ {
			c.True(positions[index-1] <= positions[index], "Positionen unsortiert: %v", positions)
		}
		_, ok := acceptance.Get(row, "outputs").(map[string]any)
		c.True(ok, "outputs fehlt")
	}

	finished := rows[0]
	c.Equal("done", acceptance.Str(finished, "outputs", "a", "status"))
	history := flowStepPairs(c, 1)
	c.True(flowHasPair(history, "b", "pass"), "b pass fehlt")
	c.True(flowHasPair(history, "ende", "done"), "ende done fehlt")
}

func TestFlow_pause_and_cancel(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	c.OK("flow", "run", "beispiel")
	paused := c.OK("flow", "pause", "1")
	c.Contains(paused.Stdout, "pausiert")
	c.Equal("paused", acceptance.Str(flowRunRows(c)[0], "status"))

	flowDone(c, "T-1", "")
	c.OK("tick")
	c.Equal("paused", acceptance.Str(flowRunRows(c)[0], "status"))

	cancelled := c.OK("flow", "cancel", "1")
	c.Contains(cancelled.Stdout, "abgebrochen")
	c.Equal("cancelled", acceptance.Str(flowRunRows(c)[0], "status"))

	c.OK("flow", "run", "beispiel")
	cancelled = c.OK("flow", "cancel", "2")
	c.Contains(cancelled.Stdout, "abgebrochen")
	c.Equal("cancelled", acceptance.Str(flowRunRows(c)[1], "status"))
	found := false
	for _, comment := range acceptance.Objs(c.Ticket("T-2"), "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "abgebrochen") {
			found = true
		}
	}
	c.True(found, "Abbruch-Kommentar fehlt")
}

func TestFlow_resume_after_manual_pause(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	flowAdd(c, flowBase(c, "beispiel", nil), "")
	c.OK("flow", "run", "beispiel")
	c.OK("flow", "pause", "1")
	c.Equal("paused", acceptance.Str(flowRunRows(c)[0], "status"))

	flowDone(c, "T-1", "")
	resumed := c.OK("flow", "resume", "1")
	c.Contains(resumed.Stdout, "fortgesetzt")
	run := flowRunRows(c)[0]
	c.Equal("done", acceptance.Str(run, "status"))
	c.Equal("ende", acceptance.Str(run, "current"))
}

func TestFlow_approval_inbox_and_resume(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "ok", "type": "approval", "text": "Bitte freigeben"},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "ok"},
			map[string]any{"from": "ok", "to": "ende"},
		},
	})
	flowAdd(c, data, "")
	c.OK("flow", "run", "beispiel")
	c.Equal("paused", acceptance.Str(flowRunRows(c)[0], "status"))

	inbox := acceptance.DecodeJSON[[]map[string]any](c, c.OK("inbox", "--json"))
	found := false
	for _, item := range inbox {
		if acceptance.Str(item, "kind") == "approval" &&
			strings.Contains(acceptance.Str(item, "text"), "Bitte freigeben") {
			found = true
		}
	}
	c.True(found, "Freigabe fehlt")

	c.OK("flow", "resume", "1")
	c.Equal("done", acceptance.Str(flowRunRows(c)[0], "status"))
	inbox = acceptance.DecodeJSON[[]map[string]any](c, c.OK("inbox", "--json"))
	for _, item := range inbox {
		c.NotEqual("approval", acceptance.Str(item, "kind"))
	}
}

func TestFlow_action_placeholders_are_shell_quoted(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	marker := c.Path("pwned")
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": "A",
				"prompt": "A"},
			map[string]any{"id": "b", "type": "action", "action": "shell",
				"command": "true {{a.zusammenfassung}}"},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "b"},
			map[string]any{"from": "b", "to": "ende"},
		},
	})
	flowAdd(c, data, "")
	c.OK("flow", "run", "beispiel")
	c.AddEvents([]acceptance.EventSeed{{
		Kind: "handover", Ticket: "T-1", Actor: "zap", Text: "x; touch " + marker,
	}})
	flowDone(c, "T-1", "")
	c.OK("tick")

	c.False(acceptance.Exists(marker), "Befehl wurde ausgeführt")
	c.Equal("done", acceptance.Str(flowRunRows(c)[0], "status"))
}

func TestFlow_time_limit_ends_run_with_reason(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"limits": map[string]any{"max_minutes": 1},
	})
	flowAdd(c, data, "")
	base := int64(1_700_000_000_000)
	c.OKEnv(map[string]string{"HEDDLE_NOW": strconv.FormatInt(base, 10)},
		"flow", "run", "beispiel")
	c.OKEnv(map[string]string{"HEDDLE_NOW": strconv.FormatInt(base+2*flowMinute, 10)},
		"tick")
	run := flowRunRows(c)[0]
	c.Equal("failed", acceptance.Str(run, "status"))
	c.Contains(acceptance.Str(run, "reason"), "Zeitlimit überschritten")
	found := false
	for _, comment := range acceptance.Objs(c.Ticket("T-1"), "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "Zeitlimit überschritten") {
			found = true
		}
	}
	c.True(found, "Kommentar zum Zeitlimit fehlt")
}

func TestFlow_cost_limit_ends_run_with_reason(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"limits": map[string]any{"max_cost": 1},
	})
	flowAdd(c, data, "")
	base := int64(1_700_000_000_000)
	c.OKEnv(map[string]string{"HEDDLE_NOW": strconv.FormatInt(base, 10)},
		"flow", "run", "beispiel")

	worktree := c.Path("cost-wt")
	if err := os.MkdirAll(worktree, 0o777); err != nil {
		c.T.Fatalf("Worktree: %v", err)
	}
	c.PatchTicket("T-1", map[string]any{
		"worktree": worktree,
		"sessions": []any{map[string]any{
			"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t5",
			"started_at": base,
		}},
	})
	root := c.Path("omp-sessions")
	key := strings.ReplaceAll(worktree, string(os.PathSeparator), "-")
	if runtime.GOOS == "windows" {
		key = strings.ReplaceAll(key, ":", "-")
	}
	folder := filepath.Join(root, key)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		c.T.Fatalf("omp-Ordner: %v", err)
	}
	c.WriteFile(filepath.Join(folder, "session.jsonl"),
		"{\"type\":\"result\",\"cost\":{\"total\":5.0}}\n")

	c.OKEnv(map[string]string{
		"HEDDLE_NOW":          strconv.FormatInt(base, 10),
		"HEDDLE_OMP_SESSIONS": root,
	}, "tick")
	run := flowRunRows(c)[0]
	c.Equal("failed", acceptance.Str(run, "status"))
	c.Contains(acceptance.Str(run, "reason"), "Kostenlimit überschritten")
	found := false
	for _, comment := range acceptance.Objs(c.Ticket("T-1"), "comments") {
		if strings.Contains(acceptance.Str(comment, "text"), "Kostenlimit überschritten") {
			found = true
		}
	}
	c.True(found, "Kommentar zum Kostenlimit fehlt")
}

func TestFlow_loop_limit_stops_edge(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "a", "type": "action", "action": "notify", "text": "x"},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "a", "max_loops": 1},
			map[string]any{"from": "a", "to": "ende"},
		},
	})
	flowAdd(c, data, "")
	c.OK("flow", "run", "beispiel")
	run := flowRunRows(c)[0]
	c.Equal("failed", acceptance.Str(run, "status"))
	c.Contains(acceptance.Str(run, "reason"), "Schleifenlimit der Kante a->a")
}

func TestFlow_self_trigger_refused(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "ticket_done"},
			map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": "WF-Ticket",
				"prompt": "Folgearbeit"},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "ende"},
		},
	})
	flowAdd(c, data, "")

	external := c.New("extern")
	flowDone(c, external, "")
	c.OK("tick")
	c.Equal(1, len(flowRunRows(c)))

	own := flowTicket(c, "beispiel")
	c.True(own != nil, "Workflow-Ticket fehlt")
	flowDone(c, acceptance.Str(own, "id"), "")
	result := c.OK("tick")
	c.Contains(result.Stdout, "Selbstauslösung")
	c.Equal(1, len(flowRunRows(c)))
}

func TestFlow_ticket_done_ping_pong_refused(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	dataFor := func(name string) map[string]any {
		return flowBase(c, name, map[string]any{
			"nodes": []any{
				map[string]any{"id": "start", "type": "trigger", "trigger": "ticket_done"},
				map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": name,
					"prompt": "Folgearbeit"},
				map[string]any{"id": "ende", "type": "end"},
			},
			"edges": []any{
				map[string]any{"from": "start", "to": "a"},
				map[string]any{"from": "a", "to": "ende"},
			},
		})
	}
	flowAdd(c, dataFor("wf-a"), "a.json")
	external := c.New("extern")
	flowDone(c, external, "")
	c.OK("tick")
	c.Equal(1, len(flowRunRows(c)))

	flowAdd(c, dataFor("wf-b"), "b.json")
	first := flowTicket(c, "wf-a")
	flowDone(c, acceptance.Str(first, "id"), "")
	c.OK("tick")
	c.Equal(2, len(flowRunRows(c)))

	second := flowTicket(c, "wf-b")
	c.Equal([]any{"wf-a", "wf-b"}, acceptance.List(second, "flow", "chain"))
	flowDone(c, acceptance.Str(second, "id"), "")
	result := c.OK("tick")
	c.Contains(result.Stdout, "Ping-Pong")
	rows := flowRunRows(c)
	c.Equal(3, len(rows))
	c.Equal("failed", acceptance.Str(rows[len(rows)-1], "status"))
	c.Contains(acceptance.Str(rows[len(rows)-1], "reason"), "Ping-Pong")
	c.Contains(acceptance.Str(rows[len(rows)-1], "reason"), "wf-a")

	found := false
	for _, row := range c.Events() {
		if row.Kind == "flow" && strings.Contains(row.Text, "Ping-Pong") {
			found = true
		}
	}
	c.True(found, "Ping-Pong-Ereignis fehlt")
}

func TestFlow_dry_run_has_no_side_effects(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	marker := c.Path("marker")
	data := flowBase(c, "beispiel", map[string]any{
		"nodes": []any{
			map[string]any{"id": "start", "type": "trigger", "trigger": "manual"},
			map[string]any{"id": "a", "type": "agent", "agent": "zap", "title": "A",
				"prompt": "x"},
			map[string]any{"id": "b", "type": "action", "action": "shell",
				"command": "touch " + marker},
			map[string]any{"id": "ende", "type": "end"},
		},
		"edges": []any{
			map[string]any{"from": "start", "to": "a"},
			map[string]any{"from": "a", "to": "b"},
			map[string]any{"from": "b", "to": "ende"},
		},
	})
	flowAdd(c, data, "")
	before := len(flowTickets(c))
	result := c.OK("flow", "run", "beispiel", "--dry")
	c.Contains(result.Stdout, "→")
	c.Contains(result.Stdout, "kein Ticket, kein Befehl")
	c.Equal(before, len(flowTickets(c)))
	c.False(acceptance.Exists(marker), "Marker angelegt")
	c.Equal(0, len(flowRunRows(c)))
}

func TestFlow_cron_trigger_starts_runs_at_fixed_time(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	data["nodes"] = append([]any{}, acceptance.List(data, "nodes")...)
	acceptance.List(data, "nodes")[0].(map[string]any)["trigger"] = "cron"
	acceptance.List(data, "nodes")[0].(map[string]any)["every_minutes"] = 60
	flowAdd(c, data, "")
	base := int64(1_700_000_000_000)
	runAt := func(at int64) {
		c.OKEnv(map[string]string{"HEDDLE_NOW": strconv.FormatInt(at, 10)}, "tick")
	}
	runAt(base)
	c.Equal(1, len(flowRunRows(c)))
	runAt(base + 59*flowMinute)
	c.Equal(1, len(flowRunRows(c)))
	runAt(base + 61*flowMinute)
	c.Equal(1, len(flowRunRows(c)))
	c.OK("flow", "cancel", "1")
	runAt(base + 61*flowMinute)
	c.Equal(2, len(flowRunRows(c)))
}

func TestFlow_cron_lock_blocks_new_run_while_same_workflow_open(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	data["nodes"] = append([]any{}, acceptance.List(data, "nodes")...)
	acceptance.List(data, "nodes")[0].(map[string]any)["trigger"] = "cron"
	acceptance.List(data, "nodes")[0].(map[string]any)["every_minutes"] = 60
	flowAdd(c, data, "")
	base := int64(1_700_000_000_000)
	runAt := func(at int64) {
		c.OKEnv(map[string]string{"HEDDLE_NOW": strconv.FormatInt(at, 10)}, "tick")
	}
	runAt(base)
	rows := flowRunRows(c)
	c.Equal(1, len(rows))
	c.Equal("running", acceptance.Str(rows[0], "status"))
	runAt(base + 120*flowMinute)
	c.Equal(1, len(flowRunRows(c)))
	c.OK("flow", "pause", "1")
	runAt(base + 180*flowMinute)
	rows = flowRunRows(c)
	c.Equal(1, len(rows))
	c.Equal("paused", acceptance.Str(rows[0], "status"))
}

func TestFlow_ticket_done_trigger_starts_run(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := flowBase(c, "beispiel", nil)
	data["nodes"] = append([]any{}, acceptance.List(data, "nodes")...)
	acceptance.List(data, "nodes")[0].(map[string]any)["trigger"] = "ticket_done"
	flowAdd(c, data, "")
	external := c.New("extern")
	flowDone(c, external, "")
	c.OK("tick")
	rows := flowRunRows(c)
	c.Equal(1, len(rows))
	c.Equal("beispiel", acceptance.Str(rows[0], "workflow"))
	c.True(flowTicket(c, "beispiel") != nil, "Workflow-Ticket fehlt")
}
