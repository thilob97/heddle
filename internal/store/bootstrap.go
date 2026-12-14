// Aufbau der Ablage: eine frische Datenbank im aktuellen Schema anlegen und
// beim Öffnen einer bestehenden Datei die Schema-Version prüfen.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/filelock"
)

// MigrateReport beschreibt, was `heddle migrate` vorgefunden hat: angelegt,
// aktuell oder migriert, mit den Schritten dieses Aufrufs und der Sicherung.
type MigrateReport struct {
	Status  string
	DB      string
	Schema  int
	From    int
	Applied []AppliedMigration
	Backup  string
	History []AppliedMigration
}

// Paths einer Ablage.
func lockPath(home string) string { return filepath.Join(home, "lock") }
func dbPath(home string) string   { return filepath.Join(home, "heddle.db") }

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

// requireSchema lehnt jede Datenbank ab, die nicht das aktuelle Schema trägt.
func requireSchema(path string) error {
	version, err := schemaVersionOf(path)
	if err != nil {
		return err
	}
	if version != SchemaVersion {
		return fmt.Errorf("%s: Schema %d wird nicht unterstützt (erwartet %d)",
			path, version, SchemaVersion)
	}
	return nil
}

// Ensure legt eine fehlende Datenbank an und hebt eine bestehende über die
// Migrationen auf die aktuelle Schema-Version.
func Ensure(home string) error {
	if err := os.MkdirAll(home, 0o777); err != nil {
		return err
	}
	if fileExists(dbPath(home)) {
		_, _, err := upgrade(home)
		return err
	}
	err := withFileLock(home, func() error {
		if fileExists(dbPath(home)) {
			return nil
		}
		return installEmpty(home)
	})
	if err != nil {
		return err
	}
	_, _, err = upgrade(home)
	return err
}

// Migrate legt eine fehlende Datenbank an oder meldet den Stand der
// bestehenden. Eine Datenbank mit fremdem Schema ist ein Fehler.
func Migrate(home string) (MigrateReport, error) {
	if err := os.MkdirAll(home, 0o777); err != nil {
		return MigrateReport{}, err
	}
	report := MigrateReport{DB: dbPath(home), Schema: SchemaVersion}
	if fileExists(dbPath(home)) {
		from, err := schemaVersionOf(report.DB)
		if err != nil {
			return report, err
		}
		applied, backup, err := upgrade(home)
		if err != nil {
			return report, err
		}
		report.From, report.Applied, report.Backup = from, applied, backup
		report.Status = "current"
		if len(applied) > 0 {
			report.Status = "migrated"
		}
		report.History, err = MigrationHistory(home)
		return report, err
	}
	err := withFileLock(home, func() error {
		if fileExists(report.DB) {
			report.Status = "current"
			return requireSchema(report.DB)
		}
		report.Status = "created"
		return installEmpty(home)
	})
	if err != nil {
		return MigrateReport{}, err
	}
	report.From = SchemaVersion
	return report, nil
}

// openPath öffnet eine SQLite-Datei mit den PRAGMAs jeder Verbindung.
func openPath(path string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", SQLiteDSN(path))
	if err != nil {
		return nil, err
	}
	if err := tuneConnection(conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// tuneConnection setzt die PRAGMAs jeder Verbindung.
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

// installEmpty baut eine frische Datenbank im aktuellen Schema samt der
// mitgelieferten Prompts und Vorlagen.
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
	file, err := os.CreateTemp(home, ".heddle-*.db")
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		return "", err
	}
	return path, nil
}

// withFileLock nimmt die exklusive Sperre auf `<home>/lock` mit dem Zeitlimit
// aus HEDDLE_LOCK_TIMEOUT und Halterinformation.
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
	defer filelock.Unlock(handle)
	return fn()
}

// fileExists meldet eine vorhandene reguläre Datei.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
