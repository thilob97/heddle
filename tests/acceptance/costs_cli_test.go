package acceptance_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// costsSetup richtet die Session-Protokollordner und die Fixuhr ein.
func costsSetup(t *testing.T, c *acc.Case, moment time.Time) (ompRoot, claudeRoot string) {
	t.Helper()
	ompRoot = filepath.Join(c.Tmp, "omp-sessions")
	claudeRoot = filepath.Join(c.Tmp, "claude-projects")
	if err := os.MkdirAll(ompRoot, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeRoot, 0o777); err != nil {
		t.Fatal(err)
	}
	c.SetEnv("HEDDLE_OMP_SESSIONS", ompRoot)
	c.SetEnv("HEDDLE_CLAUDE_PROJECTS", claudeRoot)
	costsSetNow(c, moment)
	return ompRoot, claudeRoot
}

// costsSetNow friert die Uhr wie set_now in Python ein.
func costsSetNow(c *acc.Case, moment time.Time) {
	c.SetEnv("HEDDLE_NOW", moment.Format("2006-01-02T15:04:05.000"))
}

// costsAt baut eine lokale Uhrzeit am heutigen Tag.
func costsAt(hour, minute int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.Local)
}

// costsOmpKey bildet ompKey aus internal/index/costs.go nach.
func costsOmpKey(c *acc.Case, path string) string {
	home := strings.TrimRight(c.FakeHome, string(os.PathSeparator))
	value := path
	if home != "" && (value == home || strings.HasPrefix(value, home+string(os.PathSeparator))) {
		value = value[len(home):]
	}
	value = strings.ReplaceAll(value, string(os.PathSeparator), "-")
	if runtime.GOOS == "windows" {
		value = strings.ReplaceAll(value, ":", "-")
	}
	return value
}

// costsStamp formatiert den Session-Dateinamen wie _stamp in Python.
func costsStamp(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15-04-05") +
		fmt.Sprintf("-%03dZ", ms%1000)
}

// costsWriteOmp legt eine omp-Protokolldatei im Worker-Fenster an.
func costsWriteOmp(t *testing.T, c *acc.Case, ompRoot, worktree string, startedAt int64, cost float64) {
	t.Helper()
	keys := []string{}
	for _, path := range []string{worktree, realPath(t, worktree)} {
		key := costsOmpKey(c, path)
		if !contains(keys, key) {
			keys = append(keys, key)
		}
	}
	folder := filepath.Join(ompRoot, keys[0])
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	lines := []any{
		map[string]any{"type": "session", "timestamp": time.UnixMilli(startedAt).UTC().Format("2006-01-02T15:04:05") + ".000Z"},
		map[string]any{"type": "message", "message": map[string]any{"usage": map[string]any{"cost": map[string]any{"total": cost * 0.7}}}},
		map[string]any{"type": "model_usage", "usage": map[string]any{"cost": map[string]any{"total": cost * 0.3}}},
	}
	var builder strings.Builder
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		builder.Write(data)
		builder.WriteString("\n")
	}
	c.WriteFile(filepath.Join(folder, costsStamp(startedAt)+"-test.jsonl"), builder.String())
}

// costsPrepare legt ein Ticket mit Session, Ereignissen und Protokoll an.
func costsPrepare(t *testing.T, c *acc.Case, ompRoot string, now time.Time, maxCost *float64, status string, cost float64) string {
	t.Helper()
	tid := c.New("Kosten")
	folder := filepath.Join(c.Tmp, "wt-"+tid)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	nowMS := now.UnixMilli()
	started := nowMS - 3_600_000
	elapsed := int64(3_600_000)
	c.AddEvents([]acc.EventSeed{
		{At: started, Kind: "status", Ticket: tid, Text: "todo → doing"},
		{At: started + elapsed/2, Kind: "handover", Ticket: tid},
		{At: started + elapsed*3/4, Kind: "wake", Ticket: tid, Target: "ada"},
	})
	costsWriteOmp(t, c, ompRoot, folder, started, cost)
	var maxCostValue any
	if maxCost != nil {
		maxCostValue = *maxCost
	}
	c.PatchTicket(tid, map[string]any{
		"status":   status,
		"assignee": "zap",
		"worktree": folder,
		"sessions": []any{map[string]any{
			"agent": "zap", "name": "heddle-herdr-app-zap-" + strings.ToLower(tid),
			"terminal": "t1", "started_at": started,
		}},
		"max_cost": maxCostValue,
	})
	return tid
}

