package acceptance_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

const flowNachtschicht = `{
  "name": "nachtschicht",
  "nodes": [
    {"id": "start", "type": "trigger", "trigger": "cron", "every_minutes": 60},
    {"id": "nachtfenster", "type": "action", "action": "shell",
     "command": "h=$(date +%H%M); test \"$h\" -ge 1800 && test \"$h\" -lt 2330"},
    {"id": "pause-pruefen", "type": "action", "action": "shell",
     "command": "test ! -e \"$HOME/.herdr/autopilot-pause\""},
    {"id": "abnahme", "type": "agent", "agent": "orchestrator",
     "title": "Nachtschicht: grüne Tickets abnehmen",
     "prompt": "Prüfe alle Tickets im Status review."},
    {"id": "main-pruefen", "type": "action", "action": "shell",
     "command": "test ! -x .fabric/verify.sh || .fabric/verify.sh"},
    {"id": "revert", "type": "action", "action": "shell",
     "command": "mkdir -p \"$HOME/.herdr\"; git revert -m 1 --no-edit HEAD; code=$?; touch \"$HOME/.herdr/autopilot-pause\"; exit $code"},
    {"id": "wache", "type": "action", "action": "heddle", "command": "tick"},
    {"id": "ende", "type": "end"}
  ],
  "edges": [
    {"from": "start", "to": "nachtfenster"},
    {"from": "nachtfenster", "to": "pause-pruefen", "when": "pass"},
    {"from": "nachtfenster", "to": "ende", "when": "fail"},
    {"from": "pause-pruefen", "to": "abnahme", "when": "pass"},
    {"from": "pause-pruefen", "to": "wache", "when": "fail"},
    {"from": "abnahme", "to": "main-pruefen", "when": "done"},
    {"from": "abnahme", "to": "ende", "when": "dropped"},
    {"from": "main-pruefen", "to": "wache", "when": "pass"},
    {"from": "main-pruefen", "to": "revert", "when": "fail"},
    {"from": "revert", "to": "wache"},
    {"from": "wache", "to": "ende"}
  ]
}`

const flowProjektkarte = `{
  "name": "projektkarte",
  "nodes": [
    {"id": "start", "type": "trigger", "trigger": "cron", "every_minutes": 60},
    {"id": "nachtfenster", "type": "action", "action": "shell",
     "command": "case \"$(date +%H%M)\" in 02[0-5][0-9]) exit 0;; *) exit 1;; esac"},
    {"id": "karte", "type": "action", "action": "heddle", "command": "map ."},
    {"id": "ende", "type": "end"}
  ],
  "edges": [
    {"from": "start", "to": "nachtfenster"},
    {"from": "nachtfenster", "to": "karte", "when": "pass"},
    {"from": "nachtfenster", "to": "ende", "when": "fail"},
    {"from": "karte", "to": "ende"}
  ]
}`

const flowDepsMontag = `{
  "name": "deps-montag",
  "nodes": [
    {"id": "start", "type": "trigger", "trigger": "cron", "every_minutes": 1440},
    {"id": "montag", "type": "action", "action": "shell",
     "command": "test \"$(date +%u)\" = 1"},
    {"id": "deps", "type": "agent", "agent": "zap",
     "title": "Abhängigkeiten aktualisieren (Montag)",
     "prompt": "Aktualisiere die Abhängigkeiten dieses Repos."},
    {"id": "verify", "type": "action", "action": "shell", "command": ".fabric/verify.sh"},
    {"id": "freigabe", "type": "approval",
     "text": "Abhängigkeits-Update: {{deps.zusammenfassung}} – bitte freigeben"},
    {"id": "melden", "type": "action", "action": "notify",
     "text": "Abhängigkeits-Update rot: verify fehlgeschlagen – {{deps.zusammenfassung}}"},
    {"id": "ende", "type": "end"},
    {"id": "ende-rot", "type": "end"}
  ],
  "edges": [
    {"from": "start", "to": "montag"},
    {"from": "montag", "to": "deps", "when": "pass"},
    {"from": "montag", "to": "ende", "when": "fail"},
    {"from": "deps", "to": "verify", "when": "done"},
    {"from": "deps", "to": "ende", "when": "dropped"},
    {"from": "verify", "to": "freigabe", "when": "pass"},
    {"from": "verify", "to": "melden", "when": "fail"},
    {"from": "freigabe", "to": "ende"},
    {"from": "melden", "to": "ende-rot"}
  ]
}`

// flowExampleFile schreibt einen Beispiel-Workflow in den Testordner.
func flowExampleFile(c *acc.Case, name, content string) string {
	path := filepath.Join(c.Tmp, name+".json")
	c.WriteFile(path, content)
	return path
}

func flowAddExample(c *acc.Case, name, content string) acc.Result {
	return c.OK("flow", "add", flowExampleFile(c, name, content))
}

