// Alarme aus Pipeline-, Autopilot- und Wächterzustand, wie fablib.alarm.
package index

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// Alarm-Kennzahlen wie fablib.alarm bzw. fablib.autopilot.
const (
	alarmAckKey    = "alarm_ack"
	alarmAckLimit  = 100
	tickAlarmMS    = 5 * 60 * 1000
	autopilotKey   = "autopilot"
	skipKey        = "autopilot_skip"
	skipAlarmRound = 3
)

var (
	ticketRE   = regexp.MustCompile(`T-\d+`)
	alarmOrder = map[string]int{"main": 0, "pause": 1, "skip": 2, "orchestrator": 3, "tick": 4}
)

// MetaObject liest einen JSON-Wert aus meta; fehlt er oder ist er kaputt,
// kommt ein leeres Objekt.
func MetaObject(db *store.DB, key string) (*pyjson.Object, error) {
	raw, ok, err := db.MetaValue(key)
	if err != nil {
		return nil, err
	}
	if !ok || raw == "" {
		return pyjson.New(), nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return pyjson.New(), nil
	}
	if object := asObject(parsed); object != nil {
		return object, nil
	}
	return pyjson.New(), nil
}

// AutopilotState entspricht autopilot.read_state.
func AutopilotState(db *store.DB) (*pyjson.Object, error) {
	return MetaObject(db, autopilotKey)
}

// Alarms liefert die aktiven Alarme wie alarm.status.
func Alarms(db *store.DB, now int64) (pyjson.Array, error) {
	acked, err := ackedIDs(db)
	if err != nil {
		return nil, err
	}
	derived, err := deriveAlarms(db, now)
	if err != nil {
		return nil, err
	}
	active := pyjson.Array{}
	for _, value := range derived {
		alarm := asObject(value)
		if acked[pyStr(field(alarm, "id"))] {
			continue
		}
		active = append(active, alarm)
	}
	hasMain := false
	for _, value := range active {
		if pyStr(field(asObject(value), "kind")) == "main" {
			hasMain = true
		}
	}
	if hasMain {
		filtered := pyjson.Array{}
		for _, value := range active {
			if pyStr(field(asObject(value), "kind")) != "pause" {
				filtered = append(filtered, value)
			}
		}
		active = filtered
	}
	return active, nil
}

// AlarmStatus entspricht alarm.status: active, count, alarms.
func AlarmStatus(db *store.DB, now int64) (*pyjson.Object, error) {
	alarms, err := Alarms(db, now)
	if err != nil {
		return nil, err
	}
	return pyjson.New().
		Set("active", len(alarms) > 0).
		Set("count", len(alarms)).
		Set("alarms", alarms), nil
}

// AckAlarms entspricht alarm.ack: alle aktuell abgeleiteten Alarme
// quittieren und ihre IDs in Reihenfolge liefern. Der Meta-Schlüssel
// `alarm_ack` ist kein Revisionsschlüssel; das Lesemodell schreibt der
// Aufrufer.
func AckAlarms(db *store.DB, tx *store.Tx) (pyjson.Array, error) {
	now, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	derived, err := deriveAlarms(db, now)
	if err != nil {
		return nil, err
	}
	ids := pyjson.Array{}
	for _, value := range derived {
		ids = append(ids, pyStr(field(asObject(value), "id")))
	}
	if len(ids) == 0 {
		return ids, nil
	}
	existing, err := ackedList(db)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, value := range ids {
		wanted[pyStr(value)] = true
	}
	merged := []string{}
	seen := map[string]bool{}
	for _, item := range existing {
		if wanted[item] || seen[item] {
			continue
		}
		seen[item] = true
		merged = append(merged, item)
	}
	for _, value := range ids {
		item := pyStr(value)
		if seen[item] {
			continue
		}
		seen[item] = true
		merged = append(merged, item)
	}
	if len(merged) > alarmAckLimit {
		merged = merged[len(merged)-alarmAckLimit:]
	}
	mergedArray := make(pyjson.Array, 0, len(merged))
	for _, item := range merged {
		mergedArray = append(mergedArray, item)
	}
	encoded, err := pyjson.MarshalCompact(mergedArray)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		alarmAckKey, string(encoded)); err != nil {
		return nil, err
	}
	return ids, nil
}

