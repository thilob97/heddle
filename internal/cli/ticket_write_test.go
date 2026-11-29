// Tests für die Ticketbefehle über die CLI: Ausgabe, Ablage und Lesemodelle.
package cli

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

// prepareTicketDB legt eine Ablage mit Vertragsschema, umgestelltem Roster
// und einem Team für `repo` an.
func prepareTicketDB(t *testing.T) (*store.DB, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	t.Setenv("HOME", filepath.Join(home, "home"))
	t.Setenv("HEDDLE_NOW", "1800000000000")
	t.Setenv("HEDDLE_TICK_AUTOSTART", "0")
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
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "init", "-q", "-b", "main", repo).Run(); err != nil {
		t.Fatalf("git init: %v", err)
	}
	rosterText := `{
  "fabrics": [{"name": "standard", "note": ""}],
  "max_sessions": 4,
  "max_sessions_total": 4,
  "reviewer": "ada",
  "orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
  "blueprints": [
    {"name": "zap", "role": "umsetzer", "color": "c1", "prompt": "prompts/zap.md", "argv": ["true"]},
    {"name": "ada", "role": "pruefer", "color": "c2", "prompt": "prompts/ada.md", "argv": ["true"]}
  ],
  "agents": [],
	"teams": [{
    "name": "herdr-app",
    "fabric": "standard",
    "repos": [` + string(repoJSON(t, repo)) + `],
    "orchestrator": {"argv": ["true"], "prompt": "prompts/orchestrator.md"},
    "members": [{"blueprint": "zap"}, {"blueprint": "ada"}],
    "reviewer": "ada",
    "max_sessions": 4
  }]
}`
	if _, err := sqlDB.Exec("INSERT INTO config(key,value,updated_at) VALUES ('roster',?,1)", rosterText); err != nil {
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
	if _, err := sqlDB.Exec(
		"INSERT INTO templates(name,text,updated_at) VALUES ('bug','# Fehler\n{satz}\n',1)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return &store.DB{SQL: sqlDB, Home: home}, home, repo
}

// repoJSON quotet einen Pfad für das Roster-JSON: Windows-Pfade enthalten
// Backslashes, die sonst als JSON-Escapes gelesen würden.
func repoJSON(t *testing.T, path string) string {
	t.Helper()
	data, err := json.Marshal(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// createTicket legt ein Ticket über `new --no-wake` an und liefert die ID.
func createTicket(t *testing.T, repo, sentence string) string {
	t.Helper()
	stdout, stderr, err := runWrite(t, cmdNew, sentence, "--repo", repo, "--no-wake")
	if err != nil {
		t.Fatalf("new: %v (%s)", err, stderr)
	}
	return strings.TrimSpace(stdout)
}

func queryText(t *testing.T, db *store.DB, query string, args ...any) string {
	t.Helper()
	var text string
	if err := db.SQL.QueryRow(query, args...).Scan(&text); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return text
}

func TestNewLegtTicketUndLesemodelleAn(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "  Ein   Satz  ")
	if tid != "T-1" {
		t.Fatalf("ID = %q", tid)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.title') FROM tickets WHERE id=?", tid); got != "Ein Satz" {
		t.Fatalf("Titel = %q", got)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.body') FROM tickets WHERE id=?", tid); got != "## Auftrag\nEin Satz" {
		t.Fatalf("Body = %q", got)
	}
	resolved, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got := queryText(t, db, "SELECT repo FROM tickets WHERE id=?", tid); filepath.ToSlash(got) != filepath.ToSlash(resolved) {
		t.Fatalf("Repo = %q, will %q", got, resolved)
	}
	if got := queryText(t, db, "SELECT value FROM counter WHERE id=1"); got != "2" {
		t.Fatalf("counter = %q", got)
	}
	if got := queryText(t, db, "SELECT kind FROM events WHERE ticket=?", tid); got != "created" {
		t.Fatalf("Ereignis = %q", got)
	}
	model := queryText(t, db, "SELECT value FROM read_models WHERE key=?", "ticket:"+tid)
	if !strings.Contains(model, `"title": "Ein Satz"`) || !strings.Contains(model, `"waits"`) {
		t.Fatalf("Lesemodell = %q", model)
	}
	if got := queryText(t, db, "SELECT value FROM meta WHERE key='rev'"); got != "1" {
		t.Fatalf("rev = %q", got)
	}
	if got := queryText(t, db, "SELECT json_extract(value,'$.tickets[0].id') FROM read_models WHERE key='index'"); got != tid {
		t.Fatalf("Index = %q", got)
	}
}

func TestNewMitVorlageUndElternpruefungen(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	stdout, _, err := runWrite(t, cmdNew, "Der Knopf klemmt", "--repo", repo,
		"--template", "bug", "--no-wake")
	if err != nil {
		t.Fatal(err)
	}
	tid := strings.TrimSpace(stdout)
	if got := queryText(t, db, "SELECT json_extract(data,'$.body') FROM tickets WHERE id=?", tid); got != "# Fehler\nDer Knopf klemmt\n" {
		t.Fatalf("Body = %q", got)
	}
	_, _, err = runWrite(t, cmdNew, "Unbekannt", "--repo", repo, "--template", "gibtsnicht", "--no-wake")
	if err == nil || !strings.Contains(err.Error(), "Unbekannte Vorlage") {
		t.Fatalf("Fehler = %v", err)
	}
	// Ein Ticket ohne Repo kann keine Unter-Tickets haben.
	if _, err := db.SQL.Exec("UPDATE tickets SET data=json_remove(data,'$.repo'), repo=NULL WHERE id=?", tid); err != nil {
		t.Fatal(err)
	}
	_, _, err = runWrite(t, cmdNew, "Kind", "--parent", tid, "--no-wake")
	if err == nil || !strings.Contains(err.Error(), "hat kein Repo") {
		t.Fatalf("Fehler = %v", err)
	}
}

func TestCommentOhneErwaehnungSchreibtZeileUndModell(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "Kommentar")
	stdout, _, err := runWrite(t, cmdComment, tid, "--from", "zap", "hallo welt")
	if err != nil || stdout != "" {
		t.Fatalf("comment = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT text FROM comments WHERE ticket=? AND n=1", tid); got != "hallo welt" {
		t.Fatalf("Kommentar = %q", got)
	}
	if got := queryText(t, db, "SELECT mentions FROM comments WHERE ticket=?", tid); got != "[]" {
		t.Fatalf("mentions = %q", got)
	}
	if got := queryText(t, db, "SELECT kind FROM events WHERE ticket=? AND kind='comment'", tid); got != "comment" {
		t.Fatalf("Ereignis = %q", got)
	}
	model := queryText(t, db, "SELECT value FROM read_models WHERE key=?", "ticket:"+tid)
	if !strings.Contains(model, `"text": "hallo welt"`) {
		t.Fatalf("Modell = %q", model)
	}
	// Eine Erwähnung weckt jetzt nativ; `mensch` kommt ohne hc in `waiting`.
	stdout, _, err = runWrite(t, cmdComment, tid, "--from", "zap", "@mensch bitte")
	if err != nil || stdout != "@mensch: unterdrückt: mensch\n" {
		t.Fatalf("Erwähnung = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.waiting[0]') FROM tickets WHERE id=?", tid); got != "mensch" {
		t.Fatalf("waiting = %q", got)
	}
	// Leerer Kommentar bleibt ein Bedienfehler.
	_, _, err = runWrite(t, cmdComment, tid, "--from", "zap", "   ")
	if err == nil || !strings.Contains(err.Error(), "Kommentar ist leer") {
		t.Fatalf("leer = %v", err)
	}
}

func TestStatusUndAssign(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "Status")
	stdout, _, err := runWrite(t, cmdStatus, tid, "todo", "--from", "zap")
	if err != nil || stdout != tid+": draft → todo\n" {
		t.Fatalf("status = %q, %v", stdout, err)
	}
	if _, _, err := runWrite(t, cmdStatus, tid, "done", "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "nur über heddle accept") {
		t.Fatalf("done = %v", err)
	}
	if _, _, err := runWrite(t, cmdStatus, "T-9999", "todo", "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "gibt es nicht") {
		t.Fatalf("unbekannt = %v", err)
	}
	stdout, _, err = runWrite(t, cmdAssign, tid, "ada", "--from", "mensch")
	if err != nil || stdout != tid+": zuständig ist ada\n" {
		t.Fatalf("assign = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT assignee FROM tickets WHERE id=?", tid); got != "ada" {
		t.Fatalf("assignee = %q", got)
	}
	if got := queryText(t, db, "SELECT target FROM events WHERE ticket=? AND kind='assigned'", tid); got != "ada" {
		t.Fatalf("Ereignis = %q", got)
	}
	if _, _, err := runWrite(t, cmdAssign, tid, "gibtsnicht", "--from", "mensch"); err == nil ||
		!strings.Contains(err.Error(), "gehört nicht zu Team") {
		t.Fatalf("unbekannter Agent = %v", err)
	}
}

func TestEditAendertFelder(t *testing.T) {
	db, home, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "Bearbeiten")
	bodyFile := filepath.Join(home, "body.md")
	if err := os.WriteFile(bodyFile, []byte("Aus Datei.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	stdout, _, err := runWrite(t, cmdEdit, tid, "--title", "Neu", "--body-file", bodyFile,
		"--base", "", "--max-cost", "1,5", "--from", "zap")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != tid+": geändert (Titel, Body, Basis, Kostenlimit)\n" {
		t.Fatalf("edit = %q", stdout)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.max_cost') FROM tickets WHERE id=?", tid); got != "1.5" {
		t.Fatalf("max_cost = %q", got)
	}
	if got := queryText(t, db, "SELECT json_type(data,'$.base') FROM tickets WHERE id=?", tid); got != "null" {
		t.Fatalf("base = %q", got)
	}
	if _, _, err := runWrite(t, cmdEdit, tid, "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "Nichts zu ändern") {
		t.Fatalf("leer = %v", err)
	}
	if _, _, err := runWrite(t, cmdEdit, tid, "--max-cost", "abc", "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "Ungültiges Kostenlimit: 'abc'") {
		t.Fatalf("Kostenlimit = %v", err)
	}
	if _, _, err := runWrite(t, cmdEdit, tid, "--max-cost", "-1", "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "Kostenlimit muss eine Zahl ab 0 sein: '-1'") {
		t.Fatalf("negatives Kostenlimit = %v", err)
	}
}

func TestLinkAddUndRemove(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	first := createTicket(t, repo, "Erstes")
	second := createTicket(t, repo, "Zweites")
	third := createTicket(t, repo, "Drittes")
	stdout, _, err := runWrite(t, cmdLink, second, "--blocked-by", first, third, "--from", "mensch")
	if err != nil || stdout != second+": blockiert durch "+first+", "+third+"\n" {
		t.Fatalf("link = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.blocked_by[0]') FROM tickets WHERE id=?", second); got != first {
		t.Fatalf("blocked_by = %q", got)
	}
	if _, _, err := runWrite(t, cmdLink, second, "--blocked-by", second, "--from", "mensch"); err == nil ||
		!strings.Contains(err.Error(), "nicht auf sich selbst") {
		t.Fatalf("selbst = %v", err)
	}
	// Entfernen, solange ein Blocker offen bleibt, bleibt nativ.
	stdout, _, err = runWrite(t, cmdLink, second, "--remove", first, "--from", "mensch")
	if err != nil || stdout != second+": blockiert durch "+third+"\n" {
		t.Fatalf("remove = %q, %v", stdout, err)
	}
	if _, _, err = runWrite(t, cmdLink, second, "--remove", first, "--from", "mensch"); err == nil ||
		!strings.Contains(err.Error(), "nichts zu entfernen") {
		t.Fatalf("remove leer = %v", err)
	}
	// Ohne offene Blockade startet autostart; das Ticket ist noch Entwurf,
	// also wird nur der Grund vermerkt.
	if _, err := db.SQL.Exec("UPDATE tickets SET status='done' WHERE id=?", third); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runWrite(t, cmdLink, second, "--remove", third, "--from", "mensch")
	if err != nil || stdout != second+": blockiert durch nichts\n" {
		t.Fatalf("autostart remove = %q, %v", stdout, err)
	}
	if !strings.Contains(stderr, "automatisch nicht gestartet: Status draft") {
		t.Fatalf("autostart stderr = %q", stderr)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.blocked_by') FROM tickets WHERE id=?", second); got != "[]" {
		t.Fatalf("blocked_by = %q", got)
	}
}

func TestAttachLegtBytesUndCacheAn(t *testing.T) {
	db, home, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "Bild")
	source := filepath.Join(home, "Mein Foto.PNG")
	if err := os.WriteFile(source, []byte("\x89PNG-eins"), 0o666); err != nil {
		t.Fatal(err)
	}
	stdout, _, err := runWrite(t, cmdAttach, tid, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "![mein-foto.png](" + filepath.Join(home, "cache", "attachments", tid, "1-mein-foto.png") + ")"
	if strings.TrimSpace(stdout) != want {
		t.Fatalf("attach = %q", stdout)
	}
	cache := filepath.Join(home, "cache", "attachments", tid, "1-mein-foto.png")
	data, err := os.ReadFile(cache)
	if err != nil || string(data) != "\x89PNG-eins" {
		t.Fatalf("Cache = %q, %v", data, err)
	}
	if got := queryText(t, db, "SELECT mime FROM attachments WHERE ticket=?", tid); got != "image/png" {
		t.Fatalf("mime = %q", got)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.body') FROM tickets WHERE id=?", tid); !strings.HasSuffix(got, want+"\n") {
		t.Fatalf("Body = %q", got)
	}
	// Dasselbe Bild wird nicht doppelt abgelegt.
	stdout, _, err = runWrite(t, cmdAttach, tid, source)
	if err != nil || strings.TrimSpace(stdout) != want {
		t.Fatalf("zweites attach = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT COUNT(*) FROM attachments WHERE ticket=?", tid); got != "1" {
		t.Fatalf("Anhänge = %q", got)
	}
	if _, _, err := runWrite(t, cmdAttach, tid, filepath.Join(home, "fehlt.png")); err == nil ||
		!strings.Contains(err.Error(), "gibt es nicht") {
		t.Fatalf("fehlt = %v", err)
	}
	text := filepath.Join(home, "notiz.txt")
	if err := os.WriteFile(text, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runWrite(t, cmdAttach, tid, text); err == nil ||
		!strings.Contains(err.Error(), "Nur Bilder") {
		t.Fatalf("Endung = %v", err)
	}
}

func TestLessonUndDecideVorschlaege(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	tid := createTicket(t, repo, "Vorschläge")
	stdout, _, err := runWrite(t, cmdLesson, "propose", tid, "Immer erst lesen.", "--from", "zap")
	if err != nil || !strings.Contains(stdout, "Lehren-Vorschlag L1 angelegt: Immer erst lesen.") {
		t.Fatalf("lesson propose = %q, %v", stdout, err)
	}
	stdout, _, err = runWrite(t, cmdLesson, "discard", tid, "l1", "--from", "zap")
	if err != nil || !strings.Contains(stdout, "Lehren-Vorschlag L1 verworfen") {
		t.Fatalf("lesson discard = %q, %v", stdout, err)
	}
	if got := queryText(t, db, "SELECT json_extract(data,'$.lesson_proposals') FROM tickets WHERE id=?", tid); got != "null" && got != "[]" {
		t.Fatalf("Vorschläge = %q", got)
	}
	if _, _, err := runWrite(t, cmdLesson, "confirm", tid, "L1", "--from", "zap"); err == nil ||
		!strings.Contains(err.Error(), "gibt es nicht") {
		t.Fatalf("lesson confirm ohne Vorschlag = %v", err)
	}
	if _, _, err := runWrite(t, cmdLesson, "propose", tid, "Noch eine Lehre.", "--from", "zap"); err != nil {
		t.Fatalf("lesson propose zwei = %v", err)
	}
	stdout, _, err = runWrite(t, cmdLesson, "confirm", tid, "L1", "--from", "mensch")
	if err != nil || !strings.Contains(stdout, "Lehre bestätigt in") {
		t.Fatalf("lesson confirm = %q, %v", stdout, err)
	}

	stdout, _, err = runWrite(t, cmdDecide, "propose", tid, "Wir nehmen SQLite.",
		"--reason", "Ein File.", "--from", "zap")
	if err != nil || !strings.Contains(stdout, "Entscheidungs-Vorschlag D1 angelegt") {
		t.Fatalf("decide propose = %q, %v", stdout, err)
	}
	stdout, _, err = runWrite(t, cmdDecide, "list")
	if err != nil || !strings.Contains(stdout, tid+" D1 · zap · Wir nehmen SQLite.") ||
		!strings.Contains(stdout, "· Begründung: Ein File.") {
		t.Fatalf("decide list = %q, %v", stdout, err)
	}
	stdout, _, err = runWrite(t, cmdDecide, "reject", tid, "d1", "--from", "zap")
	if err != nil || !strings.Contains(stdout, "Entscheidungs-Vorschlag D1 verworfen") {
		t.Fatalf("decide reject = %q, %v", stdout, err)
	}
	if _, _, err := runWrite(t, cmdDecide, "confirm", tid, "D1", "--from", "mensch"); err == nil ||
		!strings.Contains(err.Error(), "gibt es nicht") {
		t.Fatalf("decide confirm ohne Vorschlag = %v", err)
	}
	if _, _, err := runWrite(t, cmdDecide, "propose", tid, "Wir nehmen SQLite.",
		"--reason", "Ein File.", "--from", "zap"); err != nil {
		t.Fatalf("decide propose zwei = %v", err)
	}
	stdout, _, err = runWrite(t, cmdDecide, "confirm", tid, "D1", "--from", "mensch")
	if err != nil || !strings.Contains(stdout, "Entscheidung bestätigt in") {
		t.Fatalf("decide confirm = %q, %v", stdout, err)
	}
	stdout, _, err = runWrite(t, cmdDecide, "propose", tid, "Direkt.", "--from", "mensch")
	if err != nil || !strings.Contains(stdout, "Entscheidung bestätigt in") {
		t.Fatalf("decide mensch = %q, %v", stdout, err)
	}
}

func TestTicketBefehleGebenWeckpfadeWeiter(t *testing.T) {
	db, _, repo := prepareTicketDB(t)
	for _, name := range []string{"drop", "close", "dispatch", "accept", "map", "issue"} {
		if _, registered := commands[name]; !registered {
			t.Fatalf("%s gehört jetzt heddle", name)
		}
	}
	if _, registered := commands["reject"]; !registered {
		t.Fatal("reject gehört jetzt heddle")
	}
	if _, registered := commands["wake"]; !registered {
		t.Fatal("wake gehört jetzt heddle")
	}
	// Ohne Roster weckt `new` niemanden und braucht kein `hc`.
	if _, err := db.SQL.Exec("DELETE FROM config WHERE key='roster'"); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runWrite(t, cmdNew, "Ohne no-wake", "--repo", repo, "--from", "zap")
	if err != nil {
		t.Fatalf("new ohne --no-wake = %v (%s)", err, stderr)
	}
	if !strings.Contains(stderr, "Warnung: Roster fehlt") {
		t.Fatalf("stderr = %q", stderr)
	}
	tid := strings.TrimSpace(stdout)
	if got := queryText(t, db, "SELECT text FROM comments WHERE ticket=? AND n=1", tid); got != "@orchestrator bitte ausformulieren und verteilen" {
		t.Fatalf("Kommentar = %q", got)
	}
}
