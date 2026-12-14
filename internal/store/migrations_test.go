package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

// ablageV5 baut eine Ablage im Stand von Schema 5 (eingefrorene Kopie in
// testdata) mit den angegebenen Prompts und Roster.
func ablageV5(t *testing.T, prompts map[string]string, roster string) string {
	t.Helper()
	home := t.TempDir()
	conn, err := sql.Open("sqlite", store.SQLiteDSN(filepath.Join(home, "heddle.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	schema, err := os.ReadFile("testdata/schema-v5.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	for _, statement := range []string{text, "PRAGMA user_version=5"} {
		if _, err := conn.Exec(statement); err != nil {
			t.Fatalf("Schema 5: %v", err)
		}
	}
	for path, body := range prompts {
		if _, err := conn.Exec("INSERT INTO prompts(path,text,updated_at) VALUES (?,?,1)", path, body); err != nil {
			t.Fatal(err)
		}
	}
	if roster != "" {
		if _, err := conn.Exec("INSERT INTO config(key,value,updated_at) VALUES ('roster',?,1)", roster); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func promptText(t *testing.T, home, path string) string {
	t.Helper()
	conn, err := sql.Open("sqlite", store.SQLiteDSN(filepath.Join(home, "heddle.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var text string
	if err := conn.QueryRow("SELECT text FROM prompts WHERE path=?", path).Scan(&text); err != nil {
		t.Fatalf("Prompt %s: %v", path, err)
	}
	return text
}

func freshPrompt(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := store.Ensure(home); err != nil {
		t.Fatal(err)
	}
	return promptText(t, home, "prompts/orchestrator.md")
}

// TestSchemaVersionFolgtDenMigrationen hält SchemaVersion und die Liste gleich.
func TestSchemaVersionFolgtDenMigrationen(t *testing.T) {
	last := store.Migrations[len(store.Migrations)-1].Version
	if store.SchemaVersion != last || store.BaseSchemaVersion+len(store.Migrations) != last {
		t.Fatalf("SchemaVersion %d, letzte Migration %d, Basis %d + %d Schritte",
			store.SchemaVersion, last, store.BaseSchemaVersion, len(store.Migrations))
	}
	for index, step := range store.Migrations {
		if step.Version != store.BaseSchemaVersion+index+1 || step.Name == "" || step.Apply == nil {
			t.Fatalf("Migration %d ist lückenhaft: %+v", index, step)
		}
	}
}

// TestMigrationenErgebenFrischeAblage: Eine hochgezogene Ablage hat dasselbe
// Schema und denselben Standard-Prompt wie eine frische.
func TestMigrationenErgebenFrischeAblage(t *testing.T) {
	home := ablageV5(t, map[string]string{"prompts/orchestrator.md": store.OrchestratorPromptV5}, "")
	report, err := store.Migrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "migrated" || report.From != 5 || report.Schema != store.SchemaVersion {
		t.Fatalf("Bericht %+v", report)
	}
	if report.Backup == "" || !fileThere(report.Backup) {
		t.Fatalf("Sicherung fehlt: %q", report.Backup)
	}
	fresh := t.TempDir()
	if err := store.Ensure(fresh); err != nil {
		t.Fatal(err)
	}
	migrated, err := store.SchemaDump(filepath.Join(home, "heddle.db"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := store.SchemaDump(filepath.Join(fresh, "heddle.db"))
	if err != nil {
		t.Fatal(err)
	}
	if string(migrated) != string(want) {
		t.Fatalf("Schema nach Migration weicht ab:\n%s\n--- frisch ---\n%s", migrated, want)
	}
	if got := promptText(t, home, "prompts/orchestrator.md"); got != freshPrompt(t) {
		t.Fatalf("Standard-Prompt nicht ersetzt:\n%s", got)
	}
	if len(report.History) != len(store.Migrations) {
		t.Fatalf("Verlauf %+v", report.History)
	}
}

// TestMigrationErgaenztEigenePromptsUndLaesstVorhandeneStehen deckt alle
// Zweige der Prompt-Migration ab, auch Team-Orchestratoren aus dem Roster.
func TestMigrationErgaenztEigenePromptsUndLaesstVorhandeneStehen(t *testing.T) {
	own := "# Mein Orchestrator\n\nEigene Regeln.\n\n## Lehren\n\n{lessons}\n"
	tail := "# Team B\n\nOhne Lehren-Abschnitt.\n"
	done := "# Schon da\n\n## Abnahmekriterien\n\neigene Fassung\n"
	roster := `{"teams":[{"name":"a","orchestrator":{"prompt":"prompts/team-b.md"}},` +
		`{"name":"c","orchestrator":{"prompt":"prompts/team-c.md"}}]}`
	home := ablageV5(t, map[string]string{
		"prompts/orchestrator.md": own,
		"prompts/team-b.md":       tail,
		"prompts/team-c.md":       done,
		"prompts/zap.md":          "# Zap\n",
	}, roster)
	report, err := store.Migrate(home)
	if err != nil {
		t.Fatal(err)
	}
	got := promptText(t, home, "prompts/orchestrator.md")
	if !strings.Contains(got, "Eigene Regeln.") || !strings.Contains(got, "--from orchestrator") ||
		strings.Index(got, "## Abnahmekriterien") > strings.Index(got, "## Lehren") {
		t.Fatalf("eigener Prompt falsch ergänzt:\n%s", got)
	}
	if got := promptText(t, home, "prompts/team-b.md"); !strings.HasPrefix(got, tail) ||
		!strings.Contains(got, "## Abnahmekriterien") {
		t.Fatalf("Team-Prompt nicht ergänzt:\n%s", got)
	}
	if got := promptText(t, home, "prompts/team-c.md"); got != done {
		t.Fatalf("vorhandener Abschnitt verändert:\n%s", got)
	}
	if got := promptText(t, home, "prompts/zap.md"); got != "# Zap\n" {
		t.Fatalf("fremder Prompt verändert:\n%s", got)
	}
	note := report.Applied[0].Note
	for _, part := range []string{"um den Abschnitt ergänzt", "hatte den Abschnitt schon"} {
		if !strings.Contains(note, part) {
			t.Fatalf("Notiz %q ohne %q", note, part)
		}
	}
	// Ein zweiter Lauf ist ein No-op ohne neue Sicherung.
	again, err := store.Migrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != "current" || again.Backup != "" || len(again.Applied) != 0 {
		t.Fatalf("zweiter Lauf %+v", again)
	}
}

// TestEnsureZiehtHochUndLehntNeueresSchemaAb: jeder Befehl migriert über
// Ensure; eine Ablage eines neueren heddle bleibt unangetastet.
func TestEnsureZiehtHochUndLehntNeueresSchemaAb(t *testing.T) {
	home := ablageV5(t, nil, "")
	if err := store.Ensure(home); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("nach Ensure nicht lesbar: %v", err)
	}
	db.Close()

	newer := ablageV5(t, nil, "")
	conn, err := sql.Open("sqlite", store.SQLiteDSN(filepath.Join(newer, "heddle.db")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	err = store.Ensure(newer)
	if err == nil || !strings.Contains(err.Error(), "Schema 99 stammt von einem neueren heddle") {
		t.Fatalf("Ensure = %v", err)
	}
}

func fileThere(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
