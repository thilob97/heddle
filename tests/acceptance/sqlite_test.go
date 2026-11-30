package acceptance_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

func sqliteOpen(t *testing.T, path string) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", store.SQLiteDSN(path))
	if err != nil {
		t.Fatalf("SQLite %s: %v", path, err)
	}
	return conn
}

// sqliteDropDB entfernt die Datenbank, damit die Altdatei-Migration greift.
func sqliteDropDB(c *acc.Case) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(filepath.Join(c.Home, "heddle.db"+suffix))
	}
}

func sqliteLegacyEntries(c *acc.Case) []string {
	folder := filepath.Join(c.Home, "legacy")
	entries, err := os.ReadDir(folder)
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	sort.Strings(out)
	return out
}

func sqliteNewestLegacyFiles(c *acc.Case) string {
	folder := filepath.Join(c.Home, "legacy")
	entries, err := os.ReadDir(folder)
	if err != nil {
		c.T.Fatalf("legacy: %v", err)
	}
	names := []string{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "files-") {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		c.T.Fatalf("kein legacy/files-* nach der Migration")
	}
	sort.Strings(names)
	return filepath.Join(folder, names[len(names)-1])
}

func sqliteLegacyFilesEntries(c *acc.Case) []string {
	newest := sqliteNewestLegacyFiles(c)
	entries, err := os.ReadDir(newest)
	if err != nil {
		c.T.Fatalf("legacy-Inhalt: %v", err)
	}
	out := []string{}
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	sort.Strings(out)
	return out
}

// sqliteLegacyFixture schreibt die Altdateien der Python-Suite.
func sqliteLegacyFixture(c *acc.Case) {
	sqliteDropDB(c)
	first := map[string]any{
		"id": "T-1", "title": "Altes Ticket", "status": "todo",
		"body": "Auftrag", "created_at": 1000, "updated_at": 2000,
		"eigenes_feld": map[string]any{"bleibt": true},
		"waiting":      []any{"mensch"},
		"comments": []any{
			map[string]any{"at": 1100, "author": "zap", "text": "erster", "mentions": []any{"ada"}},
			map[string]any{"at": 1200, "author": "ada", "text": "zweiter", "mentions": []any{}},
		},
		"sessions": []any{
			map[string]any{"agent": "zap", "name": "heddle-zap-t-1", "terminal": "t1", "started_at": 1500},
		},
		"attachments": []any{
			map[string]any{"name": "bild.png", "path": "attachments/T-1/bild.png", "at": 1600},
		},
	}
	second := map[string]any{
		"id": "T-2", "title": "Zweites Ticket", "status": "done", "comments": []any{},
	}
	sqliteWriteJSON(c, filepath.Join(c.Home, "tickets", "T-1.json"), first)
	sqliteWriteJSON(c, filepath.Join(c.Home, "tickets", "T-2.json"), second)
	c.WriteFile(filepath.Join(c.Home, "counter"), "3\n")
	events := []map[string]any{
		{"at": 10, "kind": "created", "ticket": "T-1", "actor": "mensch", "target": "", "text": "angelegt", "reason": ""},
		{"at": 20, "kind": "comment", "ticket": "T-1", "actor": "zap", "target": "", "text": "kommentiert", "reason": ""},
	}
	lines := strings.Builder{}
	for _, row := range events {
		data, err := json.Marshal(row)
		if err != nil {
			c.T.Fatalf("Ereignis: %v", err)
		}
		lines.Write(data)
		lines.WriteString("\n")
	}
	c.WriteFile(filepath.Join(c.Home, "events.jsonl"), lines.String())
	attachment := filepath.Join(c.Home, "attachments", "T-1", "bild.png")
	if err := os.MkdirAll(filepath.Dir(attachment), 0o777); err != nil {
		c.T.Fatalf("Anhang-Ordner: %v", err)
	}
	if err := os.WriteFile(attachment, []byte("\x89PNG\r\n\x1a\nlegacy"), 0o666); err != nil {
		c.T.Fatalf("Anhang: %v", err)
	}
}

func sqliteWriteJSON(c *acc.Case, path string, value any) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		c.T.Fatalf("JSON %s: %v", path, err)
	}
	c.WriteFile(path, string(data))
}

