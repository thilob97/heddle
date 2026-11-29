// Aufbau und Migration der Ablage: eine frische Datenbank anlegen, Altdateien
// einmalig übernehmen und eine bestehende Datenbank auf Schema 5 heben. Die
// Lesemodelle schreibt der Aufrufer über `Rebuilder`; das Paket selbst kennt
// `index` nicht (Importzyklus).
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
)

const (
	migrationMarker = "legacy_migrated"
	configMarker    = "config_imported"
	autopilotLogMax = 2000
)

// Rebuilder schreibt alle Lesemodelle neu und zählt `meta.rev` einmal hoch;
// er läuft in der laufenden Transaktion unter der Sperre.
type Rebuilder func(db *DB, tx *Tx) error

var (
	bootstrapMu       sync.Mutex
	bootstrappedHomes = map[string]bool{}
	failedHomes       = map[string]bool{}
	bootstrapActive   atomic.Bool
)

// BootstrapActive meldet, ob die Migration gerade die Dateisperre hält. In
// diesem Fall schreibt der Roster seine Altform nicht selbst um, sondern
// liefert die umgewandelte Fassung an die laufende Migration.
func BootstrapActive() bool { return bootstrapActive.Load() }

// MigrateCounts sind die Zählungen eines Migrationsberichts.
type MigrateCounts struct {
	Tickets     int
	Comments    int
	Sessions    int
	Events      int
	Attachments int
	Counter     int64
}

// MigrateReport entspricht dem Dict aus store.migrate.
type MigrateReport struct {
	Status        string
	DB            string
	Legacy        string
	Old           MigrateCounts
	New           MigrateCounts
	SkippedEvents int
	Moved         []string
	Error         string
	Adopted       bool
	SchemaFrom    int
	SchemaTo      int
	Upgraded      []string
}

// Object schreibt den Bericht in der Schlüsselreihenfolge von
// cli.cmd_migrate.
func (r MigrateReport) Object() *pyjson.Object {
	counts := func(value MigrateCounts) *pyjson.Object {
		return pyjson.New().
			Set("tickets", value.Tickets).
			Set("comments", value.Comments).
			Set("sessions", value.Sessions).
			Set("events", value.Events).
			Set("attachments", value.Attachments).
			Set("counter", value.Counter)
	}
	moved := pyjson.Array{}
	for _, name := range r.Moved {
		moved = append(moved, name)
	}
	upgraded := pyjson.Array{}
	for _, name := range r.Upgraded {
		upgraded = append(upgraded, name)
	}
	return pyjson.New().
		Set("status", r.Status).
		Set("db", r.DB).
		Set("legacy", r.Legacy).
		Set("old", counts(r.Old)).
		Set("new", counts(r.New)).
		Set("skipped_events", r.SkippedEvents).
		Set("moved", moved).
		Set("error", r.Error).
		Set("adopted", r.Adopted).
		Set("schema_from", r.SchemaFrom).
		Set("schema_to", r.SchemaTo).
		Set("upgraded", upgraded)
}

// Paths einer Ablage.
func ticketsDir(home string) string     { return filepath.Join(home, "tickets") }
func counterPath(home string) string    { return filepath.Join(home, "counter") }
func eventsPath(home string) string     { return filepath.Join(home, "events.jsonl") }
func lockPath(home string) string       { return filepath.Join(home, "lock") }
func dbPath(home string) string         { return filepath.Join(home, "heddle.db") }
func legacyDir(home string) string      { return filepath.Join(home, "legacy") }
func attachmentsDir(home string) string { return filepath.Join(home, "attachments") }

// legacyFileNames entspricht store._LEGACY_FILES: Altdateien, die eine
// Migration oder ein Datei-Upgrade übernimmt.
var legacyFileNames = []string{
	"counter", "events.jsonl", "index.json", "herdr.json", "autopilot.json",
	"autopilot.log", "autopilot-pause", "tick-off",
}

// moveLegacyNames entspricht store._MOVE_LEGACY inklusive Ordnern.
var moveLegacyNames = []string{
	"tickets", "counter", "events.jsonl", "index.json", "herdr.json",
	"autopilot.json", "autopilot.log", "autopilot-pause", "tick-off",
	"attachments",
}

var ticketFilePattern = func(name string) (int64, bool) {
	if len(name) < 7 || name[0] != 'T' || name[1] != '-' || !strings.HasSuffix(name, ".json") {
		return 0, false
	}
	number, err := strconv.ParseInt(name[2:len(name)-5], 10, 64)
	if err != nil {
		return 0, false
	}
	return number, true
}

// adoptLegacyDatabase benennt eine alte `fabric.db` samt WAL-Dateien in
// `heddle.db` um. So findet der Umzug vom alten Datenordner die Datenbank
// ohne Handarbeit; eine bereits vorhandene `heddle.db` bleibt unberührt.
func adoptLegacyDatabase(home string) (bool, error) {
	old := filepath.Join(home, "fabric.db")
	if fileExists(dbPath(home)) || !fileExists(old) {
		return false, nil
	}
	if err := os.Rename(old, dbPath(home)); err != nil {
		return false, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if fileExists(old + suffix) {
			if err := os.Rename(old+suffix, dbPath(home)+suffix); err != nil {
				return true, err
			}
		}
	}
	return true, nil
}

