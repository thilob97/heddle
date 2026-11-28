// Autopilot: nimmt Tickets ab und hält den Betrieb ohne Menschen am Laufen.
// Status, Log und Pausemarke liegen in der Datenbank; Skip-Zustand und die
// Laufzeitgedächtnisse dieser Schleife liegen wie in fablib/autopilot.py im
// Prozess.
package autopilot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/ops"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

const (
	// Terminal ist der Name des Autopilot-Terminals.
	Terminal = "autopilot"
	// IntervalSeconds ist die Pause zwischen zwei Runden.
	IntervalSeconds = 120
	stallMin        = 20.0
	dispatchMin     = 30 * 60.0
	nudgeLock       = 30 * 60.0
	skipAlarmRounds = 3
	skipMetaKey     = "autopilot_skip"

	tailChars      = 600
	quoteMaxLines  = 20
	quoteMaxChars  = 1200
	errorQuoteName = "Fehlerzeilen"
)

// Decide ist der Text, mit dem eine offene Mensch-Frage an den Orchestrator
// geht.
const Decide = "@orchestrator Autopilot heute: Der Mensch ist den ganzen Tag nicht da. " +
	"Triff die offene Entscheidung selbst – die vorsichtigste, umkehrbare Option –, " +
	"begründe sie hier im Ticket und mach weiter. Warten nur bei Löschen außerhalb " +
	"von Worktrees, Geld, Zugangsdaten oder Push."

// errorMarkers entsprechen autopilot.ERROR_MARKERS.
var errorMarkers = []string{"FAIL", "ERROR", "Traceback", "not ok", "failing tests"}

// Laufzeitgedächtnis; reset() leert es.
var (
	paused            bool
	forwarded         = map[string]bool{}
	nudges            = map[string]nudgeState{}
	conflictSent      = map[string]string{}
	lastDispatchNudge float64
	lastAction        string
	endTime           *time.Time
	endText           string
	roundActive       bool
	roundPaths        []string
	roundRepo         string
)

type nudgeState struct {
	count int
	at    float64
}

// Reset leert das Laufzeitgedächtnis (Tests und frischer Lauf).
func Reset() {
	paused = false
	forwarded = map[string]bool{}
	nudges = map[string]nudgeState{}
	conflictSent = map[string]string{}
	lastDispatchNudge = 0
	lastAction = ""
	endTime = nil
	endText = ""
	roundActive = false
	roundPaths = nil
	roundRepo = ""
}

// now entspricht autopilot.now.
func now() time.Time {
	milliseconds, err := clock.NowMS()
	if err != nil {
		return time.UnixMilli(0)
	}
	return time.UnixMilli(milliseconds)
}

// epoch entspricht autopilot.epoch.
func epoch() float64 {
	milliseconds, err := clock.NowMS()
	if err != nil {
		return 0
	}
	return float64(milliseconds) / 1000
}

// ParseUntil entspricht autopilot.parse_until.
func ParseUntil(value string) (*time.Time, error) { return ops.ParseUntil(value) }

// opsEndText entspricht autopilot._end_text_for.
func opsEndText(end *time.Time) string { return ops.EndText(end) }

// WriteState entspricht autopilot.write_state; nil lässt `last_action` stehen.
func WriteState(db *store.DB, state, reason, end string, action *string) error {
	return ops.WriteState(db, state, reason, end, action)
}

// ReadState entspricht autopilot.read_state.
func ReadState(db *store.DB) *pyjson.Object { return ops.ReadState(db) }

// Log schreibt eine Zeile ins Autopilotlog und merkt sie als letzte Aktion.
func Log(db *store.DB, message string) (string, error) {
	line, err := ops.LogLine(db, message)
	if err != nil {
		return "", err
	}
	lastAction = line
	return line, nil
}

// Paused entspricht autopilot.paused.
func Paused(db *store.DB) bool { return ops.Paused(db) }

// Pause entspricht autopilot._pause.
func Pause(db *store.DB, reason string) error { return ops.SetPause(db, reason) }

// ClearPause entspricht autopilot._clear_pause.
func ClearPause(db *store.DB) error { return ops.ClearPause(db) }

// skipState ist der Zustand übersprungener Runden.
type skipState struct {
	count    int64
	paths    []string
	since    int64
	notified bool
	repo     string
}