func sqliteReadModel(c *acc.Case, key string) map[string]any {
	db, err := store.OpenHome(c.Home)
	if err != nil {
		c.T.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	var raw string
	if err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", key).Scan(&raw); err != nil {
		c.T.Fatalf("Lesemodell %s: %v", key, err)
	}
	return acc.DecodeAny(c, strings.TrimSpace(raw)).(map[string]any)
}

func sqliteIndexEntry(c *acc.Case, tid string) map[string]any {
	for _, row := range acc.Objs(c.Index(), "tickets") {
		if acc.Str(row, "id") == tid {
			return row
		}
	}
	c.T.Fatalf("Ticket %s fehlt im Index", tid)
	return nil
}

func sqliteMetaAt(t *testing.T, home, key string) (string, bool, error) {
	t.Helper()
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("Ablage %s: %v", home, err)
	}
	defer db.Close()
	return db.MetaValue(key)
}

func TestSqlite_wal_und_tabellen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("X")
	c.Equal("T-1", tid)
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	var journal string
	if err := db.SQL.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	c.Equal("wal", journal)
	tables := map[string]bool{}
	rows, err := db.SQL.Query("SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		t.Fatalf("Tabellen: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("Tabelle: %v", err)
		}
		tables[name] = true
	}
	rows.Close()
	for _, name := range []string{
		"tickets", "comments", "sessions", "events", "counter", "attachments",
		"read_models", "autopilot_log", "config", "prompts", "templates",
	} {
		c.True(tables[name], "Tabelle %s fehlt", name)
	}
	var tickets, counter int
	if err := db.SQL.QueryRow("SELECT COUNT(*) FROM tickets").Scan(&tickets); err != nil {
		t.Fatalf("tickets zählen: %v", err)
	}
	if err := db.SQL.QueryRow("SELECT value FROM counter WHERE id=1").Scan(&counter); err != nil {
		t.Fatalf("counter: %v", err)
	}
	c.Equal(1, tickets)
	c.Equal(2, counter)
}

func TestSqlite_migration_vollstaendig_und_wiederholbar(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	sqliteLegacyFixture(c)
	report := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("migrated", acc.Str(report, "status"))
	for _, key := range []string{"tickets", "comments", "sessions", "events", "attachments", "counter"} {
		c.Equal(acc.Get(report, "old", key), acc.Get(report, "new", key))
	}
	c.Equal(2, acc.Int(report, "old", "tickets"))
	c.Equal(2, acc.Int(report, "old", "comments"))
	c.Equal(1, acc.Int(report, "old", "sessions"))
	c.Equal(1, acc.Int(report, "old", "attachments"))
	c.Equal(2, acc.Int(report, "old", "events"))
	c.Equal(3, acc.Int(report, "old", "counter"))

	legacy := sqliteNewestLegacyFiles(c)
	for _, path := range []string{
		filepath.Join(legacy, "tickets", "T-1.json"),
		filepath.Join(legacy, "counter"),
		filepath.Join(legacy, "events.jsonl"),
		filepath.Join(legacy, "attachments", "T-1", "bild.png"),
	} {
		c.True(acc.Exists(path), "%s fehlt", path)
	}
	c.False(acc.Exists(filepath.Join(c.Home, "index.json")), "index.json blieb liegen")
	c.False(acc.Exists(filepath.Join(c.Home, "tickets", "T-1.json")), "Ticketdatei blieb liegen")

	indexModel := sqliteReadModel(c, "index")
	ids := []string{}
	for _, row := range acc.Objs(indexModel, "tickets") {
		ids = append(ids, acc.Str(row, "id"))
	}
	c.Equal([]string{"T-1", "T-2"}, ids)
	ticketModel := sqliteReadModel(c, "ticket:T-1")
	c.Equal("Altes Ticket", acc.Str(ticketModel, "title"))
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	models, err := db.AttachmentModels("T-1")
	if err != nil {
		t.Fatalf("Anhangmodelle: %v", err)
	}
	c.Equal(1, len(models))
	c.Equal("bild.png", models[0].Name)
	c.Equal(c.Attachment("T-1", "1-bild.png"), models[0].Path)
	var data []byte
	if err := db.SQL.QueryRow("SELECT data FROM attachments WHERE ticket=?", "T-1").Scan(&data); err != nil {
		t.Fatalf("Anhangdaten: %v", err)
	}
	c.Equal([]byte("\x89PNG\r\n\x1a\nlegacy"), data)
	db.Close()
	c.True(acc.Exists(c.Attachment("T-1", "1-bild.png")), "Cache-Datei fehlt")

	shown := acc.DecodeAny(c, c.OK("show", "T-1", "--json").Stdout).(map[string]any)
	texts := []string{}
	for _, comment := range acc.Objs(shown, "comments") {
		texts = append(texts, acc.Str(comment, "text"))
	}
	c.Equal([]string{"erster", "zweiter"}, texts)
	c.Equal([]string{"ada"}, acc.Strs(acc.Objs(shown, "comments")[0], "mentions"))
	c.Equal(1, len(acc.Objs(shown, "sessions")))
	c.Equal("heddle-zap-t-1", acc.Str(acc.Objs(shown, "sessions")[0], "name"))
	c.Equal(true, acc.Bool(shown, "eigenes_feld", "bleibt"))

	entries := sqliteLegacyEntries(c)
	second := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("already", acc.Str(second, "status"))
	for _, key := range []string{"tickets", "comments", "sessions", "events", "attachments", "counter"} {
		c.Equal(acc.Get(report, "new", key), acc.Get(second, "new", key))
	}
	c.Equal(2, acc.Int(second, "new", "events"))
	c.Equal(entries, sqliteLegacyEntries(c))
}