// schemaVersionOf liest `PRAGMA user_version`.
func schemaVersionOf(path string) (int, error) {
	conn, err := openPath(path)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

// Ensure entspricht store.ensure: Ordner anlegen, eine fehlende Datenbank
// aufbauen (aus Altdateien oder leer) und Altdateien einer bestehenden
// Datenbank übernehmen.
func Ensure(home, rosterDir string, rebuild Rebuilder) error {
	if err := os.MkdirAll(home, 0o777); err != nil {
		return err
	}
	if _, err := adoptLegacyDatabase(home); err != nil {
		return err
	}
	if fileExists(dbPath(home)) {
		if _, err := upgradeLegacyFiles(home, rosterDir, rebuild); err != nil {
			return err
		}
		return upgradeSchema(dbPath(home), rebuild)
	}
	bootstrapMu.Lock()
	if failedHomes[home] {
		bootstrapMu.Unlock()
		return errors.New("heddle-Datenbank nicht verfügbar: " + dbPath(home))
	}
	if bootstrappedHomes[home] {
		bootstrapMu.Unlock()
		return nil
	}
	bootstrappedHomes[home] = true
	bootstrapMu.Unlock()

	var failure string
	err := withFileLock(home, func() error {
		if fileExists(dbPath(home)) {
			return nil
		}
		if legacyFilesPresent(home) {
			report, err := migrateLocked(home, rosterDir, rebuild)
			if err != nil {
				failure = err.Error()
				return nil
			}
			if report.Status == "failed" {
				failure = report.Error
			}
			return nil
		}
		return installEmpty(home)
	})
	if err != nil {
		return err
	}
	if failure != "" {
		bootstrapMu.Lock()
		failedHomes[home] = true
		bootstrapMu.Unlock()
		return errors.New("heddle-Datenbank nicht verfügbar: " + dbPath(home))
	}
	return upgradeSchema(dbPath(home), rebuild)
}

// Migrate entspricht store.migrate: Altdateien einmalig in SQLite übernehmen
// und den Bericht liefern.
func Migrate(home, rosterDir string, rebuild Rebuilder, force bool) (MigrateReport, error) {
	if err := os.MkdirAll(home, 0o777); err != nil {
		return MigrateReport{}, err
	}
	adopted, err := adoptLegacyDatabase(home)
	if err != nil {
		return MigrateReport{}, err
	}
	schemaFrom := 0
	if fileExists(dbPath(home)) {
		if schemaFrom, err = schemaVersionOf(dbPath(home)); err != nil {
			return MigrateReport{}, err
		}
	}
	if force {
		bootstrapMu.Lock()
		delete(failedHomes, home)
		delete(bootstrappedHomes, home)
		bootstrapMu.Unlock()
	}
	var upgraded []string
	if fileExists(dbPath(home)) {
		moved, err := upgradeLegacyFiles(home, rosterDir, rebuild)
		if err != nil {
			return MigrateReport{}, err
		}
		upgraded = moved
		if err := upgradeSchema(dbPath(home), rebuild); err != nil {
			return MigrateReport{}, err
		}
	}
	schemaTo := schemaFrom
	if fileExists(dbPath(home)) {
		if schemaTo, err = schemaVersionOf(dbPath(home)); err != nil {
			return MigrateReport{}, err
		}
	}
	var report MigrateReport
	err = withFileLock(home, func() error {
		if fileExists(dbPath(home)) {
			counts, err := countsOf(dbPath(home))
			if err != nil {
				return err
			}
			status := "empty"
			if marker, ok, err := metaOf(dbPath(home), migrationMarker); err == nil && ok && marker == "1" {
				status = "already"
			}
			report = MigrateReport{Status: status, DB: dbPath(home),
				Legacy: legacyDir(home), Old: counts, New: counts,
				Adopted: adopted, SchemaFrom: schemaFrom, SchemaTo: schemaTo,
				Upgraded: upgraded}
			if (adopted || schemaTo > schemaFrom || len(upgraded) > 0) &&
				(status == "already" || status == "empty") {
				report.Status = "upgraded"
			}
			return nil
		}
		if !legacyFilesPresent(home) {
			report = MigrateReport{Status: "empty", DB: dbPath(home),
				Legacy: legacyDir(home), Old: emptyCounts(), New: emptyCounts(),
				Adopted: adopted, SchemaFrom: schemaFrom, SchemaTo: schemaTo,
				Upgraded: upgraded}
			if adopted || schemaTo > schemaFrom || len(upgraded) > 0 {
				report.Status = "upgraded"
			}
			return nil
		}
		next, err := migrateLocked(home, rosterDir, rebuild)
		report = next
		return err
	})
	return report, err
}

// emptyCounts entspricht store._empty_counts.
func emptyCounts() MigrateCounts { return MigrateCounts{} }

// countersOfDB entspricht store._counts_db.
func countersOfDB(tx *Tx) (MigrateCounts, error) {
	var counts MigrateCounts
	targets := []struct {
		name string
		dest *int
	}{
		{"tickets", &counts.Tickets}, {"comments", &counts.Comments},
		{"sessions", &counts.Sessions}, {"events", &counts.Events},
		{"attachments", &counts.Attachments},
	}
	for _, target := range targets {
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM " + target.name).Scan(&count); err != nil {
			return counts, err
		}
		*target.dest = count
	}
	var raw sql.NullInt64
	err := tx.QueryRow("SELECT value FROM counter WHERE id=1").Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		counts.Counter = 1
	case err != nil:
		return counts, err
	default:
		counts.Counter = raw.Int64
	}
	return counts, nil
}

// countsOf öffnet die Datenbank nur zum Zählen.
func countsOf(path string) (MigrateCounts, error) {
	conn, err := openPath(path)
	if err != nil {
		return MigrateCounts{}, err
	}
	defer conn.Close()
	return countersOfDB(&Tx{db: &DB{SQL: conn, Home: filepath.Dir(path)},
		ctx: context.Background()})
}

