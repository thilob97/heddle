// Tests für Sperre und Schreibroutine: exklusiver flock, Halterdatei,
// Zeitlimit und `meta.rev` in einer Transaktion.
package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func openLockTestDB(t *testing.T) *DB {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "heddle.db")
	sqlDB, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(30000)")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../docs/contract/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(schema), "CREATE TABLE sqlite_sequence(name,seq);", "")
	if _, err := sqlDB.Exec(text); err != nil {
		t.Fatalf("Schema: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return &DB{SQL: sqlDB, Home: dir}
}

func TestLockedSchreibtLesemodellUndRev(t *testing.T) {
	t.Setenv("HEDDLE_NOW", "1800000000000")
	db := openLockTestDB(t)
	for want := int64(1); want <= 2; want++ {
		var rev int64
		err := db.Locked(func(tx *Tx) error {
			if _, err := os.Stat(holderPath(db.Home)); err != nil {
				t.Errorf("Halterdatei fehlt während der Sperre: %v", err)
			}
			if err := db.WriteReadModel(tx, ReadModelKeyIndex, "{\"a\": 1}\n"); err != nil {
				return err
			}
			var err error
			rev, err = db.BumpRev(tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if rev != want {
			t.Fatalf("rev = %d, will %d", rev, want)
		}
	}
	current, err := db.MetaRevision()
	if err != nil {
		t.Fatal(err)
	}
	if current != 2 {
		t.Fatalf("MetaRevision = %d", current)
	}
	value, ok, err := readModel(db, ReadModelKeyIndex)
	if err != nil || !ok || value != "{\"a\": 1}\n" {
		t.Fatalf("read_models = %q, %v, %v", value, ok, err)
	}
	if _, err := os.Stat(holderPath(db.Home)); !os.IsNotExist(err) {
		t.Fatalf("Halterdatei blieb liegen: %v", err)
	}
}

func readModel(db *DB, key string) (string, bool, error) {
	var value sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value.String, value.Valid, nil
}

func TestLockZeitlimitMeldetHalter(t *testing.T) {
	db := openLockTestDB(t)
	handle, err := os.OpenFile(filepath.Join(db.Home, "lock"), os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	if err := syscall.Flock(int(handle.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(handle.Fd()), syscall.LOCK_UN) //nolint:errcheck
	if err := writeHolder(db.Home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEDDLE_LOCK_TIMEOUT", "0")
	err = db.Locked(func(*Tx) error { return nil })
	var lockErr *LockError
	if !errors.As(err, &lockErr) {
		t.Fatalf("Locked = %v", err)
	}
	if !strings.Contains(lockErr.Msg, "heddle-Sperre gesperrt von PID") ||
		!strings.Contains(lockErr.Msg, "seit 0 s") {
		t.Fatalf("Meldung = %q", lockErr.Msg)
	}
}

func TestLockZeitlimitOhneHalter(t *testing.T) {
	db := openLockTestDB(t)
	handle, err := os.OpenFile(filepath.Join(db.Home, "lock"), os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	if err := syscall.Flock(int(handle.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(handle.Fd()), syscall.LOCK_UN) //nolint:errcheck
	t.Setenv("HEDDLE_LOCK_TIMEOUT", "0")
	err = db.Locked(func(*Tx) error { return nil })
	var lockErr *LockError
	if !errors.As(err, &lockErr) {
		t.Fatalf("Locked = %v", err)
	}
	if lockErr.Msg != "heddle-Sperre gesperrt (Halter unbekannt)" {
		t.Fatalf("Meldung = %q", lockErr.Msg)
	}
}

func TestBumpRevIgnoriertUnlesbarenZaehler(t *testing.T) {
	db := openLockTestDB(t)
	if _, err := db.SQL.Exec("INSERT INTO meta(key,value) VALUES ('rev','abc')"); err != nil {
		t.Fatal(err)
	}
	var rev int64
	if err := db.Locked(func(tx *Tx) error {
		var err error
		rev, err = db.BumpRev(tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if rev != 1 {
		t.Fatalf("rev = %d", rev)
	}
}