func TestSqlite_automatischer_erstlauf(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	sqliteLegacyFixture(c)
	result := c.OK("list")
	c.Contains(result.Stdout, "T-1")
	c.True(acc.Exists(filepath.Join(c.Home, "heddle.db")), "heddle.db fehlt")
	c.Equal(1, len(sqliteLegacyEntries(c)))
	c.Equal([]string{"attachments", "counter", "events.jsonl", "tickets"}, sqliteLegacyFilesEntries(c))
	for _, name := range []string{"counter", "events.jsonl", "tickets"} {
		c.False(acc.Exists(filepath.Join(c.Home, name)), "%s blieb liegen", name)
	}
}

func TestSqlite_migration_fehler_bleibt_auf_altdateien(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	sqliteDropDB(c)
	valid := map[string]any{"id": "T-1", "title": "Gut", "status": "todo", "comments": []any{}}
	sqliteWriteJSON(c, filepath.Join(c.Home, "tickets", "T-1.json"), valid)
	c.WriteFile(filepath.Join(c.Home, "tickets", "T-2.json"), "{kaputt")
	c.WriteFile(filepath.Join(c.Home, "counter"), "3\n")

	result := c.Fail("list")
	c.Contains(result.Stderr, "heddle-Datenbank")
	c.False(acc.Exists(filepath.Join(c.Home, "heddle.db")), "heddle.db entstand trotz Fehler")
	c.Equal(0, len(sqliteLegacyEntries(c)))
	c.True(acc.Exists(filepath.Join(c.Home, "tickets", "T-1.json")), "T-1 fehlt")
	c.True(acc.Exists(filepath.Join(c.Home, "tickets", "T-2.json")), "T-2 fehlt")

	fixed := map[string]any{"id": "T-2", "title": "Repariert", "status": "todo", "comments": []any{}}
	sqliteWriteJSON(c, filepath.Join(c.Home, "tickets", "T-2.json"), fixed)
	report := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("migrated", acc.Str(report, "status"))
	c.Equal(2, acc.Int(report, "new", "tickets"))
	c.True(acc.Exists(filepath.Join(c.Home, "heddle.db")), "heddle.db fehlt")
	c.Equal(1, len(sqliteLegacyEntries(c)))
	shown := acc.DecodeAny(c, c.OK("show", "T-2", "--json").Stdout).(map[string]any)
	c.Equal("Repariert", acc.Str(shown, "title"))
}

func TestSqlite_zwei_schreiber_verlieren_keine_aenderung(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Nebenläufig")
	procs := []*acc.Proc{
		c.Start("comment", tid, "--from", "zap", "--no-wake", "erster Schreiber"),
		c.Start("comment", tid, "--from", "ada", "--no-wake", "zweiter Schreiber"),
	}
	for _, proc := range procs {
		result := proc.Wait(t)
		c.Equal(0, result.Code)
	}
	ticket := c.Ticket(tid)
	texts := []string{}
	for _, comment := range acc.Objs(ticket, "comments") {
		texts = append(texts, acc.Str(comment, "text"))
	}
	c.True(contains(texts, "erster Schreiber"), "erster Schreiber fehlt: %v", texts)
	c.True(contains(texts, "zweiter Schreiber"), "zweiter Schreiber fehlt: %v", texts)
	c.Equal(3, len(texts))
	c.OK("index")
	c.Equal(3, acc.Int(sqliteIndexEntry(c, tid), "comment_count"))
}

