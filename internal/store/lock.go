// Exklusive Sperre auf `<HEDDLE_HOME>/lock` wie store.locked/_flock der
// Python-CLI: Beide Fassungen schließen sich damit gegenseitig aus. Die
// Sperre hält nur kurze Zustandsänderungen; gelesen wird ohne sie.
package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
)

// LockTimeoutDefault ist das Zeitlimit aus store.LOCK_TIMEOUT_DEFAULT.
const LockTimeoutDefault = 30.0

// LockError meldet eine Sperre, die ein anderer Prozess hält.
type LockError struct{ Msg string }

func (e *LockError) Error() string { return e.Msg }

// lockTimeout entspricht store._lock_timeout: Sekunden aus HEDDLE_LOCK_TIMEOUT,
// sonst der Standard; negative und unlesbare Werte fallen zurück.
func lockTimeout() time.Duration {
	raw := envconfig.Get("HEDDLE_LOCK_TIMEOUT")
	if strings.TrimSpace(raw) == "" {
		return time.Duration(LockTimeoutDefault * float64(time.Second))
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || !(value >= 0) {
		return time.Duration(LockTimeoutDefault * float64(time.Second))
	}
	return time.Duration(value * float64(time.Second))
}

// Tx ist die laufende Schreibtransaktion unter der Sperre. Geschrieben und
// gelesen wird über dieselbe Verbindung: Python führt die ganze Transaktion
// auf einer Verbindung aus, und die Lesemodelle müssen die noch nicht
// festgeschriebenen Zeilen sehen.
type Tx struct {
	db  *DB
	ctx context.Context
}

// Exec führt eine Anweisung in der Transaktion aus.
func (t *Tx) Exec(query string, args ...any) (sql.Result, error) {
	return t.db.SQL.ExecContext(t.ctx, query, args...)
}

// QueryRow liest eine Zeile in der Transaktion.
func (t *Tx) QueryRow(query string, args ...any) *sql.Row {
	return t.db.SQL.QueryRowContext(t.ctx, query, args...)
}

// Query liest mehrere Zeilen in der Transaktion.
func (t *Tx) Query(query string, args ...any) (*sql.Rows, error) {
	return t.db.SQL.QueryContext(t.ctx, query, args...)
}

// Locked entspricht store.locked: exklusiver flock, tägliche Sicherung,
// danach eine Transaktion (`BEGIN IMMEDIATE`), die mit Erfolg festgeschrieben
// und sonst verworfen wird. `fn` baut die Nutzlast und schreibt sie über die
// Transaktion.
//
// Die Verbindung wird für die Dauer der Sperre auf eine einzige begrenzt:
// Nur so sieht ein Lesemodell, das `fn` baut, die eigenen, noch nicht
// festgeschriebenen Zeilen – wie in der Python-CLI, die eine Verbindung für
// alles benutzt.
func (db *DB) Locked(fn func(*Tx) error) error {
	return db.lockWith(-1, fn)
}

// LockedTimeout entspricht `store.locked(timeout=…)`: dasselbe wie Locked,
// aber mit einem eigenen Zeitlimit statt HEDDLE_LOCK_TIMEOUT.
func (db *DB) LockedTimeout(timeout time.Duration, fn func(*Tx) error) error {
	return db.lockWith(timeout, fn)
}

func (db *DB) lockWith(timeout time.Duration, fn func(*Tx) error) error {
	if err := os.MkdirAll(db.Home, 0o777); err != nil {
		return err
	}
	handle, err := os.OpenFile(filepath.Join(db.Home, "lock"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o666)
	if err != nil {
		return err
	}
	defer handle.Close()
	if err := acquireLock(handle, db.Home, timeout); err != nil {
		return err
	}
	defer syscall.Flock(int(handle.Fd()), syscall.LOCK_UN) //nolint:errcheck
	defer clearHolder(db.Home)

	previous := db.SQL.Stats().MaxOpenConnections
	db.SQL.SetMaxOpenConns(1)
	defer db.SQL.SetMaxOpenConns(previous)

	db.maybeDailyBackup()

	ctx := context.Background()
	if _, err := db.SQL.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	tx := &Tx{db: db, ctx: ctx}
	if err := fn(tx); err != nil {
		_, _ = db.SQL.ExecContext(ctx, "ROLLBACK")
		return err
	}
	if _, err := db.SQL.ExecContext(ctx, "COMMIT"); err != nil {
		_, _ = db.SQL.ExecContext(ctx, "ROLLBACK")
		return err
	}
	return nil
}

// acquireLock entspricht store._acquire: nicht blockierendes flock mit
// Zeitlimit und Halterinformation bei Erfolg.
func acquireLock(handle *os.File, home string, timeout time.Duration) error {
	if timeout < 0 {
		timeout = lockTimeout()
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(handle.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return writeHolder(home)
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return err
		}
		if !time.Now().Before(deadline) {
			return &LockError{Msg: lockBusyText(home)}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// lockHolder ist der Inhalt von `lock.holder`.
type lockHolder struct {
	PID        int     `json:"pid"`
	Command    string  `json:"command"`
	Started    float64 `json:"started"`
	HasStarted bool    `json:"-"`
}

func holderPath(home string) string { return filepath.Join(home, "lock.holder") }

// holderCommand entspricht store._holder_command: der ganze Aufruf, gekürzt.
func holderCommand() string {
	command := strings.TrimSpace(strings.Join(os.Args, " "))
	if command == "" {
		return "heddle"
	}
	runes := []rune(command)
	if len(runes) > 120 {
		return string(runes[:120])
	}
	return command
}

// writeHolder legt die Halterinformation atomar neben die Sperre.
func writeHolder(home string) error {
	payload := lockHolder{
		PID:     os.Getpid(),
		Command: holderCommand(),
		Started: float64(time.Now().UnixNano()) / 1e9,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	fd, err := os.CreateTemp(home, ".heddle-*.tmp")
	if err != nil {
		return err
	}
	tmp := fd.Name()
	defer os.Remove(tmp)
	if _, err := fd.Write(data); err != nil {
		fd.Close()
		return err
	}
	if err := fd.Sync(); err != nil {
		fd.Close()
		return err
	}
	if err := fd.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, holderPath(home))
}

// clearHolder entfernt die Halterinformation wie store._clear_holder.
func clearHolder(home string) {
	_ = os.Remove(holderPath(home))
}

// readHolder liest die Halterinformation; unlesbare oder unvollständige
// Dateien zählen wie in Python als „unbekannt“.
func readHolder(home string) (lockHolder, bool) {
	raw, err := os.ReadFile(holderPath(home))
	if err != nil {
		return lockHolder{}, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var data map[string]any
	if err := decoder.Decode(&data); err != nil {
		return lockHolder{}, false
	}
	pidNumber, ok := data["pid"].(json.Number)
	if !ok {
		return lockHolder{}, false
	}
	pid, err := pidNumber.Int64()
	if err != nil {
		return lockHolder{}, false
	}
	command, _ := data["command"].(string)
	if command == "" {
		command = "heddle"
	}
	holder := lockHolder{PID: int(pid), Command: command}
	switch started := data["started"].(type) {
	case json.Number:
		if value, err := started.Float64(); err == nil {
			holder.Started, holder.HasStarted = value, true
		}
	case string:
		if value, err := strconv.ParseFloat(strings.TrimSpace(started), 64); err == nil {
			holder.Started, holder.HasStarted = value, true
		}
	case bool:
		holder.HasStarted = true
		if started {
			holder.Started = 1
		}
	}
	return holder, true
}

// lockBusyText entspricht store._lock_busy_text samt Halter und Alter.
func lockBusyText(home string) string {
	holder, ok := readHolder(home)
	if !ok {
		return "heddle-Sperre gesperrt (Halter unbekannt)"
	}
	age := 0
	if holder.HasStarted {
		now := float64(time.Now().UnixNano()) / 1e9
		if delta := int(now - holder.Started); delta > 0 {
			age = delta
		}
	}
	return fmt.Sprintf("heddle-Sperre gesperrt von PID %d (%s) seit %d s",
		holder.PID, holder.Command, age)
}