// metaOf liest eine Marke aus einer Datenbankdatei.
func metaOf(path, key string) (string, bool, error) {
	conn, err := openPath(path)
	if err != nil {
		return "", false, err
	}
	defer conn.Close()
	var value sql.NullString
	err = conn.QueryRow("SELECT value FROM meta WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value.String, true, nil
}

// openPath öffnet eine SQLite-Datei so, wie store._connect es tut.
func openPath(path string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(30000)")
	if err != nil {
		return nil, err
	}
	if err := tuneConnection(conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// tuneConnection setzt die PRAGMAs und legt fehlende Tabellen an – wie
// store._connect bei jeder Verbindung.
func tuneConnection(conn *sql.DB) error {
	for _, pragma := range []string{
		"PRAGMA synchronous=NORMAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA journal_mode=WAL",
	} {
		if _, err := conn.Exec(pragma); err != nil {
			return err
		}
	}
	return nil
}

// upgradeSchema hebt eine bestehende Datenbank unter der Dateisperre auf
// Schema 5: fehlende Tabellen und Spalten ergänzen, Akteure umbenennen,
// Workflow-Aktionen umstellen und die Lesemodelle neu bauen.
func upgradeSchema(path string, rebuild Rebuilder) error {
	conn, err := openPath(path)
	if err != nil {
		return err
	}
	var version int
	err = conn.QueryRow("PRAGMA user_version").Scan(&version)
	conn.Close()
	if err != nil {
		return err
	}
	if version >= SchemaVersion {
		return nil
	}
	return withFileLock(filepath.Dir(path), func() error {
		return upgradeSchemaLocked(path, rebuild)
	})
}

// upgradeSchemaLocked ist upgradeSchema für Aufrufer, die die Sperre halten
// (migrate).
func upgradeSchemaLocked(path string, rebuild Rebuilder) error {
	conn, err := openPath(path)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, statement := range []string{
		"CREATE TABLE IF NOT EXISTS read_models (" +
			"key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS autopilot_log (" +
			"id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, line TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS config (" +
			"key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS prompts (" +
			"path TEXT PRIMARY KEY, text TEXT NOT NULL, updated_at INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS templates (" +
			"name TEXT PRIMARY KEY, text TEXT NOT NULL, updated_at INTEGER NOT NULL)",
	} {
		if _, err := conn.Exec(statement); err != nil {
			return err
		}
	}
	if columns, err := tableColumns(conn, "comments"); err == nil && !columns["data"] {
		_, _ = conn.Exec("ALTER TABLE comments ADD COLUMN data TEXT")
	}
	if columns, err := tableColumns(conn, "attachments"); err == nil {
		for column, kind := range map[string]string{"data": "BLOB", "mime": "TEXT"} {
			if !columns[column] {
				_, _ = conn.Exec(fmt.Sprintf("ALTER TABLE attachments ADD COLUMN %s %s", column, kind))
			}
		}
	}
	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= SchemaVersion {
		return nil
	}
	if version < 4 {
		for _, statement := range append(append([]string{}, flowSchemaStatements...), pipelineSchemaStatements...) {
			if _, err := conn.Exec(statement); err != nil {
				return err
			}
		}
	}
	if columns, err := tableColumns(conn, "pipeline_runs"); err == nil && len(columns) > 0 && !columns["reason"] {
		_, _ = conn.Exec("ALTER TABLE pipeline_runs ADD COLUMN reason TEXT")
	}
	db := &DB{SQL: conn, Home: filepath.Dir(path)}
	if err := rawTx(db, func(tx *Tx) error {
		return migrateActorsAndActions(tx)
	}); err != nil {
		return err
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion)); err != nil {
		return err
	}
	bootstrapActive.Store(true)
	err = regenerate(db, rebuild)
	bootstrapActive.Store(false)
	return err
}

// actorKeys sind die Felder, in denen Tickets und Ereignisse den Handelnden
// tragen. In Schema 4 hieß der Systemakteur `heddle`; ab Schema 5 `heddle`.
var actorKeys = map[string]bool{
	"actor": true, "author": true, "by": true, "created_by": true,
}

// migrateActorsAndActions entspricht dem Datenteil der Migration 4 → 5:
// Akteur `fab` → `heddle`, Workflow-Aktion `fab` → `heddle`, Anhangspfade
// absolut unter dem Datenordner.
func migrateActorsAndActions(tx *Tx) error {
	for _, statement := range []string{
		"UPDATE events SET actor='heddle' WHERE actor='fab'",
		"UPDATE comments SET author='heddle' WHERE author='fab'",
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	if err := migrateAttachmentPaths(tx); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT id, data FROM tickets")
	if err != nil {
		return err
	}
	type row struct {
		id   string
		data string
	}
	var tickets []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.data); err != nil {
			rows.Close()
			return err
		}
		tickets = append(tickets, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range tickets {
		parsed, err := pyjson.Parse([]byte(item.data))
		if err != nil {
			continue
		}
		object, ok := parsed.(*pyjson.Object)
		if !ok {
			continue
		}
		if !renameValues(object, actorKeys, "fab", "heddle") {
			continue
		}
		encoded, err := pyjson.MarshalCompact(object)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE tickets SET data=? WHERE id=?", string(encoded), item.id); err != nil {
			return err
		}
	}
	return migrateWorkflowActions(tx)
}

// migrateAttachmentPaths macht gespeicherte Anhangspfade absolut unter dem
// Datenordner; Schema 4 schrieb sie relativ zu appHome.
func migrateAttachmentPaths(tx *Tx) error {
	rows, err := tx.Query("SELECT ticket, position, name FROM attachments")
	if err != nil {
		return err
	}
	type row struct {
		ticket   string
		position int64
		name     string
	}
	var items []row
	for rows.Next() {
		var item row
		var name sql.NullString
		if err := rows.Scan(&item.ticket, &item.position, &name); err != nil {
			rows.Close()
			return err
		}
		if name.Valid && name.String != "" {
			item.name = name.String
		} else {
			item.name = "anhang"
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range items {
		path := tx.db.AttachmentCachePath(item.ticket, item.position, item.name)
		if _, err := tx.Exec(
			"UPDATE attachments SET path=? WHERE ticket=? AND position=?",
			path, item.ticket, item.position); err != nil {
			return err
		}
	}
	return nil
}

// migrateWorkflowActions stellt gespeicherte Workflow-Definitionen von der
// alten Aktion `fab` auf `heddle` um.
func migrateWorkflowActions(tx *Tx) error {
	rows, err := tx.Query("SELECT name, data FROM workflows")
	if err != nil {
		return err
	}
	type row struct {
		name string
		data string
	}
	var workflows []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.name, &item.data); err != nil {
			rows.Close()
			return err
		}
		workflows = append(workflows, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	keys := map[string]bool{"action": true}
	for _, item := range workflows {
		parsed, err := pyjson.Parse([]byte(item.data))
		if err != nil {
			continue
		}
		object, ok := parsed.(*pyjson.Object)
		if !ok {
			continue
		}
		if !renameValues(object, keys, "fab", "heddle") {
			continue
		}
		encoded, err := pyjson.MarshalCompact(object)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE workflows SET data=? WHERE name=?", string(encoded), item.name); err != nil {
			return err
		}
	}
	return nil
}

// renameValues ersetzt in den genannten Feldern `old` durch `new`; es meldet,
// ob sich etwas geändert hat.
func renameValues(value any, keys map[string]bool, old, replacement string) bool {
	changed := false
	switch typed := value.(type) {
	case *pyjson.Object:
		for _, key := range typed.Keys() {
			item, _ := typed.Get(key)
			if text, ok := item.(string); ok && keys[key] && text == old {
				typed.Set(key, replacement)
				changed = true
				continue
			}
			if renameValues(item, keys, old, replacement) {
				changed = true
			}
		}
	case pyjson.Array:
		for _, item := range typed {
			if renameValues(item, keys, old, replacement) {
				changed = true
			}
		}
	}
	return changed
}

// tableColumns liest die Spaltennamen einer Tabelle.
func tableColumns(conn *sql.DB, table string) (map[string]bool, error) {
	rows, err := conn.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, primary int
		var dflt any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &dflt, &primary); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

// installEmpty entspricht store._install_empty_db.
func installEmpty(home string) error {
	tmp, err := tempDBPath(home)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	conn, err := openPath(tmp)
	if err != nil {
		return err
	}
	for _, statement := range schemaStatements {
		if _, err := conn.Exec(statement); err != nil {
			conn.Close()
			return err
		}
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion)); err != nil {
		conn.Close()
		return err
	}
	at, err := clock.NowMS()
	if err != nil {
		conn.Close()
		return err
	}
	for _, prompt := range freshPrompts {
		if _, err := conn.Exec(
			"INSERT INTO prompts(path,text,updated_at) VALUES (?,?,?)",
			prompt.Path, prompt.Text, at); err != nil {
			conn.Close()
			return err
		}
	}
	for _, template := range freshTemplates {
		if _, err := conn.Exec(
			"INSERT INTO templates(name,text,updated_at) VALUES (?,?,?)",
			template.Name, template.Text, at); err != nil {
			conn.Close()
			return err
		}
	}
	if err := conn.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dbPath(home))
}

// tempDBPath legt eine leere temporäre Datenbankdatei im Datenordner an.
func tempDBPath(home string) (string, error) {
	file, err := os.CreateTemp(home, ".fabric-*.db")
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		return "", err
	}
	return path, nil
}