// readSkip entspricht autopilot.skip_state.
func readSkip(db *store.DB) (skipState, error) {
	raw, found, err := db.MetaValue(skipMetaKey)
	if err != nil {
		return skipState{}, err
	}
	state := skipState{}
	if !found || raw == "" {
		return state, nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return state, nil
	}
	object, ok := parsed.(*pyjson.Object)
	if !ok {
		return state, nil
	}
	if value, ok := object.Get("count"); ok {
		if number, valid := intValue(value); valid {
			state.count = number
		}
	}
	if value, ok := object.Get("paths"); ok {
		for _, item := range arrayOf(value) {
			if text, ok := item.(string); ok {
				state.paths = append(state.paths, text)
			}
		}
	}
	if value, ok := object.Get("since"); ok {
		if number, valid := intValue(value); valid {
			state.since = number
		}
	}
	if value, ok := object.Get("notified"); ok {
		state.notified = truthy(value)
	}
	if value, ok := object.Get("repo"); ok {
		if text, ok := value.(string); ok {
			state.repo = text
		}
	}
	return state, nil
}

// saveSkip entspricht autopilot._save_skip.
func saveSkip(db *store.DB, state skipState) error {
	paths := pyjson.Array{}
	for _, path := range state.paths {
		paths = append(paths, path)
	}
	object := pyjson.New().
		Set("count", state.count).
		Set("paths", paths).
		Set("since", state.since).
		Set("notified", state.notified).
		Set("repo", state.repo)
	encoded, err := pyjson.MarshalCompact(object)
	if err != nil {
		return err
	}
	return setMetaPlain(db, skipMetaKey, string(encoded))
}

// setMetaPlain schreibt eine Marke ohne Revisionszählung.
func setMetaPlain(db *store.DB, key, value string) error {
	return db.Locked(func(tx *store.Tx) error {
		return db.MetaSetTx(tx, key, value)
	})
}

// clearSkip entspricht autopilot._clear_skip.
func clearSkip(db *store.DB) error {
	roundPaths = nil
	roundRepo = ""
	state, err := readSkip(db)
	if err != nil {
		return err
	}
	if state.count == 0 && len(state.paths) == 0 {
		return nil
	}
	if err := setMetaPlain(db, skipMetaKey, ""); err != nil {
		return err
	}
	if state.count >= skipAlarmRounds {
		rebuildIndex(db)
	}
	return nil
}

// recordSkip entspricht autopilot._record_skip.
func recordSkip(db *store.DB, paths []string, repo string) error {
	previous, err := readSkip(db)
	if err != nil {
		return err
	}
	count := previous.count + 1
	since := previous.since
	if since == 0 {
		since = int64(epoch() * 1000)
	}
	state := skipState{count: count, paths: paths, since: since,
		notified: previous.notified, repo: repo}
	if count >= skipAlarmRounds && !state.notified {
		state.notified = true
		if err := saveSkip(db, state); err != nil {
			return err
		}
		rebuildIndex(db)
		text := fmt.Sprintf(
			"Autopilot: main ist seit %d Runden nicht sauber (blockierend: %s).",
			count, strings.Join(paths, ", "))
		if _, err := Log(db, fmt.Sprintf(
			"Alarm: main nicht sauber, Orchestrator geweckt: %s", listRepr(paths))); err != nil {
			return err
		}
		wakeOrchestrator(db, text)
	} else if err := saveSkip(db, state); err != nil {
		return err
	}
	_, err = Log(db, fmt.Sprintf("main nicht sauber, Abnahme übersprungen (%d): %s",
		count, listRepr(paths)))
	return err
}

// RefreshSkip entspricht autopilot.refresh_skip.
func RefreshSkip(db *store.DB) (bool, error) {
	state, err := readSkip(db)
	if err != nil {
		return false, err
	}
	if state.count == 0 {
		return false, nil
	}
	if state.repo == "" || !isDir(state.repo) {
		return false, nil
	}
	if len(gitflow.PendingPaths(state.repo)) > 0 {
		return false, nil
	}
	if err := clearSkip(db); err != nil {
		return false, err
	}
	return true, nil
}

// wakeOrchestrator entspricht autopilot._wake_orchestrator.
func wakeOrchestrator(db *store.DB, text string) {
	data, err := roster.Load(db)
	if err != nil {
		if _, logErr := Log(db, "Orchestrator-Weckung fehlgeschlagen: "+err.Error()); logErr != nil {
			return
		}
		return
	}
	err = db.Locked(func(tx *store.Tx) error {
		_, err := wake.NotifyOrchestrator(db, tx, data, text, nil)
		return err
	})
	if err != nil {
		_, _ = Log(db, "Orchestrator-Weckung fehlgeschlagen: "+err.Error())
	}
}

