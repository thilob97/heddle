// Tests für die schreibende Roster-Pflege: Roster-JSON, Ereignis,
// Promptzeilen, `meta.rev` und Lesemodell – und dass Fehler nichts schreiben.
package config

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// openTestDB legt eine Ablage mit dem Vertragsschema in einem Temp-Ordner an.
func openTestDB(t *testing.T) *store.DB {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "heddle.db")
	sqlDB, err := sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../docs/contract/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	if _, err := sqlDB.Exec(text); err != nil {
		t.Fatalf("Schema: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return &store.DB{SQL: sqlDB, Home: dir}
}

func mustExec(t *testing.T, db *store.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.SQL.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// rosterSeed ist der Roster in der neuen Form (Blaupausen + Teams).
func rosterSeed(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf(`{
  "max_sessions": 4,
  "reviewer": "ada",
  "orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
  "agents": [
    {"name": "zap", "role": "umsetzer", "color": "c1", "prompt": "prompts/zap.md", "argv": ["true"]},
    {"name": "ada", "role": "pruefer", "color": "c2", "prompt": "prompts/ada.md", "argv": ["true"]}
  ],
  "blueprints": [
    {"name": "zap", "role": "umsetzer", "color": "c1", "prompt": "prompts/zap.md", "argv": ["true"]},
    {"name": "ada", "role": "pruefer", "color": "c2", "prompt": "prompts/ada.md", "argv": ["true"]}
  ],
  "teams": [
    {
      "name": "herdr-app",
      "repos": [
        %q
      ],
      "orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
      "members": [
        {"blueprint": "zap"},
        {"blueprint": "ada"}
      ],
      "reviewer": "ada",
      "max_sessions": 4
    }
  ],
  "max_sessions_total": 4
}
`, teamRepo(t))
}

func seedRoster(t *testing.T, db *store.DB) {
	t.Helper()
	mustExec(t, db, "INSERT INTO config(key,value,updated_at) VALUES ('roster',?,1)", rosterSeed(t))
	for path, text := range map[string]string{
		"prompts/orchestrator.md": "# Orchestrator\n",
		"prompts/zap.md":          "Zap.\n",
		"prompts/ada.md":          "Ada.\n",
	} {
		mustExec(t, db, "INSERT INTO prompts(path,text,updated_at) VALUES (?,?,1)", path, text)
	}
}

func rosterText(t *testing.T, db *store.DB) string {
	t.Helper()
	raw, found, err := db.ConfigGet(store.RosterKey)
	if err != nil || !found {
		t.Fatalf("Roster: %v, gefunden=%v", err, found)
	}
	return raw
}

func count(t *testing.T, db *store.DB, query string, args ...any) int {
	t.Helper()
	var value int
	if err := db.SQL.QueryRow(query, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return value
}

func rev(t *testing.T, db *store.DB) int {
	t.Helper()
	var raw sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM meta WHERE key='rev'").Scan(&raw)
	if err == sql.ErrNoRows {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw.String))
	if err != nil {
		t.Fatalf("rev unlesbar: %q", raw.String)
	}
	return value
}

func eventTexts(t *testing.T, db *store.DB) []string {
	t.Helper()
	rows, err := db.SQL.Query("SELECT text FROM events ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		texts = append(texts, text)
	}
	return texts
}

// snapshot hält alle Tabellen fest, die ein Schreibbefehl ändern könnte.
func snapshot(t *testing.T, db *store.DB) string {
	t.Helper()
	var out strings.Builder
	queries := []string{
		"SELECT key||'|'||value||'|'||updated_at FROM config ORDER BY key",
		"SELECT path||'|'||text||'|'||updated_at FROM prompts ORDER BY path",
		"SELECT name||'|'||text||'|'||updated_at FROM templates ORDER BY name",
		"SELECT id||'|'||at||'|'||kind||'|'||actor||'|'||text FROM events ORDER BY id",
		"SELECT key||'|'||value FROM meta ORDER BY key",
		"SELECT key||'|'||value||'|'||updated_at FROM read_models ORDER BY key",
	}
	for _, query := range queries {
		rows, err := db.SQL.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			out.WriteString(line + "\n")
		}
		rows.Close()
	}
	return out.String()
}

// teamRepo liefert den Repo-Pfad des angelegten Teams.
func teamRepo(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path, err := roster.NormalizeRepo(filepath.Join(home, ".config", "herdr-app"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAddAgentSchreibtAlles(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HOME", filepath.Join(t.TempDir(), "home"))
	db := openTestDB(t)
	seedRoster(t, db)
	before := rev(t, db)

	entry, err := AddAgent(db, "mensch", "mira", "recherche", nil, `["pi"]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	name, _ := entry.Obj.GetOr("name").ScalarText()
	color, _ := entry.Obj.GetOr("color").ScalarText()
	if name != "mira" || color != "c3" {
		t.Fatalf("Eintrag = %s %s", name, color)
	}

	want := fmt.Sprintf(`{
  "max_sessions": 4,
  "reviewer": "ada",
  "orchestrator": {
    "argv": [
      "true"
    ],
    "prompt": "prompts/orchestrator.md"
  },
  "agents": [
    {
      "name": "zap",
      "role": "umsetzer",
      "color": "c1",
      "prompt": "prompts/zap.md",
      "argv": [
        "true"
      ]
    },
    {
      "name": "ada",
      "role": "pruefer",
      "color": "c2",
      "prompt": "prompts/ada.md",
      "argv": [
        "true"
      ]
    },
    {
      "name": "mira",
      "role": "recherche",
      "color": "c3",
      "prompt": "prompts/mira.md",
      "argv": [
        "pi"
      ]
    }
  ],
  "blueprints": [
    {
      "name": "zap",
      "role": "umsetzer",
      "color": "c1",
      "prompt": "prompts/zap.md",
      "argv": [
        "true"
      ]
    },
    {
      "name": "ada",
      "role": "pruefer",
      "color": "c2",
      "prompt": "prompts/ada.md",
      "argv": [
        "true"
      ]
    },
    {
      "name": "mira",
      "role": "recherche",
      "color": "c3",
      "prompt": "prompts/mira.md",
      "argv": [
        "pi"
      ]
    }
  ],
  "teams": [
    {
      "name": "herdr-app",
      "repos": [
        %q
      ],
      "orchestrator": {
        "argv": [
          "true"
        ],
        "prompt": "prompts/orchestrator.md"
      },
      "members": [
        {
          "blueprint": "zap"
        },
        {
          "blueprint": "ada"
        },
        {
          "blueprint": "mira"
        }
      ],
      "reviewer": "ada",
      "max_sessions": 4
    }
  ],
  "max_sessions_total": 4
}
`, teamRepo(t))
	if got := rosterText(t, db); got != want {
		t.Fatalf("Roster =\n%s\nwill\n%s", got, want)
	}

	texts := eventTexts(t, db)
	if len(texts) != 1 || texts[0] != "Agent mira angelegt: Rolle recherche, Farbe c3, Programm pi" {
		t.Fatalf("Ereignisse = %q", texts)
	}
	prompt, found, err := db.PromptGet("prompts/mira.md")
	if err != nil || !found {
		t.Fatalf("Prompt: %v, gefunden=%v", err, found)
	}
	if !strings.Contains(prompt, "# mira") || !strings.Contains(prompt, "Rolle: recherche.") {
		t.Fatalf("Prompt = %q", prompt)
	}
	// config_set + prompt_set + Lesemodell
	if got := rev(t, db) - before; got != 3 {
		t.Fatalf("meta.rev += %d, will 3", got)
	}
	if count(t, db, "SELECT COUNT(*) FROM read_models WHERE key='index'") != 1 {
		t.Fatal("Lesemodell index fehlt")
	}
}

func TestPromptSetSchreibtPrompt(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HOME", filepath.Join(t.TempDir(), "home"))
	db := openTestDB(t)
	seedRoster(t, db)
	before := rev(t, db)

	session, err := LoadForPrompt(db)
	if err != nil {
		t.Fatal(err)
	}
	path, size, unknown, err := session.SavePrompt(db, "mensch", "zap", "Neu\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if path != "prompts/zap.md" || size != 4 || len(unknown) != 0 {
		t.Fatalf("SavePrompt = %q %d %q", path, size, unknown)
	}
	texts := eventTexts(t, db)
	if len(texts) != 1 || texts[0] != "Prompt prompts/zap.md gespeichert (4 Bytes)" {
		t.Fatalf("Ereignisse = %q", texts)
	}
	// Prompt (prompt_set + Lesemodell).
	if got := rev(t, db) - before; got != 2 {
		t.Fatalf("meta.rev += %d, will 2", got)
	}
}

func TestValidierungsfehlerSchreibenNichts(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HOME", filepath.Join(t.TempDir(), "home"))
	db := openTestDB(t)
	seedRoster(t, db)
	mustExec(t, db, "INSERT INTO templates(name,text,updated_at) VALUES ('bug','# Bug\n',1)")
	before := snapshot(t, db)

	calls := []struct {
		name string
		run  func() error
		want string
	}{
		{"Farbe", func() error {
			_, err := AddAgent(db, "mensch", "mira", "recherche", new("c9"), `["pi"]`, nil)
			return err
		}, "Farbe „c9“ gibt es nicht"},
		{"Name", func() error {
			_, err := AddBlueprint(db, "mensch", "Mira", "r", nil, `["pi"]`, nil)
			return err
		}, "ist ungültig"},
		{"argv", func() error {
			_, err := AddBlueprint(db, "mensch", "mira", "r", nil, `[]`, nil)
			return err
		}, "nicht-leere JSON-Liste"},
		{"dup", func() error {
			_, err := AddBlueprint(db, "mensch", "zap", "r", nil, `["pi"]`, nil)
			return err
		}, "gibt es schon"},
		{"setting", func() error {
			_, err := SetSetting(db, "mensch", "quatsch", "1", nil)
			return err
		}, "Unbekannte Einstellung"},
	}
	for _, call := range calls {
		err := call.run()
		if err == nil || !strings.Contains(err.Error(), call.want) {
			t.Errorf("%s = %v, will %q", call.name, err, call.want)
		}
		if after := snapshot(t, db); after != before {
			t.Fatalf("%s hat geschrieben:\n%s", call.name, diffText(before, after))
		}
	}
}

// TestUnbekannterPromptSchreibtNichts hält fest, dass ein unbekannter Prompt
// weder Roster noch Ablage verändert.
func TestUnbekannterPromptSchreibtNichts(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HOME", filepath.Join(t.TempDir(), "home"))
	db := openTestDB(t)
	seedRoster(t, db)

	session, err := LoadForPrompt(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := session.SavePrompt(db, "mensch", "gibtsnicht", "x", nil); err == nil ||
		!strings.Contains(err.Error(), "Unbekannter Prompt") {
		t.Fatalf("SavePrompt = %v", err)
	}
	if len(eventTexts(t, db)) != 0 {
		t.Fatal("Ereignis geschrieben")
	}
	if count(t, db, "SELECT COUNT(*) FROM prompts") != 3 {
		t.Fatal("Prompt geschrieben")
	}
}

func diffText(before, after string) string {
	lines := []string{}
	for _, line := range strings.Split(before, "\n") {
		if !strings.Contains(after, line+"\n") {
			lines = append(lines, "vorher: "+line)
		}
	}
	for _, line := range strings.Split(after, "\n") {
		if !strings.Contains(before, line+"\n") {
			lines = append(lines, "nachher: "+line)
		}
	}
	return strings.Join(lines, "\n")
}

func TestTeamAddUndSettingsPruefungen(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HOME", filepath.Join(t.TempDir(), "home"))
	db := openTestDB(t)
	seedRoster(t, db)
	repo := t.TempDir()

	// Prüfer muss Mitglied sein.
	if _, err := AddTeam(db, "mensch", "zwei", []string{repo},
		`[{"blueprint": "zap"}]`, nil, nil, new("ada"), nil, nil); err == nil ||
		!strings.Contains(err.Error(), "Prüfer muss Mitglied des Teams sein") {
		t.Fatalf("Prüfer = %v", err)
	}

	entry, err := AddTeam(db, "mensch", "zwei", []string{repo},
		`[{"blueprint": "zap"}]`, new(`["true"]`), nil, new("zap"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if name, _ := entry.Obj.GetOr("name").ScalarText(); name != "zwei" {
		t.Fatalf("Team = %q", name)
	}
	// Der Orchestrator-Prompt des ersten Teams wird übernommen.
	prompt, found, err := db.PromptGet("prompts/orchestrator-zwei.md")
	if err != nil || !found || prompt != "# Orchestrator\n" {
		t.Fatalf("Orchestrator-Prompt = %q, %v, %v", prompt, found, err)
	}

	text, err := SetSetting(db, "mensch", "max_sessions", "3", nil)
	if err != nil || text != "max_sessions: 4 → 3" {
		t.Fatalf("max_sessions = %q, %v", text, err)
	}
	text, err = SetSetting(db, "mensch", "tick_doing_minutes", "30", nil)
	if err != nil || text != "tick_doing_minutes: — → 30" {
		t.Fatalf("tick = %q, %v", text, err)
	}
	text, err = SetSetting(db, "mensch", "orchestrator_idle_minutes", "20", new("zwei"))
	if err != nil || text != "orchestrator_idle_minutes (zwei): — → 20" {
		t.Fatalf("idle = %q, %v", text, err)
	}
}
