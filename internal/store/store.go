// Package store öffnet die gemeinsame SQLite-Datenbank. Schema und Migration
// gehören heddle selbst; bootstrap legt eine fehlende Ablage an und hebt eine
// bestehende auf die aktuelle Schema-Version.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/thilob97/heddle/internal/envconfig"
)

// SchemaVersion ist die Version (`PRAGMA user_version`), die heddle versteht:
// BaseSchemaVersion plus die Schritte in Migrations (migrations.go).
const SchemaVersion = 6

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
		raw = envconfig.HomeDefault()
	}
	return expand(raw), nil
}

func underTemp(raw string) bool {
	path := resolveExisting(expand(raw))
	roots := []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
	if extra := os.Getenv("HEDDLE_TEST_ROOT"); extra != "" {
		roots = append(roots, extra)
	}
	for _, root := range roots {
		resolved := resolveExisting(root)
		if samePathOrBelow(path, resolved) {
			return true
		}
	}
	return false
}

// resolveExisting löst Symlinks im vorhandenen Teil eines Pfads auf und lässt
// fehlende Teile stehen. Windows: EvalSymlinks normalisiert dabei die
// Schreibweise vorhandener Teile (RUNNER~1 wird zu RUNNERADMIN), während ein
// fehlendes HEDDLE_HOME sonst in Kurzform bliebe und nicht mehr zum
// Temp-Wurzelverzeichnis passte.
func resolveExisting(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	missing := []string{}
	current := path
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return filepath.Clean(path)
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(append([]string{resolved}, missing...)...)
		}
	}
}

// samePathOrBelow vergleicht einen Pfad mit einem Wurzelverzeichnis; unter
// Windows ohne Rücksicht auf Groß-/Kleinschreibung.
func samePathOrBelow(path, root string) bool {
	if samePathOrBelowFold(path, root) {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	return samePathOrBelowFold(strings.ToLower(path), strings.ToLower(root))
}

func samePathOrBelowFold(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+string(os.PathSeparator))
}

// SQLiteDSN baut den Treiber-DSN für eine Datei. Windows-Pfade enthalten
// Backslashes und Laufwerksbuchstaben; als `file:`-URI mit Vorwärtsschrägen
// und Prozent-Escaping versteht SQLite sie auf jedem System.
func SQLiteDSN(path string) string {
	slash := filepath.ToSlash(path)
	// Windows: `C:/…` braucht ein führendes `/`, sonst liest SQLite den
	// Laufwerksbuchstaben als URI-Authority (`file:///C:/…`).
	if filepath.VolumeName(path) != "" {
		slash = "/" + slash
	}
	dsn := url.URL{Scheme: "file", Path: slash}
	dsn.RawQuery = "_pragma=busy_timeout(30000)"
	return dsn.String()
}

// expand setzt ein führendes ~ auf den Benutzerordner um.
func expand(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// DB ist eine offene heddle-Datenbank.
type DB struct {
	SQL  *sql.DB
	Home string
}

// Open öffnet die Datenbank. Eine fehlende Ablage oder ein fremdes Schema ist
// ein Fehler; bootstrap.Ensure legt sie vorher an bzw. prüft sie.
func Open() (*DB, error) {
	home, err := Home()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "heddle.db")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("Datenbank fehlt: %s (heddle migrate anlegen lassen)", path)
	}
	conn, err := sql.Open("sqlite", SQLiteDSN(path))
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
		return nil, fmt.Errorf("%s: Schema %d wird nicht unterstützt (erwartet %d)", path, version, SchemaVersion)
	}
	abs, err := filepath.Abs(home)
	if err == nil {
		home = abs
	}
	return &DB{SQL: conn, Home: home}, nil
}

// OpenHome öffnet die Datenbank eines ausdrücklich genannten Ordners. Der
// Aufrufer hat sie vorher angelegt (bootstrap.EnsureHome).
func OpenHome(home string) (*DB, error) {
	path := filepath.Join(home, "heddle.db")
	if err := requireSchema(path); err != nil {
		return nil, err
	}
	conn, err := openPath(path)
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

// Statuses in fester Reihenfolge.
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
