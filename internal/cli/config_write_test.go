// Tests für die schreibenden Pflegebefehle über die CLI: Ausgabe, Ablage und
// die Weitergabe, die für unbekannte Formen bleibt.
package cli

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// prepareWriteDB legt eine Ablage mit dem Vertragsschema und einem Roster an.
func prepareWriteDB(t *testing.T) (*store.DB, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	t.Setenv("HOME", filepath.Join(home, "home"))
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HEDDLE_TICK_AUTOSTART", "0")
	// HOME ist leer: Commits von heddle brauchen eine Identität ohne ~/.gitconfig.
	for _, key := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(key+"_NAME", "Fabric")
		t.Setenv(key+"_EMAIL", "fabric@localhost")
	}
	path := filepath.Join(home, "heddle.db")
	sqlDB, err := sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../docs/contract/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	for _, statement := range []string{text, "PRAGMA user_version=5"} {
		if _, err := sqlDB.Exec(statement); err != nil {
			t.Fatalf("Schema: %v", err)
		}
	}
	seed := `{"max_sessions": 4, "reviewer": "ada",
		"orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
		"agents": [
			{"name": "zap", "role": "umsetzer", "color": "c1", "prompt": "prompts/zap.md", "argv": ["true"]},
			{"name": "ada", "role": "pruefer", "color": "c2", "prompt": "prompts/ada.md", "argv": ["true"]}
		],
		"blueprints": [
			{"name": "zap", "role": "umsetzer", "color": "c1", "prompt": "prompts/zap.md", "argv": ["true"]},
			{"name": "ada", "role": "pruefer", "color": "c2", "prompt": "prompts/ada.md", "argv": ["true"]}
		],
		"teams": [{
			"name": "herdr-app", "repos": [],
			"orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
			"members": [{"blueprint": "zap"}, {"blueprint": "ada"}],
			"reviewer": "ada", "max_sessions": 4
		}],
		"max_sessions_total": 4}`
	if _, err := sqlDB.Exec("INSERT INTO config(key,value,updated_at) VALUES ('roster',?,1)", seed); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"orchestrator": "# Orchestrator\n",
		"zap":          "Zap.\n",
		"ada":          "Ada.\n",
	} {
		if _, err := sqlDB.Exec(
			"INSERT INTO prompts(path,text,updated_at) VALUES (?,?,1)",
			"prompts/"+name+".md", text); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { sqlDB.Close() })
	return &store.DB{SQL: sqlDB, Home: home}, home
}

func runWrite(t *testing.T, command Command, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := command(args, Env{Stdout: &stdout, Stderr: &stderr})
	return stdout.String(), stderr.String(), err
}

func TestAgentAddUndEditUeberDieCLI(t *testing.T) {
	db, _ := prepareWriteDB(t)
	stdout, _, err := runWrite(t, cmdAgent, "add", "mira", "--role", "recherche",
		"--argv-json", `["pi"]`, "--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "Agent „mira“ angelegt: Rolle recherche, Farbe c3, Prompt prompts/mira.md\n" {
		t.Fatalf("stdout = %q", stdout)
	}
	raw, _, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		t.Fatal(err)
	}
	value, err := roster.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	agents := value.Obj.GetOr("agents").Items
	if len(agents) != 3 || agents[2].Obj.At("name").Text != "mira" {
		t.Fatalf("agents = %v", agents)
	}

	stdout, _, err = runWrite(t, cmdAgent, "edit", "mira", "--color", "c5", "--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "Agent „mira“ geändert: Farbe c3 → c5\n" {
		t.Fatalf("stdout = %q", stdout)
	}

	// Ein Fehler schreibt nichts und meldet sich als UserError.
	before, _, _ := db.ConfigGet(store.RosterKey)
	_, _, err = runWrite(t, cmdAgent, "add", "mira", "--role", "r", "--argv-json", `["x"]`, "--from", "mensch")
	if err == nil || !strings.Contains(err.Error(), "gibt es schon") {
		t.Fatalf("Fehler = %v", err)
	}
	after, _, _ := db.ConfigGet(store.RosterKey)
	if after != before {
		t.Fatal("Fehler hat den Roster geändert")
	}
}

func TestTeamSettingsPromptUndTemplateUeberDieCLI(t *testing.T) {
	db, home := prepareWriteDB(t)
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o777); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runWrite(t, cmdTeam, "add", "zwei", "--repo", repo,
		"--members-json", `[{"blueprint": "zap"}]`, "--reviewer", "zap",
		"--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	want := "Team „zwei“ angelegt: 1 Repo(s), Mitglieder zap, Prüfer zap, max_sessions 4\n"
	if stdout != want {
		t.Fatalf("team add = %q", stdout)
	}

	stdout, _, err = runWrite(t, cmdSettings, "set", "max_sessions", "3", "--from", "mensch")
	if err != nil || stdout != "max_sessions: 4 → 3\n" {
		t.Fatalf("settings = %q, %v", stdout, err)
	}

	stdout, stderr, err := runWrite(t, cmdPrompt, "set", "zap", "--text", "Neu {quatsch}\n", "--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "Prompt „zap“ gespeichert (14 Bytes): prompts/zap.md\n" {
		t.Fatalf("prompt = %q", stdout)
	}
	wantWarn := "Warnung: unbekannte Platzhalter in „zap“: {quatsch}; bekannt sind: " +
		"{id}, {title}, {agent}, {role}, {worktree}, {branch}, {base}, {reviewer}, {lessons}, {context}\n"
	if stderr != wantWarn {
		t.Fatalf("Warnung = %q", stderr)
	}
	if text, found, _ := db.PromptGet("prompts/zap.md"); !found || text != "Neu {quatsch}\n" {
		t.Fatalf("Prompt = %q, %v", text, found)
	}

	stdout, _, err = runWrite(t, cmdTemplate, "set", "bug", "--text", "# Bug\n", "--from", "mensch")
	if err != nil || stdout != "Vorlage „bug“ gespeichert (6 Bytes): bug\n" {
		t.Fatalf("template = %q, %v", stdout, err)
	}
}

func TestSchreibbefehleOhneAkteurSindBedienfehler(t *testing.T) {
	env := Env{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}
	calls := []struct {
		name string
		fn   Command
		args []string
	}{
		{"fabric", cmdFabric, []string{"add", "privat"}},
		{"team", cmdTeam, []string{"rm", "x"}},
		{"blueprint", cmdBlueprint, []string{"edit", "zap"}},
		{"prompt", cmdPrompt, []string{"set", "zap", "--text", "x"}},
		{"template", cmdTemplate, []string{"set", "bug", "--text", "x"}},
		{"agent", cmdAgent, []string{"add", "mira", "--role", "r", "--argv-json", `["x"]`}},
		{"template", cmdTemplate, []string{"list", "--nope"}},
		{"roster", cmdRoster, []string{"--json", "zu viel"}},
		{"agents", cmdAgents, []string{"-h"}},
	}
	for _, call := range calls {
		if err := call.fn(call.args, env); !errors.Is(err, errUsage) {
			t.Errorf("%s %v = %v, will Weitergabe", call.name, call.args, err)
		}
	}
}