// costsNumber liest eine JSON-Zahl als float64.
func costsNumber(value any) float64 {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	}
	return 0
}

func costsNear(t *testing.T, want float64, value any) {
	t.Helper()
	got := costsNumber(value)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("erwartet %v, bekommen %v", want, got)
	}
}

func new(value float64) *float64 { return &value }

func TestCostsCli_show_zeigt_kosten_summe_limit_und_liegezeiten(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	noon := costsAt(12, 0)
	ompRoot, _ := costsSetup(t, c, noon)
	tid := costsPrepare(t, c, ompRoot, noon, new(5), "doing", 0.42)
	result := c.OK("show", tid)
	c.Contains(result.Stdout, "## Kosten")
	c.Contains(result.Stdout, "$0.4200")
	c.Contains(result.Stdout, "Summe: $0.4200 · Limit: $5.00")
	c.Contains(result.Stdout, "## Liegezeiten")
	c.Contains(result.Stdout, "In Arbeit:")
	c.Contains(result.Stdout, "Prüfung bei ada:")
	payload := acc.DecodeJSON[map[string]any](c, c.OK("show", tid, "--json"))
	costsNear(t, 5, acc.Get(payload, "max_cost"))
	costsNear(t, 0.42, acc.Get(payload, "cost", "total"))
	costsNear(t, 0.42, acc.Get(payload, "cost", "today"))
	costsNear(t, 0.42, acc.Get(payload, "cost", "sessions", 0, "cost"))
	c.Equal("omp", acc.Str(payload, "cost", "sessions", 0, "source"))
	stages := map[string]map[string]any{}
	order := []string{}
	for _, row := range acc.Objs(payload, "waits", "stages") {
		stages[acc.Str(row, "key")] = row
		order = append(order, acc.Str(row, "key"))
	}
	c.Equal([]string{"doing", "review", "mensch"}, order)
	c.True(acc.Int(stages["doing"], "ms") > 0, "doing.ms fehlt")
	c.True(acc.Int(stages["review"], "ms") > 0, "review.ms fehlt")
	c.OK("index")
	var entry map[string]any
	for _, row := range acc.Objs(c.Index(), "tickets") {
		if acc.Str(row, "id") == tid {
			entry = row
		}
	}
	c.True(entry != nil, "Ticket fehlt im Index")
	keys := []string{}
	for _, stage := range acc.Objs(entry, "waits", "stages") {
		keys = append(keys, acc.Str(stage, "key"))
	}
	c.Equal([]string{"doing", "review", "mensch"}, keys)
	c.True(acc.Int(entry, "waits", "total_ms") > 0, "total_ms fehlt")
}

func TestCostsCli_stats_team_heute_json_und_mensch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	noon := costsAt(12, 0)
	ompRoot, _ := costsSetup(t, c, noon)
	costsPrepare(t, c, ompRoot, noon, new(5), "doing", 0.42)
	payload := acc.DecodeJSON[map[string]any](c,
		c.OK("stats", "--team", "herdr-app", "--json"))
	c.Equal("USD", acc.Str(payload, "currency"))
	c.Equal("herdr-app", acc.Str(payload, "teams", 0, "name"))
	costsNear(t, 0.42, acc.Get(payload, "teams", 0, "total"))
	c.Equal(1, acc.Int(payload, "teams", 0, "tickets"))
	costsNear(t, 0.42, acc.Get(payload, "total"))
	today := acc.DecodeJSON[map[string]any](c, c.OK("stats", "--today", "--json"))
	costsNear(t, 0.42, acc.Get(today, "today"))
	human := c.OK("stats", "--team", "herdr-app").Stdout
	c.Contains(human, "herdr-app")
	c.Contains(human, "$0.4200")
	c.Contains(human, "Gesamt")
	bad := c.Fail("stats", "--team", "quatsch")
	c.Contains(bad.Stderr, "Unbekanntes Team")
}