func sqliteBackupNames(c *acc.Case) []string {
	out := []string{}
	for _, path := range store.BackupFiles(c.Home) {
		out = append(out, filepath.Base(path))
	}
	return out
}

func sqliteToday() string {
	return time.UnixMilli(acc.Now()).Format("2006-01-02")
}

func TestSqlite_backup_rotation_und_taeglich(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Sicherung")
	payload := acc.DecodeAny(c, c.OK("backup", "--json").Stdout).(map[string]any)
	c.Equal(1, acc.Int(payload, "retained"))
	c.True(strings.HasSuffix(acc.Str(payload, "path"), ".db"), "Pfad: %s", acc.Str(payload, "path"))
	c.Equal(1, len(sqliteBackupNames(c)))

	for range 16 {
		c.OK("backup")
	}
	c.Equal(14, len(sqliteBackupNames(c)))

	// Tagesmarke zurücksetzen; Prune auf 3 Dateien nachstellen.
	c.SetMeta("last_backup_day", "2000-01-01")
	c.Equal(14, len(store.BackupFiles(c.Home)))
	names := sqliteBackupNames(c)
	for _, name := range names[:len(names)-3] {
		if err := os.Remove(filepath.Join(c.Home, "backups", name)); err != nil {
			t.Fatalf("lösche %s: %v", name, err)
		}
	}
	before := sqliteBackupNames(c)
	c.Equal(3, len(before))

	c.OK("comment", tid, "--from", "zap", "--no-wake", "weiter")
	after := sqliteBackupNames(c)
	c.Equal(sqliteToday(), c.Meta("last_backup_day"))
	c.True(len(after) > len(before), "keine Tages-Sicherung: %v", after)
	c.True(len(after) <= 14, "zu viele Sicherungen: %v", after)
	c.True(len(before) < len(after), "Menge wuchs nicht")

	// Eingefrorene Uhr: viele Sicherungen im selben Stempel, Prune behält
	// die neuesten (numerische Reihenfolge, nicht lexikalisch).
	for _, name := range sqliteBackupNames(c) {
		_ = os.Remove(filepath.Join(c.Home, "backups", name))
	}
	const frozen = "1700000000000"
	for range 12 {
		c.OKEnv(map[string]string{"HEDDLE_NOW": frozen}, "backup")
	}
	stamp := time.UnixMilli(1700000000000).Format("20060102-150405") + "-" + fmt.Sprintf("%06d", (1700000000000%1000)*1000)
	expected := []string{"fabric-" + stamp + ".db"}
	for suffix := 2; suffix <= 12; suffix++ {
		expected = append(expected, fmt.Sprintf("fabric-%s-%d.db", stamp, suffix))
	}
	ordered := sqliteBackupNames(c)
	c.Equal(12, len(ordered))
	c.Equal(expected, ordered)
	for _, name := range ordered[:len(ordered)-5] {
		_ = os.Remove(filepath.Join(c.Home, "backups", name))
	}
	remaining := sqliteBackupNames(c)
	c.Equal(expected[len(expected)-5:], remaining)
}

func TestSqlite_sicherung_integritaet_und_zaehlergleich(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Sicherungsinhalt")
	for index := range 3 {
		c.OK("comment", tid, "--from", "zap", "--no-wake", "notiz "+itoa(index))
	}
	payload := acc.DecodeAny(c, c.OK("backup", "--json").Stdout).(map[string]any)

	snapshot := func(path string) (string, map[string]int) {
		conn := sqliteOpen(t, path)
		defer conn.Close()
		var integrity string
		if err := conn.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil {
			t.Fatalf("integrity_check: %v", err)
		}
		counts := map[string]int{}
		for _, name := range []string{"tickets", "comments", "sessions", "events"} {
			var value int
			if err := conn.QueryRow("SELECT COUNT(*) FROM " + name).Scan(&value); err != nil {
				t.Fatalf("%s zählen: %v", name, err)
			}
			counts[name] = value
		}
		return integrity, counts
	}
	integrity, counts := snapshot(acc.Str(payload, "path"))
	c.Equal("ok", integrity)
	sourceIntegrity, sourceCounts := snapshot(filepath.Join(c.Home, "heddle.db"))
	c.Equal(integrity, sourceIntegrity)
	c.Equal(counts, sourceCounts)
}

