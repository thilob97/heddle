// Autopilot-Steuerung wie fablib/autopilot.py: Status in `meta.autopilot`,
// Log in `autopilot_log`, Pausemarke in `meta.autopilot_pause`, Start im
// Terminal `autopilot`. Die Schleife selbst (`autopilot run`) bleibt bei der
// Python-CLI.
package ops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

const (
	// AutopilotTerminal ist das Terminal des Autopiloten.
	AutopilotTerminal = "autopilot"
	autopilotKey      = "autopilot"
	autopilotPauseKey = "autopilot_pause"
	autopilotLogMax   = 2000
)

// ReadState entspricht autopilot.read_state: fehlt der Status oder ist er
// kaputt, kommt ein leeres Objekt.
func ReadState(db *store.DB) *pyjson.Object {
	raw, ok, err := db.MetaValue(autopilotKey)
	if err != nil || !ok || raw == "" {
		return pyjson.New()
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return pyjson.New()
	}
	object, _ := parsed.(*pyjson.Object)
	if object == nil {
		return pyjson.New()
	}
	return object
}

// Paused entspricht autopilot.paused: Pausemarke der Abnahme.
func Paused(db *store.DB) bool {
	disabled, err := hasMeta(db, autopilotPauseKey)
	return err == nil && disabled
}

// ClearPause entspricht autopilot._clear_pause.
func ClearPause(db *store.DB) error { return metaDelete(db, autopilotPauseKey) }

// parseUntil entspricht autopilot.parse_until: `HH:MM` als nächste lokale
// Zeit, `""`/`done` als nil.
func parseUntil(value string) (*time.Time, error) {
	text := strings.ToLower(strings.TrimSpace(value))
	if text == "" || text == "done" {
		return nil, nil
	}
	match := untilRE.FindStringSubmatch(text)
	if match == nil {
		return nil, fmt.Errorf("Ungültige Endzeit: %s (erwartet HH:MM oder done)", pyjson.Repr(value))
	}
	hour, _ := strconv.Atoi(match[1])
	minute, _ := strconv.Atoi(match[2])
	if hour > 23 || minute > 59 {
		return nil, fmt.Errorf("Ungültige Endzeit: %s (erwartet HH:MM oder done)", pyjson.Repr(value))
	}
	now, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	base := time.UnixMilli(now).In(time.Local)
	target := time.Date(base.Year(), base.Month(), base.Day(), hour, minute, 0, 0, time.Local)
	if !target.After(base) {
		target = target.AddDate(0, 0, 1)
	}
	return &target, nil
}

var untilRE = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)

// endText entspricht autopilot._end_text_for.
func endText(end *time.Time) string {
	if end == nil {
		return ""
	}
	return end.Format("2006-01-02T15:04")
}