func TestCostsCli_edit_kostenlimit_setzen_loeschen_und_pruefen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Limit")
	c.OK("edit", tid, "--max-cost", "5,5", "--from", "mensch")
	costsNear(t, 5.5, acc.Get(c.Ticket(tid), "max_cost"))
	c.OK("edit", tid, "--max-cost=", "--from", "mensch")
	c.True(acc.Get(c.Ticket(tid), "max_cost") == nil, "max_cost gesetzt")
	for _, value := range []string{"abc", "-2"} {
		bad := c.Fail("edit", tid, "--max-cost="+value, "--from", "mensch")
		c.Contains(bad.Stderr, "Kostenlimit")
	}
	empty := c.Fail("edit", tid, "--from", "mensch")
	c.Contains(empty.Stderr, "--max-cost")
}

func TestCostsCli_tick_kostenlimit_beendet_sessions_und_meldet_einmal(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	noon := costsAt(12, 0)
	ompRoot, _ := costsSetup(t, c, noon)
	tid := costsPrepare(t, c, ompRoot, noon, new(0.10), "doing", 0.42)
	c.ClearLog()
	result := c.OK("tick")
	c.Contains(result.Stdout, "Kostenlimit überschritten")
	c.Contains(result.Stdout, "$0.4200")
	c.Contains(result.Stdout, "$0.1000")
	c.True(len(c.HCCalls("kill")) > 0, "kill fehlt")
	ticket := c.Ticket(tid)
	c.True(contains(acc.Strs(ticket, "waiting"), "mensch"), "waiting fehlt")
	c.OK("index")
	attention := c.Attention()
	c.Equal(1, len(attention))
	c.Contains(acc.Str(attention[0], "text"), "Kostenlimit überschritten")
	c.Contains(acc.Str(attention[0], "text"), "$0.4200")
	c.Contains(acc.Str(attention[0], "text"), "$0.1000")
	c.OK("tick")
	c.OK("index")
	again := c.Attention()
	c.Equal(1, len(again))
	costsNear(t, 0.42, acc.Get(ticket, "cost", "total"))
	var entry map[string]any
	for _, row := range acc.Objs(c.Index(), "tickets") {
		if acc.Str(row, "id") == tid {
			entry = row
		}
	}
	c.True(entry != nil, "Ticket fehlt im Index")
	c.True(acc.Get(entry, "waits") != nil, "waits fehlt")
}

func TestCostsCli_nachts_zaehlt_die_session_von_gestern_nicht_heute(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	midnight := costsAt(0, 30)
	ompRoot, _ := costsSetup(t, c, midnight)
	tid := costsPrepare(t, c, ompRoot, midnight, nil, "doing", 0.42)
	expected := midnight.Add(-time.Hour).UnixMilli()
	payload := acc.DecodeJSON[map[string]any](c, c.OK("show", tid, "--json"))
	costsNear(t, 0.42, acc.Get(payload, "cost", "total"))
	costsNear(t, 0.0, acc.Get(payload, "cost", "today"))
	c.Equal(expected, int64(acc.Int(payload, "cost", "sessions", 0, "started_at")))
	team := acc.DecodeJSON[map[string]any](c,
		c.OK("stats", "--team", "herdr-app", "--json"))
	costsNear(t, 0.42, acc.Get(team, "total"))
	costsNear(t, 0.0, acc.Get(team, "today"))
	today := acc.DecodeJSON[map[string]any](c, c.OK("stats", "--today", "--json"))
	costsNear(t, 0.0, acc.Get(today, "today"))
}
