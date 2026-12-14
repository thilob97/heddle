package acceptance_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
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

func TestSqlite_migrate_legt_an_und_meldet_stand(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(filepath.Join(c.Home, "heddle.db"+suffix)); err != nil && !os.IsNotExist(err) {
			t.Fatalf("DB entfernen: %v", err)
		}
	}
	path := filepath.Join(c.Home, "heddle.db")
	created := c.OK("migrate")
	c.Equal("Datenbank angelegt: "+path+"\n", created.Stdout)
	c.True(acc.Exists(path), "heddle.db fehlt")

	current := c.OK("migrate")
	c.Equal("Datenbank ist aktuell: "+path+"\n", current.Stdout)
	payload := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("current", acc.Str(payload, "status"))
	c.Equal(path, acc.Str(payload, "db"))
}

func TestSqlite_alte_datenbank_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	path := filepath.Join(c.Home, "heddle.db")
	conn := sqliteOpen(t, path)
	if _, err := conn.Exec("PRAGMA user_version=4"); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	conn.Close()

	result := c.Fail("list")
	c.Contains(result.Stderr, fmt.Sprintf("%s: Schema 4 wird nicht unterstützt (erwartet 6)", path))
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

func TestSqlite_alte_ablage_wird_beim_naechsten_befehl_migriert(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	path := filepath.Join(c.Home, "heddle.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(path + suffix)
	}
	conn := sqliteOpen(t, path)
	schema, err := os.ReadFile("../../internal/store/testdata/schema-v5.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	for _, statement := range []string{text, "PRAGMA user_version=5",
		"INSERT INTO prompts(path,text,updated_at) VALUES ('prompts/orchestrator.md','# Eigener Orchestrator\n',1)"} {
		if _, err := conn.Exec(statement); err != nil {
			t.Fatalf("Schema 5: %v", err)
		}
	}
	conn.Close()

	migrated := c.OK("migrate").Stdout
	c.Contains(migrated, "Datenbank migriert: "+path+" (Schema 5 → 6)")
	c.Contains(migrated, "6 orchestrator-prompt-abnahmekriterien: prompts/orchestrator.md um den Abschnitt ergänzt")
	c.Contains(migrated, "Sicherung: ")
	check := sqliteOpen(t, path)
	var prompt string
	if err := check.QueryRow("SELECT text FROM prompts WHERE path='prompts/orchestrator.md'").Scan(&prompt); err != nil {
		t.Fatal(err)
	}
	check.Close()
	c.Contains(prompt, "# Eigener Orchestrator")
	c.Contains(prompt, "--from orchestrator")
	payload := acc.DecodeAny(c, c.OK("migrate", "--json").Stdout).(map[string]any)
	c.Equal("current", acc.Str(payload, "status"))
	c.Equal(6, acc.Int(payload, "schema"))
	history := acc.Objs(payload, "history")
	c.Equal(1, len(history))
	c.Equal("orchestrator-prompt-abnahmekriterien", acc.Str(history[0], "name"))
	c.Contains(acc.Str(history[0], "note"), "um den Abschnitt ergänzt")
	backups, _ := filepath.Glob(filepath.Join(c.Home, "backups", "fabric-*.db"))
	c.True(len(backups) >= 1, "Sicherung vor der Migration fehlt")
}
