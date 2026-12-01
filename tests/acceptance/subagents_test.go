package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// subagentsWriteJSONL schreibt JSON-Zeilen in eine Protokolldatei.
func subagentsWriteJSONL(t *testing.T, path string, lines ...map[string]any) {
	t.Helper()
	var builder strings.Builder
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		builder.Write(data)
		builder.WriteString("\n")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(builder.String()), 0o666); err != nil {
		t.Fatal(err)
	}
}

// subagentsTouch setzt die Änderungszeit.
func subagentsTouch(t *testing.T, path string, moment time.Time) {
	t.Helper()
	if err := os.Chtimes(path, moment, moment); err != nil {
		t.Fatal(err)
	}
}

// subagentsTeam schreibt einen Roster mit einem Team für das Repo.
func subagentsTeam(c *acc.Case, repo string) {
	c.WriteRoster(map[string]any{
		"teams": []any{map[string]any{
			"name":         "herdr-app",
			"repos":        []any{repo},
			"orchestrator": map[string]any{"argv": []any{"true"}, "prompt": "prompts/orchestrator.md"},
			"members":      []any{map[string]any{"blueprint": "zap"}, map[string]any{"blueprint": "ada"}},
			"reviewer":     "ada",
			"max_sessions": 4,
		}},
	})
}