// legacyFilesPresent entspricht store._legacy_files_present.
func legacyFilesPresent(home string) bool {
	for _, name := range legacyFileNames {
		if fileExists(filepath.Join(home, name)) {
			return true
		}
	}
	entries, err := os.ReadDir(ticketsDir(home))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if _, ok := ticketFilePattern(entry.Name()); ok {
			return true
		}
	}
	return false
}

// withFileLock entspricht store._flock: exklusive Sperre auf `<home>/lock`
// mit Zeitlimit aus HEDDLE_LOCK_TIMEOUT und Halterinformation.
func withFileLock(home string, fn func() error) error {
	if err := os.MkdirAll(home, 0o777); err != nil {
		return err
	}
	handle, err := os.OpenFile(lockPath(home), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o666)
	if err != nil {
		return err
	}
	defer handle.Close()
	if err := acquireLock(handle, home, -1); err != nil {
		return err
	}
	defer clearHolder(home)
	defer func() { _ = syscall.Flock(int(handle.Fd()), syscall.LOCK_UN) }()
	return fn()
}

// rawTx führt eine Transaktion ohne Sperre aus; der Aufrufer hält bereits
// die Dateisperre (Migration, Datei-Upgrade).
func rawTx(db *DB, fn func(*Tx) error) error {
	conn := db.SQL
	previous := conn.Stats().MaxOpenConnections
	conn.SetMaxOpenConns(1)
	defer conn.SetMaxOpenConns(previous)
	if _, err := conn.Exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	tx := &Tx{db: db, ctx: context.Background()}
	if err := fn(tx); err != nil {
		_, _ = conn.Exec("ROLLBACK")
		return err
	}
	if _, err := conn.Exec("COMMIT"); err != nil {
		_, _ = conn.Exec("ROLLBACK")
		return err
	}
	return nil
}

