package store_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/store"
)

// TestMigrationVierAufFuenf baut eine realistische Schema-4-Ablage (Schema aus
// dem Vertrag, Altakteur `fab`, Workflow-Aktion `fab`, relativer Anhangspfad)
// und prüft die Migration auf Schema 5.
func TestMigrationVierAufFuenf(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HEDDLE_ROSTER", filepath.Join(home, "roster.json"))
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
	ticket := `{"id": "T-1", "number": 1, "title": "Alt", "status": "review", ` +
		`"body": "Der Satz nennt fab nur als Wort.", "created_by": "fab", ` +
		`"verdict": {"by": "fab", "text": "pass"}, ` +
		`"decision_proposals": [{"by": "fab", "text": "so"}], ` +
		`"comments": [{"n": 1, "author": "fab", "text": "Migration"}], ` +
		`"attachments": [{"name": "bild.png", "position": 1, "path": "data/fabric/cache/attachments/T-1/1-bild.png"}]}`
	workflow := `{"name": "Nacht", "nodes": [{"id": "a", "type": "action", ` +
		`"action": "fab", "command": "list"}], "edges": []}`
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO tickets(id,number,data,title,status) VALUES (?,?,?,?,?)",
			[]any{"T-1", 1, ticket, "Alt", "review"}},
		{"INSERT INTO comments(ticket,n,author,text) VALUES (?,?,?,?)",
			[]any{"T-1", 1, "fab", "Migration"}},
		{"INSERT INTO events(at,kind,ticket,actor,text) VALUES (?,?,?,?,?)",
			[]any{1000, "created", "T-1", "fab", "angelegt"}},
		{"INSERT INTO workflows(name,data) VALUES (?,?)",
			[]any{"Nacht", workflow}},
		{"INSERT INTO attachments(ticket,position,name,path,data,mime) VALUES (?,?,?,?,?,?)",
			[]any{"T-1", 1, "bild.png", "data/fabric/cache/attachments/T-1/1-bild.png", []byte("png"), "image/png"}},
		{"INSERT INTO read_models(key,value,updated_at) VALUES (?,?,?)",
			[]any{"index", `{"tickets": []}`, 1000}},
	} {
		if _, err := conn.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("%s: %v", statement.query, err)
		}
	}
	conn.Close()

	if err := bootstrap.EnsureHome(home); err != nil {
		t.Fatalf("EnsureHome: %v", err)
	}
	conn, err = sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 5 {
		t.Fatalf("Schema = %d, will 5", version)
	}
	checks := map[string]string{
		"SELECT actor FROM events WHERE ticket='T-1'":     "heddle",
		"SELECT author FROM comments WHERE ticket='T-1'":  "heddle",
		"SELECT path FROM attachments WHERE ticket='T-1'": filepath.Join(home, "cache", "attachments", "T-1", "1-bild.png"),
	}
	for query, want := range checks {
		var got string
		if err := conn.QueryRow(query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if got != want {
			t.Errorf("%s = %q, will %q", query, got, want)
		}
	}
	var data, workflowData, readModels sql.NullString
	if err := conn.QueryRow("SELECT data FROM tickets WHERE id='T-1'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data.String, `"created_by": "heddle"`) ||
		!strings.Contains(data.String, `"by": "heddle"`) {
		t.Errorf("Akteur im Ticket nicht umbenannt: %s", data.String)
	}
	if !strings.Contains(data.String, "fab nur als Wort") {
		t.Errorf("Ticket-Text wurde verändert: %s", data.String)
	}
	if err := conn.QueryRow("SELECT data FROM workflows WHERE name='Nacht'").Scan(&workflowData); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(workflowData.String, `"action": "heddle"`) {
		t.Errorf("Workflow-Aktion nicht umgestellt: %s", workflowData.String)
	}
	if err := conn.QueryRow(
		"SELECT value FROM read_models WHERE key LIKE 'ticket:%'").Scan(&readModels); err != nil {
		t.Fatal(err)
	}
	escaped, err := json.Marshal(filepath.Join(home, "cache", "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readModels.String, strings.Trim(string(escaped), `"`)) {
		t.Errorf("Lesemodell nennt keinen absoluten Anhangspfad: %s", readModels.String)
	}
}

// TestMigrateMeldetAdoptionUndSchema baut eine Schema-4-Datei als fabric.db
// und prüft den Migrationsbericht samt zweitem Lauf.
func TestMigrateMeldetAdoptionUndSchema(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	t.Setenv("HEDDLE_ROSTER", filepath.Join(home, "roster.json"))
	path := filepath.Join(home, "fabric.db")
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
			t.Fatal(err)
		}
	}
	conn.Close()

	report, err := bootstrap.Migrate(false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "upgraded" || !report.Adopted ||
		report.SchemaFrom != 4 || report.SchemaTo != 5 {
		t.Fatalf("Bericht = %+v", report)
	}
	if _, err := os.Stat(filepath.Join(home, "heddle.db")); err != nil {
		t.Fatalf("heddle.db fehlt: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("fabric.db blieb liegen: %v", err)
	}

	second, err := bootstrap.Migrate(false)
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != "empty" || second.Adopted || second.SchemaTo != 5 {
		t.Fatalf("zweiter Bericht = %+v", second)
	}
}