// subagentsOmpSetup legt Protokolle unter dem Fake-Home an.
func subagentsOmpSetup(t *testing.T, c *acc.Case, worktree string, now time.Time) string {
	t.Helper()
	root := c.Path("omp-sessions")
	c.SetEnv("HEDDLE_OMP_SESSIONS", root)
	c.SetEnv("HEDDLE_CLAUDE_PROJECTS", c.Path("claude-projects"))
	c.SetEnv("HEDDLE_NOW", now.Format("2006-01-02T15:04:05.000"))
	folder := filepath.Join(root, costsOmpKey(c, worktree))
	session := filepath.Join(folder, "2027-01-15T10-00-00-000Z_main.jsonl")
	subagentsWriteJSONL(t, session,
		map[string]any{"type": "title", "v": 1, "title": ""},
		map[string]any{"type": "session", "version": 3, "id": "main",
			"timestamp": now.Add(-2 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"),
			"cwd":       worktree},
	)

	dir := strings.TrimSuffix(session, ".jsonl")
	header := map[string]any{"type": "session", "version": 3, "id": "sub",
		"timestamp": now.Add(-30 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"),
		"cwd":       worktree, "parentSession": session}

	// Laufend.
	running := filepath.Join(dir, "Running.jsonl")
	subagentsWriteJSONL(t, running, map[string]any{"type": "title", "v": 1}, header)
	subagentsTouch(t, running, now)

	// Erledigt mit Zusammenfassung.
	done := filepath.Join(dir, "Done.jsonl")
	subagentsWriteJSONL(t, done, map[string]any{"type": "title", "v": 1}, header,
		map[string]any{"type": "custom", "customType": "session_exit",
			"data": map[string]any{"reason": "dispose", "kind": "normal"}})
	doneMD := filepath.Join(dir, "Done.md")
	if err := os.WriteFile(doneMD, []byte("Fertig mit Done.\n\nDetails.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	subagentsTouch(t, done, now.Add(-time.Minute))
	subagentsTouch(t, doneMD, now.Add(-time.Minute))

	// Verschachtelt: Group mit Kind.
	group := filepath.Join(dir, "Group.jsonl")
	subagentsWriteJSONL(t, group, map[string]any{"type": "title", "v": 1}, header)
	child := filepath.Join(dir, "Group", "Group.Child.jsonl")
	subagentsWriteJSONL(t, child, map[string]any{"type": "title", "v": 1}, header)
	subagentsTouch(t, group, now.Add(-2*time.Minute))
	subagentsTouch(t, child, now.Add(-time.Minute))

	// Kein Session-Kopf: zählt nicht.
	subagentsWriteJSONL(t, filepath.Join(dir, "changes.jsonl"), map[string]any{"type": "change"})
	return root
}

func TestAcceptSubagents_json_zeigt_laufende_und_verschachtelte_subagenten(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Subagenten")
	now := time.Now()
	subagentsTeam(c, repo)
	root := subagentsOmpSetup(t, c, worktree, now)

	orchestratorDir := filepath.Join(c.FakeHome, ".herdr", "fabric-orchestrator", "herdr-app")
	orchestratorKey := costsOmpKey(c, orchestratorDir)
	subagentsWriteJSONL(t, filepath.Join(root, orchestratorKey, "2027-01-15T10-00-00-000Z_orch.jsonl"),
		map[string]any{"type": "title", "v": 1},
		map[string]any{"type": "session", "version": 3, "id": "orch",
			"timestamp": now.Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"),
			"cwd":       orchestratorDir})

	c.PatchTicket(tid, map[string]any{"sessions": []any{map[string]any{
		"agent": "zap", "name": "heddle-herdr-app-zap-" + strings.ToLower(tid),
		"terminal": "t9", "started_at": now.Add(-time.Hour).UnixMilli(),
	}}})
	c.SetTerminals([]map[string]any{
		{"address": "t9", "name": "heddle-herdr-app-zap-" + strings.ToLower(tid),
			"cwd": worktree, "agent": "omp", "state": "live"},
		{"address": "t10", "name": "heddle-herdr-app-orchestrator",
			"cwd": orchestratorDir, "agent": "omp", "state": "live"},
		{"address": "t11", "name": "scratch", "cwd": worktree, "agent": "zsh", "state": "live"},
	})

	value := acc.DecodeText(t, c.OK("subagents", "--json").Stdout)
	entries := acc.Objs(value)
	if len(entries) != 2 {
		t.Fatalf("Einträge: %d: %s", len(entries), c.OK("subagents", "--json").Stdout)
	}
	ticketEntry := entries[0]
	c.Equal(tid, acc.Str(ticketEntry, "ticket"))
	c.Equal("herdr-app", acc.Str(ticketEntry, "team"))
	c.Equal("zap", acc.Str(ticketEntry, "agent"))
	c.Equal("heddle-herdr-app-zap-"+strings.ToLower(tid), acc.Str(ticketEntry, "session"))
	c.Equal("omp", acc.Str(ticketEntry, "program"))

	nodes := acc.Objs(ticketEntry, "subagents")
	names := []string{}
	for _, node := range nodes {
		names = append(names, acc.Str(node, "name"))
	}
	if len(names) == 0 || names[0] != "Running" {
		t.Fatalf("laufender Subagent nicht zuerst: %v", names)
	}
	c.Equal("running", acc.Str(nodes[0], "status"))
	c.True(acc.Get(nodes[0], "ended_at") == nil, "laufender Knoten hat ended_at")
	found := map[string]map[string]any{}
	for _, node := range nodes {
		found[acc.Str(node, "name")] = node
	}
	c.Equal("done", acc.Str(found["Done"], "status"))
	c.Equal("Fertig mit Done.", acc.Str(found["Done"], "summary"))
	group := found["Group"]
	if group == nil {
		t.Fatal("Group fehlt")
	}
	children := acc.Objs(group, "children")
	if len(children) != 1 || acc.Str(children[0], "name") != "Child" {
		t.Fatalf("Group-Kinder: %v", children)
	}
	c.Equal("running", acc.Str(children[0], "status"))
	for _, node := range nodes {
		if acc.Str(node, "name") == "changes" {
			t.Fatal("changes.jsonl wurde als Subagent gelesen")
		}
	}

	orchestrator := entries[1]
	c.True(acc.Get(orchestrator, "ticket") == nil, "Orchestrator hat ein Ticket")
	c.Equal("orchestrator", acc.Str(orchestrator, "agent"))
	c.Equal("herdr-app", acc.Str(orchestrator, "team"))

	text := c.OK("subagents").Stdout
	c.Contains(text, "Running [running]")
	c.Contains(text, "Fertig mit Done.")
	c.Contains(text, "  Child [running]")

	filtered := acc.Objs(acc.DecodeText(t, c.OK("subagents", tid, "--json").Stdout))
	if len(filtered) != 1 || acc.Str(filtered[0], "ticket") != tid {
		t.Fatalf("Ticketfilter: %v", filtered)
	}
	empty := acc.List(acc.DecodeText(t, c.OK("subagents", "T-999", "--json").Stdout))
	if len(empty) != 0 {
		t.Fatalf("fremdes Ticket: %v", empty)
	}

	shown := acc.DecodeText(t, c.OK("show", tid, "--json").Stdout)
	shownSessions := acc.Objs(shown, "sessions")
	if len(shownSessions) != 1 {
		t.Fatalf("show-Sessions: %v", shownSessions)
	}
	shownNodes := acc.Objs(shownSessions[0], "subagents")
	if len(shownNodes) == 0 || acc.Str(shownNodes[0], "name") != "Running" {
		t.Fatalf("show-Subagenten: %v", shownNodes)
	}
}

func TestAcceptSubagents_ohne_live_sessions_ist_leer(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetTerminals(nil)
	c.SetEnv("HEDDLE_OMP_SESSIONS", c.Path("omp-sessions"))
	c.SetEnv("HEDDLE_CLAUDE_PROJECTS", c.Path("claude-projects"))
	result := c.OK("subagents", "--json")
	if got := strings.TrimSpace(result.Stdout); got != "[]" {
		t.Fatalf("leere Ausgabe: %q", got)
	}
}