func TestSqlite_kommentar_rohdaten_und_nummern(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Rohdaten")
	c.PatchTicket(tid, map[string]any{"comments": []any{
		map[string]any{"n": int64(1), "at": 100, "author": "zap", "text": "eins",
			"mentions": []any{}, "edited_at": 150},
		map[string]any{"n": int64(3), "at": 300, "author": "ada", "text": "drei",
			"mentions": []any{"zap"}, "extra": map[string]any{"felder": []any{int64(1), int64(2)}}},
	}})
	loaded := c.Ticket(tid)
	comments := acc.Objs(loaded, "comments")
	numbers := []int{acc.Int(comments[0], "n"), acc.Int(comments[1], "n")}
	c.Equal([]int{1, 3}, numbers)
	c.Equal(150, acc.Int(comments[0], "edited_at"))
	felder := acc.List(comments[1], "extra", "felder")
	c.Equal([]int{1, 2}, []int{acc.Int(felder[0]), acc.Int(felder[1])})
	c.Equal([]string{"zap"}, acc.Strs(comments[1], "mentions"))

	c.OK("comment", tid, "--from", "zap", "--no-wake", "vier")
	numbered := acc.Objs(c.Ticket(tid), "comments")
	numbers = nil
	for _, comment := range numbered {
		numbers = append(numbers, acc.Int(comment, "n"))
	}
	c.Equal([]int{1, 3, 4}, numbers)
}

func TestSqlite_altdatenbank_bekommt_kommentar_rohdaten(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Alt")
	c.PatchTicket(tid, map[string]any{"comments": []any{}})
	path := filepath.Join(c.Home, "heddle.db")
	conn := sqliteOpen(t, path)
	if _, err := conn.Exec("PRAGMA user_version=4"); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	if _, err := conn.Exec("ALTER TABLE comments DROP COLUMN data"); err != nil {
		t.Fatalf("drop data: %v", err)
	}
	for _, row := range []struct {
		n      int
		at     int
		author string
		text   string
		ment   string
	}{
		{1, 100, "zap", "alt eins", `["ada"]`},
		{3, 300, "ada", "alt drei", "[]"},
	} {
		if _, err := conn.Exec(
			"INSERT INTO comments(ticket,n,at,author,text,mentions) VALUES (?,?,?,?,?,?)",
			tid, row.n, row.at, row.author, row.text, row.ment); err != nil {
			t.Fatalf("Kommentar einfügen: %v", err)
		}
	}
	columns := sqliteColumns(t, conn, "comments")
	conn.Close()
	c.False(contains(columns, "data"), "data-Spalte existiert noch")

	shown := acc.DecodeAny(c, c.OK("show", tid, "--json").Stdout).(map[string]any)
	comments := acc.Objs(shown, "comments")
	c.Equal(2, len(comments))
	c.Equal([]string{"alt eins", "alt drei"},
		[]string{acc.Str(comments[0], "text"), acc.Str(comments[1], "text")})

	// Die Alt-DB hat kein Roster; ohne Repo-Dateien kommt es nur aus der DB.
	c.WriteRoster(nil)
	c.OK("comment", tid, "--from", "zap", "--no-wake", "neu")
	numbered := acc.Objs(c.Ticket(tid), "comments")
	numbers := []int{}
	for _, comment := range numbered {
		numbers = append(numbers, acc.Int(comment, "n"))
	}
	c.Equal([]int{1, 3, 4}, numbers)

	conn = sqliteOpen(t, path)
	defer conn.Close()
	columns = sqliteColumns(t, conn, "comments")
	c.True(contains(columns, "data"), "data-Spalte fehlt")
	rows, err := conn.Query("SELECT data FROM comments ORDER BY n")
	if err != nil {
		t.Fatalf("data lesen: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var value sql.NullString
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("data: %v", err)
		}
		c.True(value.Valid && value.String != "", "leere Rohdaten")
	}
}