// ackedList entspricht alarm._acked_ids samt Reihenfolge.
func ackedList(db *store.DB) ([]string, error) {
	out := []string{}
	raw, ok, err := db.MetaValue(alarmAckKey)
	if err != nil {
		return out, err
	}
	if !ok || raw == "" {
		return out, nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return out, nil
	}
	if array, ok := parsed.(pyjson.Array); ok {
		for _, item := range array {
			out = append(out, pyStr(item))
		}
	}
	return out, nil
}

func ackedIDs(db *store.DB) (map[string]bool, error) {
	out := map[string]bool{}
	raw, ok, err := db.MetaValue(alarmAckKey)
	if err != nil {
		return nil, err
	}
	if !ok || raw == "" {
		return out, nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return out, nil
	}
	if array := asArray(parsed); array != nil {
		for _, item := range array {
			out[pyStr(item)] = true
		}
	}
	return out, nil
}

func deriveAlarms(db *store.DB, now int64) (pyjson.Array, error) {
	state, err := AutopilotState(db)
	if err != nil {
		return nil, err
	}
	paused := pyStr(field(state, "state")) == "paused"
	pauseReason := ""
	if paused {
		pauseReason = strOrEmpty(field(state, "reason"))
	}
	alarms := pyjson.Array{}

	// Letzter main-Lauf; nur ein roter main erzeugt einen Alarm.
	runs, err := db.PipelineRunList(nil)
	if err != nil {
		return nil, err
	}
	var lastMain *store.Run
	for index := range runs {
		if runs[index].Trigger == "main" {
			lastMain = &runs[index]
		}
	}
	if lastMain != nil && lastMain.State == "fail" {
		alarm, err := mainAlarm(db, lastMain, paused, pauseReason)
		if err != nil {
			return nil, err
		}
		alarms = append(alarms, alarm)
	}
	if paused {
		alarms = append(alarms, pauseAlarm(state))
	}
	if skip := skipAlarm(db); skip != nil {
		alarms = append(alarms, skip)
	}
	orchestrator, err := orchestratorAlarms(db)
	if err != nil {
		return nil, err
	}
	alarms = append(alarms, orchestrator...)
	tick, err := tickAlarm(db, now)
	if err != nil {
		return nil, err
	}
	if tick != nil {
		alarms = append(alarms, tick)
	}
	sort.SliceStable(alarms, func(left, right int) bool {
		leftKind := pyStr(field(asObject(alarms[left]), "kind"))
		rightKind := pyStr(field(asObject(alarms[right]), "kind"))
		return alarmOrder[leftKind] < alarmOrder[rightKind]
	})
	return alarms, nil
}

func mainAlarm(db *store.DB, run *store.Run, paused bool, pauseReason string) (*pyjson.Object, error) {
	steps, err := db.PipelineSteps(run.ID)
	if err != nil {
		return nil, err
	}
	step := ""
	for _, item := range steps {
		if item.State.Valid && item.State.String == "fail" {
			if item.Name.Valid {
				step = item.Name.String
			}
			break
		}
	}
	ticket := ticketOf(run)
	reverted := wasReverted(run)
	at := int64(0)
	if run.StartedAt.Valid {
		at = run.StartedAt.Int64
	}
	text := "main rot seit " + clockText(at)
	if reverted {
		if ticket != "" {
			text += " – " + ticket + " zurückgenommen"
		} else {
			text += " – Merge zurückgenommen"
		}
	} else if ticket != "" {
		text += " – " + ticket
	}
	if step != "" {
		text += " – Schritt " + step + " fehlgeschlagen"
	}
	if paused && pauseReason != "" {
		text += " – Grund: " + pauseReason
	}
	actions := pyjson.Array{"run"}
	if ticket != "" {
		actions = append(actions, "ticket")
	}
	if paused {
		actions = append(actions, "resume")
	}
	actions = append(actions, "ack")
	reason := ""
	if paused {
		reason = pauseReason
	}
	return pyjson.New().
		Set("id", fmt.Sprintf("main:%d", run.ID)).
		Set("kind", "main").
		Set("at", at).
		Set("since", at).
		Set("ticket", ticket).
		Set("run", run.ID).
		Set("step", step).
		Set("reverted", reverted).
		Set("paused", paused).
		Set("reason", reason).
		Set("text", text).
		Set("actions", actions), nil
}

