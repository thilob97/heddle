// Package store öffnet die gemeinsame SQLite-Datenbank. Schema und Migration
// gehören (noch) der Python-CLI: Findet heddle eine fehlende, alte oder
// nicht migrierte Ablage vor, meldet es ErrDelegate und der Befehl läuft
// über die Python-CLI, die dabei migriert.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/delegate"

	_ "modernc.org/sqlite"
)

// SchemaVersion ist die Version (`PRAGMA user_version`), die heddle versteht.
const SchemaVersion = 4

// DefaultHome ist der Datenordner ohne FAB_HOME.
const DefaultHome = "~/.config/herdr-app/data/fabric"

// ErrDelegate: Diese Ablage soll die Python-CLI bedienen.
var ErrDelegate = delegate.Err

// Altdateien, die nur die Python-Migration übernimmt.
var legacyNames = []string{
	"counter", "events.jsonl", "index.json", "herdr.json", "autopilot.json",
	"autopilot.log", "autopilot-pause", "tick-off", "tickets", "attachments",
}

// Home liefert den Datenordner. In Tests (FAB_TEST_GUARD) muss FAB_HOME
// unter einem Temp-Ordner liegen: dort laufen nie die echten Daten.
func Home() (string, error) {
	raw := os.Getenv("FAB_HOME")
	if os.Getenv("FAB_TEST_GUARD") != "" {
		if raw == "" {
			return "", errors.New("Test ohne FAB_HOME: Fabric-Tests brauchen ein temporäres FAB_HOME unter dem Temp-Ordner")
		}
		if !underTemp(raw) {
			return "", fmt.Errorf("Test-FAB_HOME liegt nicht unter einem Temp-Ordner: %s", raw)
		}
	}
	if raw == "" {
		raw = DefaultHome
	}
	return expand(raw), nil
}

func underTemp(raw string) bool {
	path, err := filepath.EvalSymlinks(expand(raw))
	if err != nil {
		path = filepath.Clean(expand(raw))
	}
	roots := []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
	if extra := os.Getenv("FAB_TEST_ROOT"); extra != "" {
		roots = append(roots, extra)
	}
	for _, root := range roots {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			resolved = filepath.Clean(root)
		}
		if path == resolved || strings.HasPrefix(path, resolved+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func expand(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// DB ist eine offene Fabric-Datenbank.
type DB struct {
	SQL  *sql.DB
	Home string
}

// Open öffnet die Datenbank, wenn heddle sie bedienen kann; sonst ErrDelegate.
func Open() (*DB, error) {
	home, err := Home()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "fabric.db")
	if _, err := os.Stat(path); err != nil {
		return nil, ErrDelegate
	}
	for _, name := range legacyNames {
		if _, err := os.Stat(filepath.Join(home, name)); err == nil {
			return nil, ErrDelegate
		}
	}
	conn, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(30000)")
	if err != nil {
		return nil, err
	}
	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		conn.Close()
		return nil, err
	}
	if version != SchemaVersion {
		conn.Close()
		return nil, ErrDelegate
	}
	abs, err := filepath.Abs(home)
	if err == nil {
		home = abs
	}
	return &DB{SQL: conn, Home: home}, nil
}

// OpenHome öffnet die Datenbank eines ausdrücklich genannten Ordners. Der
// Aufrufer hat sie vorher angelegt (bootstrap.EnsureHome); Altdateien und
// Versionsprüfung bleiben hier außen vor.
func OpenHome(home string) (*DB, error) {
	conn, err := openPath(filepath.Join(home, "fabric.db"))
	if err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(home)
	if err == nil {
		home = absolute
	}
	return &DB{SQL: conn, Home: home}, nil
}

// Close schließt die Verbindung.
func (db *DB) Close() error { return db.SQL.Close() }

// Ticket ist die Listenansicht eines Tickets aus den Spalten der Tabelle.
type Ticket struct {
	ID       string
	Number   int
	Title    string
	Status   string
	Assignee string
	Parent   string
}

// Statuses in fester Reihenfolge, wie die Python-CLI sie kennt.
var Statuses = []string{"draft", "todo", "doing", "review", "done", "dropped"}

// Tickets liefert alle Tickets nach Nummer.
func (db *DB) Tickets() ([]Ticket, error) {
	rows, err := db.SQL.Query(`SELECT id, number, COALESCE(title,''), COALESCE(status,''),
		COALESCE(assignee,''), COALESCE(parent,'') FROM tickets ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ticket
	for rows.Next() {
		var t Ticket
		if err := rows.Scan(&t.ID, &t.Number, &t.Title, &t.Status, &t.Assignee, &t.Parent); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