func sqliteColumns(t *testing.T, conn *sql.DB, table string) []string {
	t.Helper()
	rows, err := conn.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, pk int
		var fallback any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &fallback, &pk); err != nil {
			t.Fatalf("table_info lesen: %v", err)
		}
		out = append(out, name)
	}
	return out
}

func TestSqlite_lesemodelle_aus_der_db(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Lesemodell")
	c.OK("comment", tid, "--from", "zap", "--no-wake", "aus der DB")
	c.OK("index")

	entry := sqliteIndexEntry(c, tid)
	c.Equal(2, acc.Int(entry, "comment_count"))
	c.Equal("aus der DB", acc.Str(entry, "last_comment", "text"))
	ticket := c.Ticket(tid)
	comments := acc.Objs(ticket, "comments")
	c.Equal("aus der DB", acc.Str(comments[len(comments)-1], "text"))

	c.PatchTicket(tid, map[string]any{"title": "Neuer Titel"})
	c.OK("index")
	c.Equal("Neuer Titel", acc.Str(sqliteIndexEntry(c, tid), "title"))
	c.Equal("Neuer Titel", acc.Str(c.Ticket(tid), "title"))
}

func TestSqlite_migrate_meldet_adoption_und_schema(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.New("Bestand")
	src := filepath.Join(c.Home, "heddle.db")
	dst := filepath.Join(c.Home, "fabric.db")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("DB lesen: %v", err)
	}
	if err := os.WriteFile(dst, data, 0o666); err != nil {
		t.Fatalf("DB kopieren: %v", err)
	}
	sqliteDropDB(c)
	conn := sqliteOpen(t, dst)
	if _, err := conn.Exec("PRAGMA user_version=4"); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	conn.Close()
	result := c.OK("migrate")
	expected := fmt.Sprintf("Datenbank aktualisiert: %s\n  Datenbankdatei übernommen: fabric.db → heddle.db\n  Schema 4 → 5\n",
		filepath.Join(c.Home, "heddle.db"))
	c.Equal(expected, result.Stdout)
	c.True(strings.HasSuffix(result.Stdout, "\n"), "kein Zeilenumbruch am Ende")
}

