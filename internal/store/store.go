// Package store öffnet die gemeinsame SQLite-Datenbank. Schema und Migration
// gehören heddle selbst; bootstrap legt eine fehlende Ablage an und hebt eine
// bestehende auf die aktuelle Schema-Version.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/thilob97/heddle/internal/envconfig"
)

// SchemaVersion ist die Version (`PRAGMA user_version`), die heddle versteht.
const SchemaVersion = 5

// DefaultHome ist der Datenordner ohne HEDDLE_HOME.
const DefaultHome = "~/.local/share/heddle"

// Home liefert den Datenordner. In Tests (HEDDLE_TEST_GUARD) muss HEDDLE_HOME
// unter einem Temp-Ordner liegen: dort laufen nie die echten Daten.
func Home() (string, error) {
	raw := envconfig.Get("HEDDLE_HOME")
	if os.Getenv("HEDDLE_TEST_GUARD") != "" {
		if raw == "" {
			return "", errors.New("Test ohne HEDDLE_HOME: Fabric-Tests brauchen ein temporäres HEDDLE_HOME unter dem Temp-Ordner")
		}
		if !underTemp(raw) {
			return "", fmt.Errorf("Test-HEDDLE_HOME liegt nicht unter einem Temp-Ordner: %s", raw)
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
	if extra := os.Getenv("HEDDLE_TEST_ROOT"); extra != "" {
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

// DB ist eine offene heddle-Datenbank.
type DB struct {
	SQL  *sql.DB
	Home string
}

// Open öffnet die Datenbank. Eine fehlende oder nicht migrierte Ablage ist
// ein Fehler; bootstrap.Ensure legt sie vorher an bzw. hebt sie.
func Open() (*DB, error) {
	home, err := Home()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "heddle.db")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("Datenbank fehlt: %s (heddle migrate anlegen lassen)", path)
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
		return nil, fmt.Errorf("Datenbank %s hat Schema %d, heddle versteht %d (heddle migrate ausführen)", path, version, SchemaVersion)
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
	conn, err := openPath(filepath.Join(home, "heddle.db"))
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