func pauseAlarm(state *pyjson.Object) *pyjson.Object {
	since := intOr0(field(state, "paused_since"))
	if since == 0 {
		since = intOr0(field(state, "updated_at"))
	}
	reason := strOrEmpty(field(state, "reason"))
	text := "Autopilot pausiert seit " + clockText(since)
	if reason != "" {
		text += " – " + reason
	}
	return pyjson.New().
		Set("id", fmt.Sprintf("pause:%d", since)).
		Set("kind", "pause").
		Set("at", since).
		Set("since", since).
		Set("ticket", "").
		Set("run", nil).
		Set("step", "").
		Set("reverted", false).
		Set("paused", true).
		Set("reason", reason).
		Set("text", text).
		Set("actions", pyjson.Array{"resume", "ack"})
}

// skipState entspricht autopilot.skip_state.
type skip struct {
	Count  int64
	Paths  []string
	Since  int64
	Repo   string
	Notifi bool
}

func readSkip(db *store.DB) (skip, error) {
	state := skip{}
	raw, ok, err := db.MetaValue(skipKey)
	if err != nil {
		return state, err
	}
	if !ok || raw == "" {
		return state, nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return state, nil
	}
	data := asObject(parsed)
	if data == nil {
		return state, nil
	}
	state.Count = intOr0(field(data, "count"))
	if paths, ok := field(data, "paths").(pyjson.Array); ok {
		for _, item := range paths {
			if text, ok := item.(string); ok {
				state.Paths = append(state.Paths, text)
			}
		}
	}
	state.Since = intOr0(field(data, "since"))
	state.Repo = strOrEmpty(field(data, "repo"))
	state.Notifi = truthy(field(data, "notified"))
	return state, nil
}

func skipAlarm(db *store.DB) *pyjson.Object {
	state, err := readSkip(db)
	if err != nil || state.Count < skipAlarmRound {
		return nil
	}
	text := fmt.Sprintf("Autopilot: main seit %s nicht sauber – %s (%d Runden übersprungen)",
		clockText(state.Since), strings.Join(state.Paths, ", "), state.Count)
	return pyjson.New().
		Set("id", fmt.Sprintf("skip:%d", state.Since)).
		Set("kind", "skip").
		Set("at", state.Since).
		Set("since", state.Since).
		Set("ticket", "").
		Set("run", nil).
		Set("step", "").
		Set("reverted", false).
		Set("paused", false).
		Set("reason", "main nicht sauber").
		Set("text", text).
		Set("actions", pyjson.Array{"ack"})
}