// LogLine entspricht autopilot.log: Zeile ins Autopilotlog schreiben und
// ihren gekürzten Text für `last_action` zurückgeben.
func LogLine(db *store.DB, msg string) (string, error) {
	now, err := clock.NowMS()
	if err != nil {
		return "", err
	}
	line := time.UnixMilli(now).In(time.Local).Format("15:04:05") + " " + msg
	err = db.Locked(func(tx *store.Tx) error {
		if _, err := tx.Exec("INSERT INTO autopilot_log(at,line) VALUES (?,?)", now, line); err != nil {
			return err
		}
		if _, err := tx.Exec(
			"DELETE FROM autopilot_log WHERE id NOT IN ("+
				"SELECT id FROM autopilot_log ORDER BY id DESC LIMIT ?)", autopilotLogMax); err != nil {
			return err
		}
		if _, err := db.BumpRev(tx); err != nil {
			return err
		}
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		return "", err
	}
	return truncateRunes(line, 200), nil
}

// ParseUntil entspricht autopilot.parse_until.
func ParseUntil(value string) (*time.Time, error) { return parseUntil(value) }

// EndText entspricht autopilot._end_text_for.
func EndText(end *time.Time) string { return endText(end) }

// SetPause entspricht autopilot._pause.
func SetPause(db *store.DB, reason string) error { return metaSet(db, autopilotPauseKey, reason) }

// WriteState entspricht autopilot.write_state; lastAction nil lässt den
// bisherigen `last_action` stehen.
func WriteState(db *store.DB, state, reason, end string, lastAction *string) error {
	return writeState(db, state, reason, end, lastAction)
}

// writeState entspricht autopilot.write_state.
func writeState(db *store.DB, state, reason, end string, lastAction *string) error {
	previous := ReadState(db)
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	pausedSince := ""
	if state == "paused" {
		if previousState, _ := previous.Get("state"); pyText(previousState) == "paused" {
			if since, ok := previous.Get("paused_since"); ok && truthyAny(since) {
				pausedSince = pyText(since)
			}
		}
		if pausedSince == "" {
			pausedSince = strconv.FormatInt(now, 10)
		}
	}
	action := ""
	if lastAction != nil {
		action = *lastAction
	}
	data := pyjson.New().
		Set("state", state).
		Set("reason", reason).
		Set("end", end).
		Set("updated_at", now).
		Set("paused_since", pausedSince).
		Set("last_action", action).
		Set("log", "db").
		Set("pid", os.Getpid())
	encoded, err := pyjson.MarshalCompact(data)
	if err != nil {
		return err
	}
	return metaSet(db, autopilotKey, string(encoded))
}

// StartResult ist das Ergebnis von autopilot.start.
type StartResult struct {
	Repo string
}

// Start entspricht autopilot.start.
func Start(db *store.DB, until string, cwd string) (StartResult, error) {
	value := until
	if value == "" {
		value = "done"
	}
	end, err := parseUntil(value)
	if err != nil {
		return StartResult{}, err
	}
	folder, err := filepath.Abs(cwd)
	if err != nil {
		return StartResult{}, err
	}
	repo := reports.MainToplevel(folder)
	if repo == "" {
		return StartResult{}, fmt.Errorf(
			"%s ist kein Git-Repository; fab autopilot start im Checkout des Repos ausführen (z. B. cd ~/.config/herdr-app)",
			folder)
	}
	live, err := hc.Live()
	if err != nil {
		return StartResult{}, err
	}
	if _, ok := live[AutopilotTerminal]; ok {
		return StartResult{}, errors.New("Autopilot läuft schon (Terminal autopilot)")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return StartResult{}, errors.New("python3 nicht im PATH; die Python-CLI braucht es")
	}
	argv := []string{python, ProgramPath(), "autopilot", "run", "--until", value}
	if _, err := hc.Run(AutopilotTerminal, repo, argv, nil,
		[][2]string{{"fab.role", "autopilot"}}, true); err != nil {
		return StartResult{}, err
	}
	line, err := LogLine(db, "Autopilot gestartet in "+repo+", Ende "+value)
	if err != nil {
		return StartResult{}, err
	}
	pauseActive := Paused(db)
	state := "running"
	reason := ""
	if pauseActive {
		state = "paused"
		reason = "main nach Merge rot – Abnahmen pausiert"
	}
	if err := writeState(db, state, reason, endText(end), &line); err != nil {
		return StartResult{}, err
	}
	return StartResult{Repo: repo}, nil
}

// Stop entspricht autopilot.stop.
func Stop(db *store.DB) error {
	hc.Kill(AutopilotTerminal)
	if err := ClearPause(db); err != nil {
		return err
	}
	previous := ReadState(db)
	line, err := LogLine(db, "Autopilot gestoppt")
	if err != nil {
		return err
	}
	end := ""
	if value, ok := previous.Get("end"); ok {
		end = pyText(value)
	}
	return writeState(db, "stopped", "gestoppt", end, &line)
}

// Resume entspricht autopilot.resume. Rückgabe: `resumed`, `not-paused` oder
// `no-state`.
func Resume(db *store.DB) (string, error) {
	if err := ClearPause(db); err != nil {
		return "", err
	}
	previous := ReadState(db)
	if previous.Len() == 0 {
		return "no-state", nil
	}
	if state, _ := previous.Get("state"); pyText(state) != "paused" {
		return "not-paused", nil
	}
	line, err := LogLine(db, "Autopilot fortgesetzt")
	if err != nil {
		return "", err
	}
	end := ""
	if value, ok := previous.Get("end"); ok {
		end = pyText(value)
	}
	if err := writeState(db, "running", "", end, &line); err != nil {
		return "", err
	}
	return "resumed", nil
}

// truthyAny bildet Pythons Wahrheitswert für die hier vorkommenden Typen ab.
func truthyAny(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	}
	return true
}

// pyText entspricht `str(value or "")`: nil und falsche Werte ergeben "".
func pyText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return pyjson.Float(typed)
	}
	return ""
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