// rebuildIndex entspricht autopilot._rebuild_index; Fehler bleiben im Log.
func rebuildIndex(db *store.DB) {
	err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		_, _ = Log(db, "Index nach main-Prüfung fehlgeschlagen: "+err.Error())
	}
}

// EnsureCleanMain entspricht autopilot.ensure_clean_main.
func EnsureCleanMain(db *store.DB, repo string) (bool, error) {
	if repo == "" {
		repo = repoRoot("")
	}
	dirty := gitflow.PendingPaths(repo)
	if len(dirty) == 0 {
		if err := clearSkip(db); err != nil {
			return false, err
		}
		return true, nil
	}
	allConfig := true
	for _, path := range dirty {
		if !gitflow.IsConfigPath(path) {
			allConfig = false
			break
		}
	}
	if allConfig {
		args := append([]string{"add", "--"}, dirty...)
		if _, _, _, err := gitflow.Git(args, repo); err != nil {
			return false, err
		}
		_, _, code, err := gitflow.Git(
			[]string{"commit", "-m", "chore: UI-Konfiguration (Autopilot)"}, repo)
		if err != nil {
			return false, err
		}
		if _, err := Log(db, "Konfiguration committet: "+listRepr(dirty)); err != nil {
			return false, err
		}
		if code == 0 {
			if err := clearSkip(db); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, nil
	}
	var paths []string
	if roundActive {
		if roundRepo == "" {
			roundRepo = repo
		}
		for _, path := range dirty {
			if !containsString(roundPaths, path) {
				roundPaths = append(roundPaths, path)
			}
		}
		paths = append([]string{}, roundPaths...)
	} else {
		if err := recordSkip(db, dirty, repo); err != nil {
			return false, err
		}
		paths = dirty
	}
	state, err := readSkip(db)
	if err != nil {
		return false, err
	}
	if _, err := Log(db, fmt.Sprintf(
		"main nicht sauber, Abnahme übersprungen (%d): %s",
		state.count, listRepr(paths))); err != nil {
		return false, err
	}
	return false, nil
}

// BeginRound entspricht autopilot.begin_round.
func BeginRound() {
	roundActive = true
	roundPaths = nil
	roundRepo = ""
}

// EndRound entspricht autopilot.end_round.
func EndRound(db *store.DB) (int64, error) {
	paths := roundPaths
	repo := roundRepo
	roundActive = false
	roundPaths = nil
	roundRepo = ""
	if len(paths) > 0 {
		if err := recordSkip(db, paths, repo); err != nil {
			return 0, err
		}
	}
	state, err := readSkip(db)
	return state.count, err
}

// repoRoot entspricht autopilot._repo_root.
func repoRoot(cwd string) string {
	folder, err := os.Getwd()
	if cwd != "" {
		folder, err = filepath.Abs(cwd)
	}
	if err != nil {
		folder = cwd
	}
	if top := gitflow.MainToplevel(folder); top != "" {
		return top
	}
	return folder
}

// head entspricht autopilot.head.
func head(path string) string {
	if path == "" {
		return ""
	}
	return gitflow.Head(path)
}

// same entspricht autopilot.same.
func same(left, right string) bool {
	return left != "" && right != "" &&
		(strings.HasPrefix(left, right) || strings.HasPrefix(right, left))
}

// Helpers für Werte.

func intValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, false
		}
		return number, true
	}
	return 0, false
}

func truthy(value any) bool {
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

func arrayOf(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

func objectOf(value any) *pyjson.Object {
	object, _ := value.(*pyjson.Object)
	return object
}

func valueOf(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

func textOf(value any) string {
	if !truthy(value) {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return pyjson.Float(typed)
	case bool:
		if typed {
			return "True"
		}
		return "False"
	}
	return fmt.Sprint(value)
}

// listRepr entspricht `str(liste)` mit einfachen Anführungszeichen.
func listRepr(items []string) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, pyjson.Repr(item))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// sortedIDs entspricht `sorted(ids, key=number)`.
func sortedIDs(ids []string) []string {
	sorted := append([]string{}, ids...)
	sort.SliceStable(sorted, func(left, right int) bool {
		return ticketNumber(sorted[left]) < ticketNumber(sorted[right])
	})
	return sorted
}

// ticketNumber entspricht `int(tid.rsplit("-", 1)[-1])`, 0 bei Fehler.
func ticketNumber(ticketID string) int64 {
	index := strings.LastIndex(ticketID, "-")
	if index < 0 {
		return 0
	}
	value, err := strconv.ParseInt(ticketID[index+1:], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// errNotFound wird von Fehlerpfaden benutzt, die Python mit FabError meldet.
var errNotFound = errors.New("nicht gefunden")