func flowClockEnv(c *acc.Case, clock string) map[string]string {
	bindir := c.Path("clock-" + clock)
	if err := os.MkdirAll(bindir, 0o777); err != nil {
		c.T.Fatalf("Ordner %s: %v", bindir, err)
	}
	// Als POSIX-Skript ohne .cmd-Umweg: der Schritt läuft in `sh -c`, und sh
	// findet eine ausführbare `date` in PATH direkt (unter Windows sucht sh
	// keine .cmd-Dateien). Genau so legte das Python-Orakel die Uhr an.
	datePath := filepath.Join(bindir, "date")
	c.WriteFile(datePath, "#!/bin/sh\necho "+clock+"\n")
	if err := os.Chmod(datePath, 0o755); err != nil {
		c.T.Fatalf("chmod %s: %v", datePath, err)
	}
	return map[string]string{"PATH": bindir + string(os.PathListSeparator) + c.EnvValue("PATH")}
}

func flowRuns(c *acc.Case, name string) ([]store.FlowRun, []store.FlowStep) {
	db, err := store.OpenHome(c.Home)
	if err != nil {
		c.T.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	runs, err := db.FlowRuns(&name)
	if err != nil {
		c.T.Fatalf("Workflow-Läufe: %v", err)
	}
	if len(runs) != 1 {
		c.T.Fatalf("%d Läufe für %s", len(runs), name)
	}
	return runs, runs[0].Steps
}

func TestFlowExamples_nachtschicht_loads_and_plans(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := flowAddExample(c, "nachtschicht", flowNachtschicht)
	c.Contains(result.Stdout, "Workflow „nachtschicht“ gespeichert")
	c.Contains(c.OK("flow", "run", "nachtschicht", "--dry").Stdout,
		"start → nachtfenster → pause-pruefen → abnahme → main-pruefen → wache → ende")
}

func TestFlowExamples_projektkarte_loads_and_plans(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := flowAddExample(c, "projektkarte", flowProjektkarte)
	c.Contains(result.Stdout, "Workflow „projektkarte“ gespeichert")
	c.Contains(c.OK("flow", "run", "projektkarte", "--dry").Stdout,
		"start → nachtfenster → karte → ende")
}

func TestFlowExamples_deps_montag_loads_and_plans(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := flowAddExample(c, "deps-montag", flowDepsMontag)
	c.Contains(result.Stdout, "Workflow „deps-montag“ gespeichert")
	c.Contains(c.OK("flow", "run", "deps-montag", "--dry").Stdout,
		"start → montag → deps → verify → freigabe → ende")
}

func TestFlowExamples_nachtschicht_outside_window_ends_without_ticket(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	flowAddExample(c, "nachtschicht", flowNachtschicht)
	env := flowClockEnv(c, "1200")

	result := c.OKEnv(env, "flow", "run", "nachtschicht")
	c.Contains(result.Stdout, "Lauf 1")

	runs, steps := flowRuns(c, "nachtschicht")
	c.Equal("done", runs[0].Status)
	c.Equal("", runs[0].Reason)
	current, _ := runs[0].Data.Get("current")
	c.Equal("ende", current)
	pairs := map[string]string{}
	for _, step := range steps {
		pairs[step.Node] = step.Status
	}
	c.Equal("fail", pairs["nachtfenster"])
	c.Equal("done", pairs["ende"])
	if _, ok := pairs["pause-pruefen"]; ok {
		t.Fatalf("pause-pruefen sollte nicht laufen: %v", pairs)
	}
	if _, ok := pairs["abnahme"]; ok {
		t.Fatalf("abnahme sollte nicht laufen: %v", pairs)
	}
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	ids, err := db.AllTicketIDs()
	if err != nil {
		t.Fatalf("Tickets: %v", err)
	}
	c.Equal(0, len(ids))
}

func TestFlowExamples_projektkarte_runs_in_window_and_commits_map(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	flowAddExample(c, "projektkarte", flowProjektkarte)
	result := c.RunEnvIn(flowClockEnv(c, "0230"), repo, "flow", "run", "projektkarte").OK(t)
	c.Contains(result.Stdout, "Lauf 1")
	c.True(acc.Exists(filepath.Join(repo, ".fabric", "map.md")), "map.md fehlt")
	c.Equal("", c.GitOut(repo, "status", "--porcelain"))
	c.Equal(".fabric/map.md", c.GitOut(repo, "ls-files", ".fabric/map.md"))
}

func TestFlowExamples_projektkarte_outside_window_skips_map(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.MakeRepo("repo")
	flowAddExample(c, "projektkarte", flowProjektkarte)
	result := c.RunEnvIn(flowClockEnv(c, "1200"), repo, "flow", "run", "projektkarte").OK(t)
	c.Contains(result.Stdout, "Lauf 1")
	c.False(acc.Exists(filepath.Join(repo, ".fabric", "map.md")), "map.md darf nicht entstehen")

	runs, steps := flowRuns(c, "projektkarte")
	c.Equal("done", runs[0].Status)
	current, _ := runs[0].Data.Get("current")
	c.Equal("ende", current)
	nodes := []string{}
	for _, step := range steps {
		nodes = append(nodes, step.Node)
	}
	c.False(contains(nodes, "karte"), "karte lief: %v", nodes)
}
