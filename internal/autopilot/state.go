// Autopilot: nimmt Tickets ab und hält den Betrieb ohne Menschen am Laufen.
// Status, Log und Pausemarke liegen in der Datenbank; Skip-Zustand und die
// Laufzeitgedächtnisse dieser Schleife liegen im Prozess.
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
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/ops"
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

// errorMarkers sind die Zeilenmerkmale, an denen firstErrors Fehler erkennt.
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

// now liefert die aktuelle Zeit aus der Store-Uhr, bei Fehler die Nullzeit.
func now() time.Time {
	milliseconds, err := clock.NowMS()
	if err != nil {
		return time.UnixMilli(0)
	}
	return time.UnixMilli(milliseconds)
}

// epoch liefert die aktuelle Zeit als Sekunden seit der Unix-Epoche.
func epoch() float64 {
	milliseconds, err := clock.NowMS()
	if err != nil {
		return 0
	}
	return float64(milliseconds) / 1000
}

// ParseUntil wandelt die Endangabe in einen Zeitpunkt um.
func ParseUntil(value string) (*time.Time, error) { return ops.ParseUntil(value) }

// opsEndText formatiert die Endzeit für Status und Log.
func opsEndText(end *time.Time) string { return ops.EndText(end) }

// WriteState schreibt Zustand, Grund und Endtext; action nil lässt den letzten
// Eintrag stehen.
func WriteState(db *store.DB, state, reason, end string, action *string) error {
	return ops.WriteState(db, state, reason, end, action)
}

// ReadState liest den gespeicherten Autopilot-Zustand.
func ReadState(db *store.DB) *jsonv.Object { return ops.ReadState(db) }

// Log schreibt eine Zeile ins Autopilotlog und merkt sie als letzte Aktion.
func Log(db *store.DB, message string) (string, error) {
	line, err := ops.LogLine(db, message)
	if err != nil {
		return "", err
	}
	lastAction = line
	return line, nil
}

// Paused meldet, ob der Autopilot pausiert ist.
func Paused(db *store.DB) bool { return ops.Paused(db) }

// Pause setzt die Pausemarke mit Grund.
func Pause(db *store.DB, reason string) error { return ops.SetPause(db, reason) }

// ClearPause entfernt die Pausemarke.
func ClearPause(db *store.DB) error { return ops.ClearPause(db) }

// skipState ist der Zustand übersprungener Runden.
type skipState struct {
	count    int64
	paths    []string
	since    int64
	notified bool
	repo     string
}

// readSkip liest den Skip-Zustand aus der Datenbank; fehlende oder kaputte
// Einträge ergeben den Nullzustand.
func readSkip(db *store.DB) (skipState, error) {
	raw, found, err := db.MetaValue(skipMetaKey)
	if err != nil {
		return skipState{}, err
	}
	state := skipState{}
	if !found || raw == "" {
		return state, nil
	}
	parsed, err := jsonv.Parse([]byte(raw))
	if err != nil {
		return state, nil
	}
	object, ok := parsed.(*jsonv.Object)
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
		state.notified = isTruthy(value)
	}
	if value, ok := object.Get("repo"); ok {
		if text, ok := value.(string); ok {
			state.repo = text
		}
	}
	return state, nil
}

// saveSkip schreibt den Skip-Zustand als JSON in die Datenbank.
func saveSkip(db *store.DB, state skipState) error {
	paths := jsonv.Array{}
	for _, path := range state.paths {
		paths = append(paths, path)
	}
	object := jsonv.New().
		Set("count", state.count).
		Set("paths", paths).
		Set("since", state.since).
		Set("notified", state.notified).
		Set("repo", state.repo)
	encoded, err := jsonv.MarshalCompact(object)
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

// clearSkip verwirft den Skip-Zustand und baut nach genug Runden den Index neu.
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

// recordSkip zählt eine übersprungene Runde, weckt ab der Alarmgrenze den
// Orchestrator und protokolliert den Vorgang.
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
			"Alarm: main nicht sauber, Orchestrator geweckt: %s", joinText(paths))); err != nil {
			return err
		}
		wakeOrchestrator(db, text)
	} else if err := saveSkip(db, state); err != nil {
		return err
	}
	_, err = Log(db, fmt.Sprintf("main nicht sauber, Abnahme übersprungen (%d): %s",
		count, joinText(paths)))
	return err
}

// RefreshSkip verwirft den Skip-Zustand, sobald main wieder sauber ist.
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

// wakeOrchestrator weckt den Orchestrator über den Roster; Fehler landen im Log.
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

// rebuildIndex baut den Konfigurationsindex neu; Fehler bleiben im Log.
func rebuildIndex(db *store.DB) {
	err := db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		_, _ = Log(db, "Index nach main-Prüfung fehlgeschlagen: "+err.Error())
	}
}

// EnsureCleanMain prüft main auf uncommittete Änderungen, committet reine
// Konfigurationspfade und überspringt sonst die Abnahme mit Alarm.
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
		if _, err := Log(db, "Konfiguration committet: "+joinText(dirty)); err != nil {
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
		state.count, joinText(paths))); err != nil {
		return false, err
	}
	return false, nil
}

// BeginRound beginnt eine Runde und leert die gesammelten Pfade.
func BeginRound() {
	roundActive = true
	roundPaths = nil
	roundRepo = ""
}

// EndRound schließt die Runde, verbucht gesammelte Pfade und liefert den
// Skip-Zähler.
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

// repoRoot liefert die Haupt-Checkout-Wurzel zum Pfad oder den Pfad selbst.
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

// head liefert den HEAD-Commit des Pfads, leer bei fehlendem Pfad.
func head(path string) string {
	if path == "" {
		return ""
	}
	return gitflow.Head(path)
}

// same meldet, ob ein Hash den anderen als Präfix hat.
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

func isTruthy(value any) bool {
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
	case jsonv.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *jsonv.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

func arrayOf(value any) []any {
	switch typed := value.(type) {
	case jsonv.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

func objectOf(value any) *jsonv.Object {
	object, _ := value.(*jsonv.Object)
	return object
}

func valueOf(object *jsonv.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

func textOf(value any) string {
	if !isTruthy(value) {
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
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	}
	return fmt.Sprint(value)
}

// joinText verbindet die Einträge mit Komma und Leerzeichen.
func joinText(items []string) string {
	return strings.Join(items, ", ")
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

// sortedIDs sortiert Ticket-IDs nach ihrer Nummer.
func sortedIDs(ids []string) []string {
	sorted := append([]string{}, ids...)
	sort.SliceStable(sorted, func(left, right int) bool {
		return ticketNumber(sorted[left]) < ticketNumber(sorted[right])
	})
	return sorted
}

// ticketNumber liefert die Zahl hinter dem letzten Bindestrich, 0 bei Fehler.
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

// errNotFound meldet, dass ein Eintrag fehlt.
var errNotFound = errors.New("nicht gefunden")