func TestSqlite_migration_vier_auf_fuenf(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Alt")
	c.OK("index")
	path := filepath.Join(c.Home, "heddle.db")
	conn := sqliteOpen(t, path)
	statements := []string{
		"PRAGMA user_version=4",
		`UPDATE tickets SET data=replace(data, '"created_by": "mensch"', '"created_by": "fab"')`,
		"UPDATE comments SET author='fab' WHERE author='mensch'",
		fmt.Sprintf("INSERT INTO events(at,kind,ticket,actor,text) VALUES (1,'created','%s','fab','alt')", tid),
		`INSERT INTO workflows(name,data) VALUES ('alt','{"name":"alt","nodes":[{"id":"a","type":"action","action":"fab","command":"list"}],"edges":[]}')`,
		fmt.Sprintf("INSERT INTO attachments(ticket,position,name,path) VALUES ('%s',1,'bild.png','data/fabric/cache/attachments/%s/1-bild.png')", tid, tid),
	}
	for _, statement := range statements {
		if _, err := conn.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	conn.Close()

	c.OK("list")

	conn = sqliteOpen(t, path)
	defer conn.Close()
	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	c.Equal(5, version)
	var actor string
	if err := conn.QueryRow("SELECT actor FROM events WHERE text='alt'").Scan(&actor); err != nil {
		t.Fatalf("actor: %v", err)
	}
	c.Equal("heddle", actor)
	var author string
	if err := conn.QueryRow("SELECT author FROM comments").Scan(&author); err != nil {
		t.Fatalf("author: %v", err)
	}
	c.Equal("heddle", author)
	var workflow string
	if err := conn.QueryRow("SELECT data FROM workflows").Scan(&workflow); err != nil {
		t.Fatalf("workflow: %v", err)
	}
	c.Contains(workflow, `"action": "heddle"`)
	var attachment string
	if err := conn.QueryRow("SELECT path FROM attachments").Scan(&attachment); err != nil {
		t.Fatalf("attachment: %v", err)
	}
	c.Equal(c.Attachment(tid, "1-bild.png"), attachment)
}

func TestSqlite_tick_off_ist_eine_db_marke(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	home := c.StandardHome()
	guard := map[string]string{
		"HEDDLE_TICK_NO_LAUNCHCTL": "1",
		"HEDDLE_TICK_NO_SYSTEMCTL": "1",
		"HEDDLE_TICK_NO_SCHTASKS":  "1",
		"HEDDLE_HOME":              home,
	}
	c.OKEnv(guard, "tick", "--uninstall")
	c.False(acc.Exists(filepath.Join(home, "tick-off")), "tick-off Datei entstand")
	c.True(c.TickDisabledAt(home), "tick_off fehlt")
	if _, ok, err := sqliteMetaAt(t, home, "tick_off"); err != nil || !ok {
		t.Fatalf("meta.tick_off fehlt: %v", err)
	}

	c.OKEnv(guard, "tick", "--install")
	c.False(c.TickDisabledAt(home), "tick_off blieb stehen")
}

func TestSqlite_migration_importiert_autopilot_und_marken(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	sqliteDropDB(c)
	c.WriteFile(filepath.Join(c.Home, "autopilot.json"),
		`{"state": "paused", "reason": "grund", "end": ""}`)
	c.WriteFile(filepath.Join(c.Home, "autopilot.log"), "alt eins\nalt zwei\n")
	c.WriteFile(filepath.Join(c.Home, "autopilot-pause"), "pausiert")
	c.WriteFile(filepath.Join(c.Home, "tick-off"), "")

	report := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("migrated", acc.Str(report, "status"))
	moved := acc.Strs(report, "moved")
	for _, name := range []string{"autopilot.json", "autopilot.log", "autopilot-pause", "tick-off"} {
		c.True(contains(moved, name), "%s fehlt in moved: %v", name, moved)
		c.False(acc.Exists(filepath.Join(c.Home, name)), "%s blieb liegen", name)
	}

	state := acc.DecodeAny(c, c.Meta("autopilot")).(map[string]any)
	c.Equal("paused", acc.Str(state, "state"))
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	rows, err := db.AutopilotLogRows(nil)
	if err != nil {
		t.Fatalf("Autopilotlog: %v", err)
	}
	lines := []string{}
	for _, row := range rows {
		lines = append(lines, row.Line)
	}
	db.Close()
	c.Equal([]string{"alt eins", "alt zwei"}, lines)
	c.True(c.TickDisabledAt(c.Home), "tick_off fehlt")
	c.Equal("pausiert", c.Meta("autopilot_pause"))

	c.Contains(c.OK("tick").Stdout, "Wächter aus")

	second := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("already", acc.Str(second, "status"))
	db, err = store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	rows, err = db.AutopilotLogRows(nil)
	if err != nil {
		t.Fatalf("Autopilotlog: %v", err)
	}
	lines = nil
	for _, row := range rows {
		lines = append(lines, row.Line)
	}
	db.Close()
	c.Equal([]string{"alt eins", "alt zwei"}, lines)
}

func TestSqlite_anhang_als_blob_mit_cache_pfad(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Anhang")
	payload := []byte("\x89PNG\r\n\x1a\nanhang")
	source := filepath.Join(c.Tmp, "bild.png")
	if err := os.WriteFile(source, payload, 0o666); err != nil {
		t.Fatalf("Bild: %v", err)
	}

	c.OK("attach", tid, source)
	rel := c.Attachment("T-1", "1-bild.png")
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	var data []byte
	var mime string
	if err := db.SQL.QueryRow("SELECT data,mime FROM attachments WHERE ticket=?", tid).Scan(&data, &mime); err != nil {
		t.Fatalf("Anhang: %v", err)
	}
	c.Equal(payload, data)
	c.Equal("image/png", mime)
	models, err := db.AttachmentModels(tid)
	if err != nil {
		t.Fatalf("Modelle: %v", err)
	}
	db.Close()
	c.Equal(rel, models[0].Path)
	c.True(acc.Exists(rel), "Cache-Datei fehlt")
	c.False(acc.Exists(filepath.Join(c.Home, "attachments")), "alter attachments-Ordner entstand")
	entry := acc.Objs(c.TicketModel(tid), "attachments")[0]
	c.Equal(rel, acc.Str(entry, "path"))
	c.Equal(rel, acc.Str(entry, "cache_path"))
}