// ensureExistingDB öffnet eine bestehende Datenbank als *DB.
func ensureExistingDB(home string) (*DB, error) {
	conn, err := openPath(dbPath(home))
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(home)
	if err == nil {
		home = abs
	}
	return &DB{SQL: conn, Home: home}, nil
}

// migrateLocked entspricht store._migrate_locked: Altdateien lesen, eine
// temporäre Datenbank füllen, Zählungen vergleichen, ersetzen.
func migrateLocked(home, rosterDir string, rebuild Rebuilder) (MigrateReport, error) {
	report := MigrateReport{DB: dbPath(home), Legacy: legacyDir(home)}
	tickets, counterValue, events, skipped, err := readLegacyTickets(home)
	if err != nil {
		return failedReport(report, err), nil
	}
	report.SkippedEvents = skipped
	old := emptyCounts()
	old.Tickets = len(tickets)
	old.Counter = counterValue
	for _, ticket := range tickets {
		old.Comments += countObjects(fieldOf(ticket.Ticket, "comments"))
		old.Sessions += countObjects(fieldOf(ticket.Ticket, "sessions"))
		old.Attachments += countObjects(fieldOf(ticket.Ticket, "attachments"))
	}
	old.Events = len(events)
	report.Old = old

	space := legacySpace(home)
	tmp, err := tempDBPath(home)
	if err != nil {
		return failedReport(report, err), nil
	}
	defer os.Remove(tmp)
	if err := fillMigratedDB(home, tmp, tickets, counterValue, events); err != nil {
		return failedReport(report, err), nil
	}
	newCounts, err := countsOf(tmp)
	if err != nil {
		return failedReport(report, err), nil
	}
	if newCounts != old {
		return failedReport(report, fmt.Errorf(
			"Migration: Zählungen weichen ab (alt %s, neu %s)",
			countsText(old), countsText(newCounts))), nil
	}
	if err := os.Rename(tmp, dbPath(home)); err != nil {
		return failedReport(report, err), nil
	}

	bootstrapMu.Lock()
	delete(failedHomes, home)
	bootstrapMu.Unlock()

	db, err := ensureExistingDB(home)
	if err != nil {
		return failedReport(report, err), nil
	}
	defer db.Close()
	if space != "" {
		if _, err := db.SQL.Exec(
			"INSERT INTO meta(key,value) VALUES ('herdr_space',?) "+
				"ON CONFLICT(key) DO UPDATE SET value=excluded.value", space); err != nil {
			return failedReport(report, err), nil
		}
	}
	if _, err := db.SQL.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", migrationMarker, "1"); err != nil {
		return failedReport(report, err), nil
	}
	if err := rawTx(db, func(tx *Tx) error {
		return importLegacyConfig(tx, rosterDir)
	}); err != nil {
		return failedReport(report, err), nil
	}
	bootstrapActive.Store(true)
	err = regenerate(db, rebuild)
	bootstrapActive.Store(false)
	if err != nil {
		return failedReport(report, err), nil
	}
	moved, err := moveLegacy(home)
	if err != nil {
		return failedReport(report, err), nil
	}
	report.Status = "migrated"
	report.New = newCounts
	report.Moved = moved
	return report, nil
}

// failedReport füllt den Bericht eines Fehlschlags.
func failedReport(report MigrateReport, err error) MigrateReport {
	report.Status = "failed"
	report.Error = err.Error()
	return report
}

// countsText entspricht dem Python-Dict in der Vergleichsmeldung.
func countsText(counts MigrateCounts) string {
	return fmt.Sprintf(
		"{'tickets': %d, 'comments': %d, 'sessions': %d, 'events': %d, 'attachments': %d, 'counter': %d}",
		counts.Tickets, counts.Comments, counts.Sessions, counts.Events,
		counts.Attachments, counts.Counter)
}

// legacyTicket ist ein Ticket aus den Altdateien mit seiner ID.
type legacyTicket struct {
	ID     string
	Ticket *pyjson.Object
}

// readLegacyTickets entspricht _read_legacy_tickets, _read_legacy_counter und
// _read_legacy_events.
func readLegacyTickets(home string) ([]legacyTicket, int64, []*pyjson.Object, int, error) {
	names, err := legacyTicketFiles(home)
	if err != nil {
		return nil, 0, nil, 0, err
	}
	tickets := make([]legacyTicket, 0, len(names))
	for _, name := range names {
		number, _ := ticketFilePattern(name)
		tid := fmt.Sprintf("T-%d", number)
		data, err := os.ReadFile(filepath.Join(ticketsDir(home), name))
		if err != nil {
			return nil, 0, nil, 0, fmt.Errorf("Ticket %s ist nicht lesbar: %s", tid, osErrorText(err))
		}
		parsed, err := pyjson.Parse(data)
		if err != nil {
			return nil, 0, nil, 0, fmt.Errorf("Ticket %s ist kein gültiges JSON: %s", tid, jsonErrorText(err))
		}
		object, ok := parsed.(*pyjson.Object)
		if !ok {
			return nil, 0, nil, 0, fmt.Errorf("Ticket %s ist kein JSON-Objekt", tid)
		}
		withDefaults(tid, object)
		tickets = append(tickets, legacyTicket{ID: tid, Ticket: object})
	}
	counterValue, err := legacyCounter(home)
	if err != nil {
		return nil, 0, nil, 0, err
	}
	events, skipped, err := legacyEvents(home)
	if err != nil {
		return nil, 0, nil, 0, err
	}
	return tickets, counterValue, events, skipped, nil
}

