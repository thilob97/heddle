// Slots für gleichzeitige Prüfläufe: dauerhafte
// `flock`-Dateien unter `<HEDDLE_HOME>/verify-slots`, Besitzdateien unter
// `verify-runs`, Startfenster unter `verify-starts`.
package pipeline

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/filelock"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// Slot-Grenzen der Prüfläufe.
const (
	DefaultMaxVerify    = 2
	MinVerify           = 1
	WaitTimeoutDefault  = 1800.0
	acquirePollSleep    = 50 * time.Millisecond
	acquireWaitInterval = 30.0
)

// waitTimeout liefert die Wartefrist aus HEDDLE_VERIFY_WAIT, sonst die Vorgabe.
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

// Limit liefert das Roster-`max_verify`, sonst 2; Fehler ergeben den
// Vorgabewert.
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

// slotDir liefert und erzeugt den Ordner der Prüfslots unter dem Home.
func slotDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-slots")
	_ = os.MkdirAll(path, 0o777)
	return path
}

// runDir liefert und erzeugt den Ordner der Besitzdateien.
func runDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-runs")
	_ = os.MkdirAll(path, 0o777)
	return path
}

// runPath liefert die Besitzdatei eines Laufs.
func runPath(runID int64) string {
	return filepath.Join(runDir(), fmt.Sprintf("run-%d.lock", runID))
}

// startDir liefert und erzeugt den Ordner der Startfenster.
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

// startPath liefert die Startfenster-Datei für Ticket und HEAD.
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
	filelock.Unlock(file)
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

// StartClaim serialisiert das kurze Startfenster für Ticket und HEAD.
func StartClaim(ticket, head string) (*LockFile, error) {
	path := startPath(ticket, head)
	file, err := openLock(path)
	if err != nil {
		return nil, err
	}
	if err := filelock.Lock(file); err != nil {
		file.Close()
		return nil, err
	}
	writePID(file)
	return &LockFile{path: path, file: file}, nil
}

// claimRun hält die Besitzdatei eines Laufs und schreibt die eigene PID
// hinein.
func claimRun(runID int64) (*RunLock, error) {
	path := runPath(runID)
	file, err := openLock(path)
	if err != nil {
		return nil, err
	}
	if err := filelock.Lock(file); err != nil {
		file.Close()
		return nil, err
	}
	writePID(file)
	return &RunLock{LockFile: &LockFile{path: path, file: file}, RunID: runID}, nil
}

// Abandoned meldet, ob kein Besitzer mehr die Datei des Laufs hält.
func Abandoned(runID int64) (bool, error) {
	file, err := openLock(runPath(runID))
	if err != nil {
		return false, err
	}
	locked, err := filelock.TryLock(file)
	if err != nil {
		file.Close()
		return false, err
	}
	if !locked {
		file.Close()
		return false, nil
	}
	filelock.Unlock(file)
	file.Close()
	return true, nil
}

// tryAcquire versucht der Reihe nach die Slot-Dateien und liefert den ersten
// freien Slot.
func tryAcquire(directory string, count int) (*Slot, error) {
	for index := range count {
		path := filepath.Join(directory, fmt.Sprintf("slot-%d.lock", index))
		file, err := openLock(path)
		if err != nil {
			return nil, err
		}
		locked, err := filelock.TryLock(file)
		if err != nil {
			file.Close()
			return nil, err
		}
		if !locked {
			file.Close()
			continue
		}
		writePID(file)
		return &Slot{LockFile: &LockFile{path: path, file: file}, Index: index}, nil
	}
	return nil, nil
}

// Acquire wartet auf einen freien Slot; onWait läuft genau einmal, bevor
// gewartet wird, onPoll alle `pollEvery` Sekunden.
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