func orchestratorAlarms(db *store.DB) (pyjson.Array, error) {
	alarms := pyjson.Array{}
	raw, ok, err := db.ConfigValue(rosterConfigKey)
	if err != nil {
		return nil, err
	}
	if !ok || raw == "" {
		return alarms, nil
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("Roster in heddle.db ist kein gültiges JSON: %w", err)
	}
	rosterObject := asObject(parsed)
	if rosterObject == nil {
		return nil, fmt.Errorf("Roster in heddle.db ist kein JSON-Objekt")
	}
	if migratesOnLoad(rosterObject) {
		data, err := roster.Load(db)
		if err != nil {
			return nil, err
		}
		normalized, err := pyjson.Parse(roster.Dump(roster.ObjectValue(data.Root())))
		if err != nil {
			return nil, err
		}
		rosterObject = asObject(normalized)
	}
	for _, value := range asArray(field(rosterObject, "teams")) {
		team := asObject(value)
		if team == nil || !truthy(field(team, "name")) {
			continue
		}
		name := strOrEmpty(field(team, "name"))
		state, err := MetaObject(db, "orchestrator_start:"+name)
		if err != nil {
			return nil, err
		}
		if !truthy(field(state, "at")) {
			continue
		}
		status := pyStr(field(state, "state"))
		if status != "pending" && status != "failed" {
			continue
		}
		if status != "failed" {
			continue
		}
		at := intOr0(field(state, "failed_at"))
		if at == 0 {
			at = intOr0(field(state, "at"))
		}
		attempt := intOr0(field(state, "attempt"))
		if attempt == 0 {
			attempt = 1
		}
		text := fmt.Sprintf("Orchestrator %s: Start ohne Antwort nach %d Versuchen – Terminal prüfen",
			name, attempt)
		alarms = append(alarms, pyjson.New().
			Set("id", fmt.Sprintf("orchestrator:%s:%d", name, at)).
			Set("kind", "orchestrator").
			Set("at", at).
			Set("since", at).
			Set("ticket", "").
			Set("run", nil).
			Set("step", "").
			Set("reverted", false).
			Set("paused", false).
			Set("reason", "Start ohne Antwort").
			Set("text", text).
			Set("actions", pyjson.Array{"ack"}))
	}
	return alarms, nil
}

func tickAlarm(db *store.DB, now int64) (*pyjson.Object, error) {
	lastRaw, hasLast, err := db.MetaValue("last_tick")
	if err != nil {
		return nil, err
	}
	last := int64(0)
	haveLast := false
	if hasLast {
		if value, ok := toInt(strings.TrimSpace(lastRaw)); ok {
			last = value
			haveLast = true
		}
	}
	_, disabled, err := db.MetaValue("tick_off")
	if err != nil {
		return nil, err
	}
	if !haveLast || disabled {
		return nil, nil
	}
	age := now - last
	if age < 0 {
		age = 0
	}
	if age <= tickAlarmMS {
		return nil, nil
	}
	text := fmt.Sprintf("heddle tick seit %s nicht gelaufen – Stillstands-Wächter prüfen",
		ageText(last, now))
	return pyjson.New().
		Set("id", fmt.Sprintf("tick:%d", last)).
		Set("kind", "tick").
		Set("at", last+tickAlarmMS).
		Set("since", last).
		Set("ticket", "").
		Set("run", nil).
		Set("step", "").
		Set("reverted", false).
		Set("paused", false).
		Set("reason", "").
		Set("text", text).
		Set("actions", pyjson.Array{"ack"}), nil
}

func clockText(at int64) string {
	return time.UnixMilli(at).In(time.Local).Format("15:04")
}

func ageText(since, now int64) string {
	minutes := (now - since) / 60_000
	if minutes < 0 {
		minutes = 0
	}
	if minutes < 1 {
		return "gerade eben"
	}
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%d h", hours)
	}
	return fmt.Sprintf("%d Tagen", hours/24)
}

func ticketOf(run *store.Run) string {
	ticket := ""
	if run.Ticket.Valid {
		ticket = strings.TrimSpace(run.Ticket.String)
	}
	if ticket != "" {
		return ticket
	}
	head := ""
	if run.Head.Valid {
		head = strings.TrimSpace(run.Head.String)
	}
	if head == "" {
		return ""
	}
	repo := ""
	if run.Repo.Valid {
		repo = run.Repo.String
	}
	subject := strings.TrimSpace(gitText(repo, "log", "-1", "--format=%s", head))
	if match := ticketRE.FindString(subject); match != "" {
		return match
	}
	return ""
}

func wasReverted(run *store.Run) bool {
	head := ""
	if run.Head.Valid {
		head = strings.TrimSpace(run.Head.String)
	}
	if head == "" {
		return false
	}
	repo := ""
	if run.Repo.Valid {
		repo = run.Repo.String
	}
	body := gitText(repo, "log", "-n", "50", "--format=%B")
	return strings.Contains(body, "This reverts commit "+head)
}

func gitText(repo string, args ...string) string {
	if repo == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := proc.CommandContext(ctx, "git", args...)
	command.Dir = repo
	output, err := command.Output()
	if err != nil {
		return ""
	}
	return string(output)
}