// legacyTicketFiles entspricht store._legacy_ticket_files: nach Nummer
// sortiert.
func legacyTicketFiles(home string) ([]string, error) {
	entries, err := os.ReadDir(ticketsDir(home))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type found struct {
		number int64
		name   string
	}
	var rows []found
	for _, entry := range entries {
		if number, ok := ticketFilePattern(entry.Name()); ok {
			rows = append(rows, found{number, entry.Name()})
		}
	}
	sort.Slice(rows, func(left, right int) bool { return rows[left].number < rows[right].number })
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.name)
	}
	return names, nil
}

// legacyCounter entspricht store._read_legacy_counter.
func legacyCounter(home string) (int64, error) {
	raw, err := os.ReadFile(counterPath(home))
	if err != nil {
		if os.IsNotExist(err) {
			return 1, nil
		}
		return 0, fmt.Errorf("counter ist nicht lesbar: %s", osErrorText(err))
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		text = "1"
	}
	value, ok := pyIntValue(text)
	if !ok {
		return 0, fmt.Errorf("counter enthält keine Zahl: %s", counterPath(home))
	}
	if value < 1 {
		return 0, fmt.Errorf("counter enthält keine gültige Nummer: %s", counterPath(home))
	}
	return value, nil
}

// legacyEvents entspricht store._read_legacy_events.
func legacyEvents(home string) ([]*pyjson.Object, int, error) {
	data, err := os.ReadFile(eventsPath(home))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	var rows []*pyjson.Object
	skipped := 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parsed, err := pyjson.Parse([]byte(line))
		if err != nil {
			skipped++
			continue
		}
		object, ok := parsed.(*pyjson.Object)
		if !ok || !object.Has("kind") {
			skipped++
			continue
		}
		rows = append(rows, object)
	}
	return rows, skipped, nil
}

// legacyAutopilot entspricht store._read_legacy_autopilot.
func legacyAutopilot(home string) (state *pyjson.Object, lines []string, pause *string, tickOff bool) {
	if data, err := os.ReadFile(filepath.Join(home, "autopilot.json")); err == nil {
		if parsed, err := pyjson.Parse(data); err == nil {
			if object, ok := parsed.(*pyjson.Object); ok {
				state = object
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, "autopilot.log")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			lines = append(lines, line)
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, "autopilot-pause")); err == nil {
		text := string(data)
		pause = &text
	}
	tickOff = fileExists(filepath.Join(home, "tick-off"))
	return state, lines, pause, tickOff
}

// importAutopilot entspricht store._import_autopilot.
func importAutopilot(tx *Tx, home string) error {
	state, lines, pause, tickOff := legacyAutopilot(home)
	if state != nil {
		encoded, err := pyjson.MarshalCompact(state)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO meta(key,value) VALUES ('autopilot',?) "+
				"ON CONFLICT(key) DO NOTHING", string(encoded)); err != nil {
			return err
		}
	}
	var rows int
	if err := tx.QueryRow("SELECT COUNT(*) FROM autopilot_log").Scan(&rows); err != nil {
		return err
	}
	if len(lines) > 0 && rows == 0 {
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		start := 0
		if len(lines) > autopilotLogMax {
			start = len(lines) - autopilotLogMax
		}
		for _, line := range lines[start:] {
			if _, err := tx.Exec(
				"INSERT INTO autopilot_log(at,line) VALUES (?,?)", at, line); err != nil {
				return err
			}
		}
	}
	if tickOff {
		if _, err := tx.Exec(
			"INSERT INTO meta(key,value) VALUES ('tick_off','1') " +
				"ON CONFLICT(key) DO NOTHING"); err != nil {
			return err
		}
	}
	if pause != nil {
		if _, err := tx.Exec(
			"INSERT INTO meta(key,value) VALUES ('autopilot_pause',?) "+
				"ON CONFLICT(key) DO NOTHING", *pause); err != nil {
			return err
		}
	}
	return nil
}

