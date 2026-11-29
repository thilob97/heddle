// Slots für gleichzeitige Prüfläufe wie fablib.verifyslots: dauerhafte
// `flock`-Dateien unter `<HEDDLE_HOME>/verify-slots`, Besitzdateien unter
// `verify-runs`, Startfenster unter `verify-starts`.
package pipeline

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// Slot-Grenzen wie verifyslots.
const (
	DefaultMaxVerify    = 2
	MinVerify           = 1
	WaitTimeoutDefault  = 1800.0
	acquirePollSleep    = 50 * time.Millisecond
	acquireWaitInterval = 30.0
)

// waitTimeout entspricht verifyslots.wait_timeout.
func waitTimeout() float64 {
	raw := strings.TrimSpace(envconfig.Get("HEDDLE_VERIFY_WAIT"))
	if raw == "" {
		return WaitTimeoutDefault
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(value >= 0) {
		return WaitTimeoutDefault
	}
	return value
}

// Limit entspricht verifyslots.limit: Roster-`max_verify`, sonst 2; nie ein
// Fehler nach außen.
func Limit(db *store.DB) int {
	if db == nil {
		return DefaultMaxVerify
	}
	if _, found, err := db.ConfigGet(store.RosterKey); err != nil || !found {
		return DefaultMaxVerify
	}
	data, err := roster.Load(db)
	if err != nil {
		return DefaultMaxVerify
	}
	expansion, err := data.Expansion()
	if err != nil || expansion.MaxVerify < MinVerify {
		return DefaultMaxVerify
	}
	return expansion.MaxVerify
}

// slotDir entspricht verifyslots.slot_dir.
func slotDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-slots")
	_ = os.MkdirAll(path, 0o777)
	return path
}

// runDir entspricht verifyslots.run_dir.
func runDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-runs")
	_ = os.MkdirAll(path, 0o777)
	return path
}

// runPath entspricht verifyslots.run_path.
func runPath(runID int64) string {
	return filepath.Join(runDir(), fmt.Sprintf("run-%d.lock", runID))
}

// startDir entspricht verifyslots.start_dir.
func startDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-starts")
	_ = os.MkdirAll(path, 0o777)
	return path
}

var unsafeStartChars = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// startPath entspricht verifyslots.start_path.
func startPath(ticket, head string) string {
	if head == "" {
		head = "ohne-head"
	}
	safe := unsafeStartChars.ReplaceAllString(ticket+"-"+head, "-")
	return filepath.Join(startDir(), safe+".lock")
}

// LockFile ist eine gehaltene flock-Datei; Release ist idempotent.
type LockFile struct {
	path     string
	file     *os.File
	released bool
}

// Release gibt Sperre und Deskriptor frei.
func (lock *LockFile) Release() {
	if lock == nil || lock.released {
		return
	}
	lock.released = true
	file := lock.file
	lock.file = nil
	if file == nil {
		return
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	_ = file.Close()
}

// Slot ist ein belegter Prüfplatz.
type Slot struct {
	*LockFile
	Index int
}

// RunLock ist die Besitzdatei eines Laufs.
type RunLock struct {
	*LockFile
	RunID int64
}

func openLock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
}

func writePID(file *os.File) {
	_ = file.Truncate(0)
	_, _ = file.Seek(0, 0)
	_, _ = file.WriteString(strconv.Itoa(os.Getpid()))
}

// StartClaim entspricht verifyslots.start_claim: das kurze Startfenster für
// Ticket und HEAD serialisieren.
func StartClaim(ticket, head string) (*LockFile, error) {
	path := startPath(ticket, head)
	file, err := openLock(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	writePID(file)
	return &LockFile{path: path, file: file}, nil
}

// ClaimRun entspricht verifyslots.claim_run.
func claimRun(runID int64) (*RunLock, error) {
	path := runPath(runID)
	file, err := openLock(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	writePID(file)
	return &RunLock{LockFile: &LockFile{path: path, file: file}, RunID: runID}, nil
}

// Abandoned entspricht verifyslots.abandoned.
func Abandoned(runID int64) (bool, error) {
	file, err := openLock(runPath(runID))
	if err != nil {
		return false, err
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		file.Close()
		if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EAGAIN) {
			return false, nil
		}
		return false, err
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	file.Close()
	return true, nil
}

// tryAcquire entspricht verifyslots._try_acquire.
func tryAcquire(directory string, count int) (*Slot, error) {
	for index := range count {
		path := filepath.Join(directory, fmt.Sprintf("slot-%d.lock", index))
		file, err := openLock(path)
		if err != nil {
			return nil, err
		}
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil {
			file.Close()
			if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EAGAIN) {
				continue
			}
			return nil, err
		}
		writePID(file)
		return &Slot{LockFile: &LockFile{path: path, file: file}, Index: index}, nil
	}
	return nil, nil
}

// Acquire entspricht verifyslots.acquire: onWait läuft genau einmal, bevor
// gewartet wird; onPoll alle `pollEvery` Sekunden.
func Acquire(limit int, onWait func(), timeout *float64, onPoll func(), pollEvery float64) (*Slot, error) {
	count := limit
	if count < MinVerify {
		count = MinVerify
	}
	waitSeconds := waitTimeout()
	if timeout != nil {
		waitSeconds = *timeout
	}
	directory := slotDir()
	announced := false
	began := time.Now()
	polled := began
	for {
		slot, err := tryAcquire(directory, count)
		if err != nil {
			return nil, err
		}
		if slot != nil {
			return slot, nil
		}
		waited := time.Since(began).Seconds()
		if waited >= waitSeconds {
			return nil, store.UserError{Msg: fmt.Sprintf(
				"Warteschlange: nach %.0f s kein Prüfslot frei (max. %d gleichzeitig). "+
					"Laufende Prüfläufe abwarten oder HEDDLE_VERIFY_WAIT erhöhen.",
				math.Round(waited), count)}
		}
		if !announced {
			announced = true
			if onWait != nil {
				onWait()
			}
		}
		if onPoll != nil && time.Since(polled).Seconds() >= pollEvery {
			polled = time.Now()
			onPoll()
		}
		time.Sleep(acquirePollSleep)
	}
}
