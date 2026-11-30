package store_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

// TestEnsureLegtFrischeDatenbankAn prüft den frischen Aufbau und dass ein
// zweiter Aufruf nichts mehr ändert.
func TestEnsureLegtFrischeDatenbankAn(t *testing.T) {
	home := t.TempDir()
	if err := store.Ensure(home); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	path := filepath.Join(home, "heddle.db")
	conn, err := sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != store.SchemaVersion {
		t.Fatalf("Schema = %d, will %d", version, store.SchemaVersion)
	}
	for _, table := range []string{
		"tickets", "comments", "sessions", "attachments", "events", "counter",
		"meta", "read_models", "autopilot_log", "config", "prompts", "templates",
		"workflows", "flow_runs", "flow_steps", "pipeline_runs", "pipeline_steps",
	} {
		var found int
		if err := conn.QueryRow(
			"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?",
			table).Scan(&found); err != nil {
			t.Fatal(err)
		}
		if found != 1 {
			t.Errorf("Tabelle %s fehlt", table)
		}
	}
	var prompts int
	if err := conn.QueryRow("SELECT COUNT(*) FROM prompts").Scan(&prompts); err != nil {
		t.Fatal(err)
	}
	if prompts != 2 {
		t.Errorf("Prompts = %d, will 2", prompts)
	}
	if err := store.Ensure(home); err != nil {
		t.Fatalf("zweites Ensure: %v", err)
	}
}

// TestEnsureLehntAltesSchemaAb hält die klare Meldung für eine Datenbank aus
// einer älteren Version fest.
func TestEnsureLehntAltesSchemaAb(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "heddle.db")
	conn, err := sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../docs/contract/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	for _, statement := range []string{text, "PRAGMA user_version=4"} {
		if _, err := conn.Exec(statement); err != nil {
			t.Fatalf("Schema 4: %v", err)
		}
	}
	conn.Close()

	err = store.Ensure(home)
	want := fmt.Sprintf("%s: Schema 4 wird nicht unterstützt (erwartet %d)", path, store.SchemaVersion)
	if err == nil || err.Error() != want {
		t.Fatalf("Ensure = %v, will %q", err, want)
	}
}

// TestMigrateLegtAnUndMeldetAktuell prüft beide Zustände des Befehls.
func TestMigrateLegtAnUndMeldetAktuell(t *testing.T) {
	home := t.TempDir()
	report, err := store.Migrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "created" || report.DB != filepath.Join(home, "heddle.db") {
		t.Fatalf("Bericht = %+v", report)
	}
	if _, err := os.Stat(report.DB); err != nil {
		t.Fatalf("heddle.db fehlt: %v", err)
	}

	second, err := store.Migrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != "current" || second.DB != report.DB {
		t.Fatalf("zweiter Bericht = %+v", second)
	}
}