// importLegacyAttachments entspricht store._import_legacy_attachments.
func importLegacyAttachments(tx *Tx, home string) error {
	rows, err := tx.db.SQL.Query(
		"SELECT ticket,position,name,data FROM attachments ORDER BY ticket,position")
	if err != nil {
		return err
	}
	type attachment struct {
		ticket   string
		position int64
		name     string
	}
	var pending []attachment
	for rows.Next() {
		var item attachment
		var name sql.NullString
		var data []byte
		if err := rows.Scan(&item.ticket, &item.position, &name, &data); err != nil {
			rows.Close()
			return err
		}
		if data != nil {
			continue
		}
		item.name = name.String
		pending = append(pending, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range pending {
		source := filepath.Join(attachmentsDir(home), item.ticket, item.name)
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(source)
		if err != nil {
			continue
		}
		rel := tx.db.AttachmentCachePath(item.ticket, item.position, item.name)
		if _, err := tx.Exec(
			"UPDATE attachments SET data=?, mime=?, path=? "+
				"WHERE ticket=? AND position=?",
			data, mimeFor(item.name), rel, item.ticket, item.position); err != nil {
			return err
		}
	}
	return nil
}

// mimeFor entspricht store._mime: bekannter Typ, sonst die Vorgabe.
func mimeFor(name string) string {
	suffix := strings.ToLower(filepath.Ext(name))
	if value, ok := mimeTypes[suffix]; ok {
		return value
	}
	return "application/octet-stream"
}

var mimeTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".pdf": "application/pdf",
	".txt": "text/plain", ".md": "text/markdown", ".html": "text/html",
	".htm": "text/html", ".css": "text/css", ".csv": "text/csv",
	".json": "application/json", ".svg": "image/svg+xml",
	".log": "text/plain", ".zip": "application/zip",
}

// importLegacyConfig entspricht store._import_legacy_config.
func importLegacyConfig(tx *Tx, folder string) error {
	rosterFile := filepath.Join(folder, "roster.json")
	var rosterExists int
	if err := tx.QueryRow("SELECT 1 FROM config WHERE key='roster'").Scan(&rosterExists); errors.Is(err, sql.ErrNoRows) {
		if data, err := os.ReadFile(rosterFile); err == nil {
			var parsed any
			if err := json.Unmarshal(data, &parsed); err == nil && len(strings.TrimSpace(string(data))) > 0 {
				at, err := clock.NowMS()
				if err != nil {
					return err
				}
				if _, err := tx.Exec(
					"INSERT INTO config(key,value,updated_at) VALUES ('roster',?,?)",
					string(data), at); err != nil {
					return err
				}
			}
		}
	}
	if err := importLegacyDir(tx, filepath.Join(folder, "prompts"), "prompts", true); err != nil {
		return err
	}
	if err := importLegacyDir(tx, filepath.Join(folder, "templates"), "templates", false); err != nil {
		return err
	}
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	for _, prompt := range freshPrompts {
		var found int
		err := tx.QueryRow("SELECT 1 FROM prompts WHERE path=?", prompt.Path).Scan(&found)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO prompts(path,text,updated_at) VALUES (?,?,?)",
			prompt.Path, prompt.Text, at); err != nil {
			return err
		}
	}
	for _, template := range freshTemplates {
		var found int
		err := tx.QueryRow("SELECT 1 FROM templates WHERE name=?", template.Name).Scan(&found)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO templates(name,text,updated_at) VALUES (?,?,?)",
			template.Name, template.Text, at); err != nil {
			return err
		}
	}
	return nil
}

// importLegacyDir übernimmt `*.md` aus prompts/ oder templates/.
func importLegacyDir(tx *Tx, folder, table string, keepSuffix bool) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(folder, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		key := strings.TrimSuffix(name, ".md")
		if keepSuffix {
			key = "prompts/" + name
		}
		column := "name"
		if keepSuffix {
			column = "path"
		}
		var found int
		err = tx.QueryRow(
			"SELECT 1 FROM "+table+" WHERE "+column+"=?", key).Scan(&found)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if _, err := tx.Exec(
			"INSERT INTO "+table+"("+column+",text,updated_at) VALUES (?,?,?)",
			key, string(text), at); err != nil {
			return err
		}
	}
	return nil
}

// fillMigratedDB entspricht dem Aufbau der temporären Datenbank in
// store._migrate_locked.
func fillMigratedDB(home, tmp string, tickets []legacyTicket, counterValue int64, events []*pyjson.Object) error {
	conn, err := openPath(tmp)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, statement := range schemaStatements {
		if _, err := conn.Exec(statement); err != nil {
			return err
		}
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion)); err != nil {
		return err
	}
	db := &DB{SQL: conn, Home: filepath.Dir(tmp)}
	if _, err := conn.Exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	tx := &Tx{db: db, ctx: context.Background()}
	fail := func(err error) error {
		_, _ = conn.Exec("ROLLBACK")
		return err
	}
	for _, ticket := range tickets {
		if err := WriteTicket(tx, ticket.ID, ticket.Ticket); err != nil {
			return fail(err)
		}
	}
	if _, err := tx.Exec(
		"INSERT INTO counter(id,value) VALUES (1,?)", counterValue); err != nil {
		return fail(err)
	}
	for _, row := range events {
		at, _ := row.Get("at")
		kind, _ := row.Get("kind")
		ticket, _ := row.Get("ticket")
		actor, _ := row.Get("actor")
		target, _ := row.Get("target")
		text, _ := row.Get("text")
		reason, _ := row.Get("reason")
		if _, err := tx.Exec(
			"INSERT INTO events(at,kind,ticket,actor,target,text,reason) "+
				"VALUES (?,?,?,?,?,?,?)",
			at, kind, orEmpty(ticket), orEmpty(actor), orEmpty(target),
			orEmpty(text), orEmpty(reason)); err != nil {
			return fail(err)
		}
	}
	if err := importAutopilot(tx, home); err != nil {
		return fail(err)
	}
	if err := importLegacyAttachments(tx, home); err != nil {
		return fail(err)
	}
	if _, err := conn.Exec("COMMIT"); err != nil {
		return fail(err)
	}
	return nil
}

// orEmpty entspricht `row.get(key) or ""`.
func orEmpty(value any) string {
	if !truthyValue(value) {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// truthyValue entspricht Pythons Wahrheitswert für gelesene JSON-Werte.
func truthyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int64:
		return typed != 0
	case int:
		return typed != 0
	case float64:
		return typed != 0
	case pyjson.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *pyjson.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

// regenerate entspricht store._regenerate_all: alle Lesemodelle neu bauen und
// `meta.rev` einmal zählen.
func regenerate(db *DB, rebuild Rebuilder) error {
	if rebuild == nil {
		return nil
	}
	return rawTx(db, func(tx *Tx) error { return rebuild(db, tx) })
}

// upgradeLegacyFiles entspricht store._upgrade_legacy_files.
func upgradeLegacyFiles(home, rosterDir string, rebuild Rebuilder) ([]string, error) {
	if !needsUpgrade(home, rosterDir) {
		return nil, nil
	}
	var moved []string
	err := withFileLock(home, func() error {
		if !needsUpgrade(home, rosterDir) {
			return nil
		}
		db, err := ensureExistingDB(home)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := rawTx(db, func(tx *Tx) error {
			if err := importAutopilot(tx, home); err != nil {
				return err
			}
			if err := importLegacyAttachments(tx, home); err != nil {
				return err
			}
			if err := importLegacyConfig(tx, rosterDir); err != nil {
				return err
			}
			_, err := tx.Exec(
				"INSERT INTO meta(key,value) VALUES (?,?) "+
					"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
				configMarker, "1")
			return err
		}); err != nil {
			return err
		}
		bootstrapActive.Store(true)
		err = regenerate(db, rebuild)
		bootstrapActive.Store(false)
		if err != nil {
			return err
		}
		var moveErr error
		moved, moveErr = moveLegacy(home)
		return moveErr
	})
	return moved, err
}

// needsUpgrade entspricht store._needs_upgrade.
func needsUpgrade(home, rosterDir string) bool {
	if legacyFilesPresent(home) {
		return true
	}
	if !fileExists(dbPath(home)) {
		return false
	}
	conn, err := openPath(dbPath(home))
	if err != nil {
		return false
	}
	defer conn.Close()
	var found int
	err = conn.QueryRow("SELECT 1 FROM meta WHERE key=?", configMarker).Scan(&found)
	if err == nil {
		return false
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false
	}
	err = conn.QueryRow("SELECT 1 FROM config WHERE key='roster'").Scan(&found)
	if err == nil {
		return false
	}
	return fileExists(filepath.Join(rosterDir, "roster.json"))
}

// legacySpace entspricht store._legacy_space.
func legacySpace(home string) string {
	data, err := os.ReadFile(filepath.Join(home, "herdr.json"))
	if err != nil {
		return ""
	}
	parsed, err := pyjson.Parse(data)
	if err != nil {
		return ""
	}
	object, ok := parsed.(*pyjson.Object)
	if !ok {
		return ""
	}
	value, _ := object.Get("space")
	text, _ := value.(string)
	return text
}

// moveLegacy entspricht store._move_legacy.
func moveLegacy(home string) ([]string, error) {
	var names []string
	for _, name := range moveLegacyNames {
		if pathExists(filepath.Join(home, name)) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(legacyDir(home), 0o777); err != nil {
		return nil, err
	}
	now, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	stamp := timeText(now)
	target := filepath.Join(legacyDir(home), "files-"+stamp)
	for suffix := 2; pathExists(target); suffix++ {
		target = filepath.Join(legacyDir(home), "files-"+stamp+"-"+strconv.Itoa(suffix))
	}
	if err := os.MkdirAll(target, 0o777); err != nil {
		return nil, err
	}
	var moved []string
	for _, name := range names {
		if err := os.Rename(filepath.Join(home, name), filepath.Join(target, name)); err != nil {
			return moved, err
		}
		moved = append(moved, name)
	}
	return moved, nil
}

// Helper für Dateien und Werte.

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// fieldOf liefert `ticket.get(key)`.
func fieldOf(object *pyjson.Object, key string) any {
	value, _ := object.Get(key)
	return value
}

// countObjects entspricht sum(1 for item in value if isinstance(item, dict)).
func countObjects(value any) int {
	items, ok := value.(pyjson.Array)
	if !ok {
		return 0
	}
	count := 0
	for _, item := range items {
		if _, ok := item.(*pyjson.Object); ok {
			count++
		}
	}
	return count
}

// withDefaults entspricht store._with_defaults auf einem gelesenen Objekt.
func withDefaults(tid string, ticket *pyjson.Object) {
	at, _ := clock.NowMS()
	defaults := pyjson.New().
		Set("id", tid).
		Set("title", "").
		Set("status", "draft").
		Set("body", "").
		Set("parent", nil).
		Set("repo", nil).
		Set("base", nil).
		Set("branch", nil).
		Set("worktree", nil).
		Set("assignee", nil).
		Set("blocked_by", pyjson.Array{}).
		Set("waiting", pyjson.Array{}).
		Set("created_at", at).
		Set("updated_at", at).
		Set("created_by", "").
		Set("comments", pyjson.Array{}).
		Set("sessions", pyjson.Array{}).
		Set("checks", nil).
		Set("verdict", nil).
		Set("issue", nil).
		Set("max_cost", nil)
	for _, key := range defaults.Keys() {
		value, _ := defaults.Get(key)
		if !ticket.Has(key) {
			ticket.Set(key, value)
		}
	}
	ticket.Set("id", tid)
}

// pyIntValue entspricht Pythons int(text) für einfache Zahlen.
func pyIntValue(text string) (int64, bool) {
	cleaned := strings.TrimSpace(text)
	negative := false
	switch {
	case strings.HasPrefix(cleaned, "+"):
		cleaned = cleaned[1:]
	case strings.HasPrefix(cleaned, "-"):
		negative = true
		cleaned = cleaned[1:]
	}
	cleaned = strings.ReplaceAll(cleaned, "_", "")
	value, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil {
		return 0, false
	}
	if negative {
		value = -value
	}
	return value, true
}

// osErrorText entspricht dem Teil hinter `[Errno …]` in Pythons OSError.
func osErrorText(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// jsonErrorText entspricht der Meldung eines JSONDecodeError.
func jsonErrorText(err error) string {
	return err.Error()
}

// timeText entspricht `datetime.fromtimestamp(ms/1000).strftime("%Y%m%d-%H%M%S")`.
func timeText(milliseconds int64) string {
	return time.UnixMilli(milliseconds).In(time.Local).Format("20060102-150405")
}
