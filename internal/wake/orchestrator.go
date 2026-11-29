// Neustartregeln des Team-Orchestrators – wie fablib/orchestrator.py.
package wake

import (
	"database/sql"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

const (
	defaultDispatches  = 5
	defaultIdleMinutes = 30
	minute             = 60 * 1000
	startGraceMinutes  = 5
	sleepGapMinutes    = 10
)

var startedTexts = []string{"gestartet", "neu gestartet"}
var failedDispatchTexts = []string{"Start fehlgeschlagen", "automatisch nicht gestartet"}

// policy entspricht orchestrator.policy: (dispatches, idle_minutes).
func policy(team Team) (int, int, error) {
	return team.Dispatches, team.IdleMinutes, nil
}

// numberOr entspricht orchestrator._number.
func numberOr(value pyjson.Value, fallback, maximum int) int {
	var text string
	switch value.Kind {
	case pyjson.NumberKind, pyjson.StringKind:
		text = strings.TrimSpace(value.Text)
	default:
		return fallback
	}
	number, err := strconv.Atoi(text)
	if err != nil {
		return fallback
	}
	if number < 0 {
		number = 0
	}
	if number > maximum {
		number = maximum
	}
	return number
}

func startKey(team string) string     { return "orchestrator_start:" + team }
func idleResetKey(team string) string { return "orchestrator_idle_reset:" + team }

// metaGet entspricht store.meta_get.
func metaGet(db *store.DB, key string) (string, bool, error) {
	return db.MetaValue(key)
}

// metaSet entspricht store.meta_set innerhalb der laufenden Transaktion.
func metaSet(tx *store.Tx, key, value string) error {
	_, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

// StartState entspricht orchestrator.start_state.
func StartState(db *store.DB, team Team) (pyjson.Value, error) {
	return startState(db, team)
}

// startState entspricht orchestrator.start_state.
func startState(db *store.DB, team Team) (pyjson.Value, error) {
	raw, found, err := metaGet(db, startKey(team.Name))
	if err != nil {
		return pyjson.Nil(), err
	}
	if !found || raw == "" {
		return pyjson.Nil(), nil
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil || !value.IsObject() {
		return pyjson.Nil(), nil
	}
	if !value.Obj.GetOr("at").Truthy() {
		return pyjson.Nil(), nil
	}
	state := value.Obj.GetOr("state")
	if state.Kind != pyjson.StringKind ||
		(state.Text != "pending" && state.Text != "failed") {
		return pyjson.Nil(), nil
	}
	return value, nil
}

// stateNumber liest eine Zahl aus dem Startzustand.
func stateNumber(state pyjson.Value, key string, fallback int64) (int64, error) {
	if !state.IsObject() {
		return fallback, nil
	}
	value := state.Obj.GetOr(key)
	if value.Kind != pyjson.NumberKind {
		return fallback, nil
	}
	number, err := strconv.ParseInt(value.Text, 10, 64)
	if err != nil {
		return fallback, nil
	}
	return number, nil
}

// stateText liest ein Textfeld des Startzustands.
func stateText(state pyjson.Value, key string) (string, error) {
	if !state.IsObject() {
		return "", nil
	}
	return strOr(state.Obj.GetOr(key))
}

// markStart entspricht orchestrator.mark_start.
func markStart(db *store.DB, tx *store.Tx, team Team, reason string, attempt int, terminal string) (pyjson.Value, error) {
	at, err := nowMS()
	if err != nil {
		return pyjson.Nil(), err
	}
	state := pyjson.Fields(
		"at", pyjson.Integer(int(at)),
		"attempt", pyjson.Integer(attempt),
		"state", pyjson.String("pending"),
		"reason", pyjson.String(reason),
		"terminal", pyjson.String(terminal),
	)
	if err := writeState(tx, team, state); err != nil {
		return pyjson.Nil(), err
	}
	return state, nil
}

// writeState schreibt den Startzustand als kompaktes JSON.
func writeState(tx *store.Tx, team Team, state pyjson.Value) error {
	encoded, err := pyjson.MarshalCompact(state)
	if err != nil {
		return err
	}
	return metaSet(tx, startKey(team.Name), string(encoded))
}

// RenewStart entspricht orchestrator.renew_start.
func RenewStart(db *store.DB, tx *store.Tx, team Team, now *int64) (pyjson.Value, error) {
	state, err := startState(db, team)
	if err != nil || !state.IsObject() || state.Obj.GetOr("state").Text != "pending" {
		return state, err
	}
	at := int64(0)
	if now != nil {
		at = *now
	} else {
		at, err = nowMS()
		if err != nil {
			return pyjson.Nil(), err
		}
	}
	state.Obj.Set("at", pyjson.Integer(int(at)))
	if err := writeState(tx, team, state); err != nil {
		return pyjson.Nil(), err
	}
	return state, nil
}

// MarkStartFailed entspricht orchestrator.mark_start_failed.
func MarkStartFailed(db *store.DB, tx *store.Tx, team Team) (pyjson.Value, error) {
	state, err := startState(db, team)
	if err != nil {
		return pyjson.Nil(), err
	}
	now, err := nowMS()
	if err != nil {
		return pyjson.Nil(), err
	}
	at, err := stateNumber(state, "at", now)
	if err != nil {
		return pyjson.Nil(), err
	}
	if at == 0 {
		at = now
	}
	attempt, err := stateNumber(state, "attempt", 1)
	if err != nil {
		return pyjson.Nil(), err
	}
	if attempt == 0 {
		attempt = 1
	}
	reason, err := stateText(state, "reason")
	if err != nil {
		return pyjson.Nil(), err
	}
	terminal, err := stateText(state, "terminal")
	if err != nil {
		return pyjson.Nil(), err
	}
	data := pyjson.Fields(
		"at", pyjson.Integer(int(at)),
		"attempt", pyjson.Integer(int(attempt)),
		"state", pyjson.String("failed"),
		"reason", pyjson.String(reason),
		"terminal", pyjson.String(terminal),
		"failed_at", pyjson.Integer(int(now)),
	)
	if err := writeState(tx, team, data); err != nil {
		return pyjson.Nil(), err
	}
	return data, nil
}

// ClearStart entspricht orchestrator.clear_start (leerer Zustand).
func ClearStart(db *store.DB, tx *store.Tx, team Team) error {
	return metaSet(tx, startKey(team.Name), "")
}

// clearStart ist der paketinterne Name.
func clearStart(db *store.DB, tx *store.Tx, team Team) error {
	return ClearStart(db, tx, team)
}

// startDone entspricht orchestrator._start_done.
func startDone(db *store.DB, row pyjson.Value, terminal string) (bool, error) {
	if terminal == "" {
		return false, nil
	}
	if row.IsObject() && row.Obj.GetOr("address").Kind == pyjson.StringKind &&
		row.Obj.GetOr("address").Text == terminal {
		word, ok, err := Status(row)
		return ok && word == "done", err
	}
	data, err := hc.Get(terminal)
	if err != nil {
		return false, nil
	}
	word, ok, err := Status(data)
	return ok && word == "done", err
}

// StartAction entspricht orchestrator.start_action.
func StartAction(db *store.DB, data *roster.Data, team Team, row pyjson.Value, state pyjson.Value, now *int64) (string, error) {
	if !state.IsObject() {
		return "answered", nil
	}
	rows, err := db.EventRows()
	if err != nil {
		return "", err
	}
	activity, err := activityMS(db, data, team.Name, rows)
	if err != nil {
		return "", err
	}
	at, err := stateNumber(state, "at", 0)
	if err != nil {
		return "", err
	}
	answered := activity >= at
	if !answered {
		word, ok, err := Status(row)
		if err != nil {
			return "", err
		}
		answered = ok && (word == "working" || word == "blocked")
	}
	if !answered {
		terminal, err := stateText(state, "terminal")
		if err != nil {
			return "", err
		}
		answered, err = startDone(db, row, terminal)
		if err != nil {
			return "", err
		}
	}
	if answered {
		return "answered", nil
	}
	if state.Obj.GetOr("state").Text == "failed" {
		return "failed", nil
	}
	moment := int64(0)
	if now != nil {
		moment = *now
	} else {
		moment, err = nowMS()
		if err != nil {
			return "", err
		}
	}
	if moment-at < startGraceMinutes*minute {
		return "wait", nil
	}
	attempt, err := stateNumber(state, "attempt", 1)
	if err != nil {
		return "", err
	}
	if attempt <= 1 {
		return "retry", nil
	}
	return "fail", nil
}

// ticketTeams entspricht orchestrator._ticket_teams.
func ticketTeams(db *store.DB, data *roster.Data) (map[string]string, error) {
	teamsByTicket := map[string]string{}
	rows, err := tickets(db)
	if err != nil {
		return nil, err
	}
	for _, ticket := range rows {
		id, err := ticketTextValue(ticket, "id")
		if err != nil {
			return nil, err
		}
		team, ok, err := TeamForTicket(data, ticket)
		if err != nil {
			return nil, err
		}
		if !ok {
			teamsByTicket[id] = ""
			continue
		}
		teamsByTicket[id] = team.Name
	}
	return teamsByTicket, nil
}

// startMarker entspricht orchestrator._start_marker.
func startMarker(rows []store.Event, teamName string) (int, int64) {
	marker := -1
	at := int64(0)
	for position, row := range rows {
		if eventText(row.Kind) != "orchestrator" {
			continue
		}
		target := eventText(row.Target)
		if target != "" && target != teamName {
			continue
		}
		text := eventText(row.Text)
		matches := false
		for _, prefix := range startedTexts {
			if strings.HasPrefix(text, prefix) {
				matches = true
				break
			}
		}
		if matches {
			marker = position
			at = eventAt(row)
		}
	}
	return marker, at
}

// isTeamEvent entspricht orchestrator._is_team_event.
func isTeamEvent(row store.Event, teamName string, owners map[string]string) bool {
	ticket := eventText(row.Ticket)
	if ticket != "" {
		return owners[ticket] == teamName
	}
	if eventText(row.Kind) == "orchestrator" {
		target := eventText(row.Target)
		return target == "" || target == teamName
	}
	return false
}

// DispatchesSinceStart entspricht orchestrator.dispatches_since_start.
func DispatchesSinceStart(db *store.DB, data *roster.Data, team Team, rows []store.Event) (int, error) {
	if rows == nil {
		var err error
		rows, err = db.EventRows()
		if err != nil {
			return 0, err
		}
	}
	marker, _ := startMarker(rows, team.Name)
	owners, err := ticketTeams(db, data)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, row := range rows[marker+1:] {
		if eventText(row.Kind) != "dispatch" {
			continue
		}
		if strings.ToLower(eventText(row.Actor)) != "orchestrator" {
			continue
		}
		text := eventText(row.Text)
		failed := false
		for _, prefix := range failedDispatchTexts {
			if strings.HasPrefix(text, prefix) {
				failed = true
				break
			}
		}
		if failed {
			continue
		}
		if !isTeamEvent(row, team.Name, owners) {
			continue
		}
		total++
	}
	return total, nil
}

// restartDue entspricht orchestrator.restart_due.
func restartDue(db *store.DB, data *roster.Data, team Team) (bool, string) {
	dispatches, _, _ := policy(team)
	if dispatches <= 0 {
		return false, ""
	}
	count, err := DispatchesSinceStart(db, data, team, nil)
	if err != nil {
		return false, ""
	}
	if count < dispatches {
		return false, ""
	}
	return true, "Zähler: " + strconv.Itoa(count) + " Dispatches seit dem letzten Start"
}

// activityMS entspricht orchestrator._activity_ms.
func activityMS(db *store.DB, data *roster.Data, teamName string, rows []store.Event) (int64, error) {
	if rows == nil {
		var err error
		rows, err = db.EventRows()
		if err != nil {
			return 0, err
		}
	}
	owners, err := ticketTeams(db, data)
	if err != nil {
		return 0, err
	}
	last := int64(0)
	for _, row := range rows {
		if strings.ToLower(eventText(row.Actor)) != "orchestrator" {
			continue
		}
		if !isTeamEvent(row, teamName, owners) {
			continue
		}
		if at := eventAt(row); at > last {
			last = at
		}
	}
	return last, nil
}

// terminalActivity entspricht orchestrator._terminal_activity.
func terminalActivity(row pyjson.Value) int64 {
	if !row.IsObject() {
		return 0
	}
	address := row.Obj.GetOr("address")
	if !address.Truthy() || address.Kind != pyjson.StringKind {
		return 0
	}
	data, err := hc.Get(address.Text)
	if err != nil {
		return 0
	}
	for _, key := range []string{"status_ms", "created_ms"} {
		if !data.IsObject() {
			return 0
		}
		value := data.Obj.GetOr(key)
		if value.Kind != pyjson.NumberKind {
			continue
		}
		number, err := strconv.ParseInt(value.Text, 10, 64)
		if err != nil || number <= 0 {
			continue
		}
		return number
	}
	return 0
}

// SleepGap entspricht orchestrator.sleep_gap.
func SleepGap(db *store.DB, now *int64) (bool, error) {
	raw, found, err := db.MetaValue("last_tick")
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	last, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return false, nil
	}
	moment := int64(0)
	if now != nil {
		moment = *now
	} else {
		moment, err = nowMS()
		if err != nil {
			return false, err
		}
	}
	return moment-last >= sleepGapMinutes*minute, nil
}

// idleResetMS entspricht orchestrator._idle_reset_ms.
func idleResetMS(db *store.DB, teamName string) int64 {
	raw, found, err := db.MetaValue(idleResetKey(teamName))
	if err != nil || !found {
		return 0
	}
	number, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return number
}

// ResetIdle entspricht orchestrator.reset_idle.
func ResetIdle(db *store.DB, tx *store.Tx, team Team, now *int64) (int64, error) {
	moment := int64(0)
	var err error
	if now != nil {
		moment = *now
	} else {
		moment, err = nowMS()
		if err != nil {
			return 0, err
		}
	}
	if err := metaSet(tx, idleResetKey(team.Name), strconv.FormatInt(moment, 10)); err != nil {
		return 0, err
	}
	return moment, nil
}

// IdleDue entspricht orchestrator.idle_due.
func IdleDue(db *store.DB, data *roster.Data, team Team, row pyjson.Value, now *int64) (bool, string, error) {
	_, idle, _ := policy(team)
	if idle <= 0 || !row.Truthy() || Busy(row) {
		return false, "", nil
	}
	moment := int64(0)
	var err error
	if now != nil {
		moment = *now
	} else {
		moment, err = nowMS()
		if err != nil {
			return false, "", err
		}
	}
	rows, err := db.EventRows()
	if err != nil {
		return false, "", err
	}
	activity, err := activityMS(db, data, team.Name, rows)
	if err != nil {
		return false, "", err
	}
	last := activity
	if reset := idleResetMS(db, team.Name); reset > last {
		last = reset
	}
	threshold := int64(idle) * minute
	if last <= 0 || moment-last >= threshold {
		if terminal := terminalActivity(row); terminal > last {
			last = terminal
		}
	}
	if last <= 0 {
		return false, "", nil
	}
	if moment-last < threshold {
		return false, "", nil
	}
	return true, "Leerlauf: " + strconv.Itoa(idle) + " Min. ohne Ausgabe oder heddle-Aufruf", nil
}

// mentionsOrchestrator entspricht orchestrator._mentions_orchestrator.
func mentionsOrchestrator(comment *pyjson.Object) bool {
	raw, _ := comment.Get("mentions")
	for _, item := range arrayOf(raw) {
		if text, ok := item.(string); ok && strings.ToLower(text) == "orchestrator" {
			return true
		}
	}
	value, _ := comment.Get("text")
	text, _ := value.(string)
	runes := []rune(text)
	for index := range runes {
		if runes[index] != '@' {
			continue
		}
		if index > 0 && mentionPrefix(runes[index-1]) {
			continue
		}
		start := index + 1
		end := start
		for end < len(runes) && namePart(runes[end]) {
			end++
		}
		if strings.ToLower(string(runes[start:end])) != "orchestrator" {
			continue
		}
		if end < len(runes) && namePart(runes[end]) {
			continue
		}
		return true
	}
	return false
}

// WaitsOnOrchestrator entspricht orchestrator.waits_on_orchestrator.
func WaitsOnOrchestrator(db *store.DB, ticket *pyjson.Object, rows []store.Event) (bool, error) {
	raw, _ := ticket.Get("waiting")
	for _, item := range arrayOf(raw) {
		if text, ok := item.(string); ok && strings.ToLower(text) == "orchestrator" {
			return true, nil
		}
	}
	comments := arrayOfField(ticket, "comments")
	mentionAt := int64(0)
	foundMention := false
	for index := len(comments) - 1; index >= 0; index-- {
		if !mentionsOrchestrator(comments[index]) {
			continue
		}
		at, _ := comments[index].Get("at")
		mentionAt, _ = intOrZero(at)
		foundMention = true
		break
	}
	if !foundMention {
		return false, nil
	}
	for _, comment := range comments {
		at, _ := comment.Get("at")
		value, _ := intOrZero(at)
		if value < mentionAt {
			continue
		}
		author, _ := comment.Get("author")
		if text, ok := author.(string); ok && strings.ToLower(text) == "orchestrator" {
			return false, nil
		}
	}
	if rows == nil {
		var err error
		rows, err = db.EventRows()
		if err != nil {
			return false, err
		}
	}
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if eventText(row.Ticket) != id {
			continue
		}
		if strings.ToLower(eventText(row.Actor)) != "orchestrator" {
			continue
		}
		if eventAt(row) >= mentionAt {
			return false, nil
		}
	}
	return true, nil
}

// WaitingTickets entspricht orchestrator.waiting_tickets.
func WaitingTickets(db *store.DB, data *roster.Data, teamName string, rows []store.Event) ([]string, error) {
	if rows == nil {
		var err error
		rows, err = db.EventRows()
		if err != nil {
			return nil, err
		}
	}
	waiting := []string{}
	all, err := tickets(db)
	if err != nil {
		return nil, err
	}
	for _, ticket := range all {
		status, _ := ticket.Get("status")
		text, _ := status.(string)
		if text == "done" || text == "dropped" {
			continue
		}
		team, ok, err := TeamForTicket(data, ticket)
		if err != nil {
			return nil, err
		}
		if !ok || team.Name != teamName {
			continue
		}
		waits, err := WaitsOnOrchestrator(db, ticket, rows)
		if err != nil {
			return nil, err
		}
		if waits {
			id, err := ticketTextValue(ticket, "id")
			if err != nil {
				return nil, err
			}
			waiting = append(waiting, id)
		}
	}
	return waiting, nil
}

// Restart entspricht orchestrator.restart: beenden und frisch starten.
func Restart(db *store.DB, tx *store.Tx, data *roster.Data, team Team, reason, actor string, attempt int) (OrchestratorStart, error) {
	started, err := restartCore(db, tx, data, team, reason, actor, attempt)
	if err != nil {
		return OrchestratorStart{}, err
	}
	if err := config.RebuildIndex(db, tx); err != nil {
		return OrchestratorStart{}, err
	}
	return started, nil
}

// RestartDeferred entspricht orchestrator.restart ohne das Lesemodell. Der
// Aufrufer (der Tick) schreibt Index und `meta.rev` wie die Python-CLI erst
// einmal am Ende der Transaktion.
func RestartDeferred(db *store.DB, tx *store.Tx, data *roster.Data, team Team, reason, actor string, attempt int) (OrchestratorStart, error) {
	return restartCore(db, tx, data, team, reason, actor, attempt)
}

// restartCore ist der gemeinsame Teil von Restart und RestartDeferred.
func restartCore(db *store.DB, tx *store.Tx, data *roster.Data, team Team, reason, actor string, attempt int) (OrchestratorStart, error) {
	if team.Name == "" {
		return OrchestratorStart{}, &roster.Error{Msg: "Kein Team im Roster; heddle team add …"}
	}
	live, err := hc.Live()
	if err != nil {
		live = map[string]pyjson.Value{}
	}
	for _, target := range data.OrchestratorTargets(team.Name) {
		if _, ok := live[target]; ok && !hc.Kill(target) {
			return OrchestratorStart{}, &roster.Error{Msg: "Orchestrator " + team.Name +
				" ließ sich nicht beenden (hc kill " + target + ")"}
		}
	}
	started, err := StartOrchestrator(db, tx, data, team.Name)
	if err != nil {
		return OrchestratorStart{}, err
	}
	terminal := ""
	if started.Terminal != nil {
		terminal = *started.Terminal
	}
	if _, err := markStart(db, tx, team, reason, attempt, terminal); err != nil {
		return OrchestratorStart{}, err
	}
	text := "neu gestartet"
	if started.Warning != "" {
		text += " (" + started.Warning + ")"
	}
	if err := db.AppendEvent(tx, "orchestrator", "", actor, team.Name, text, reason); err != nil {
		return OrchestratorStart{}, err
	}
	return started, nil
}

// eventText liest den Text einer Ereignisspalte.
func eventText(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

// eventAt liest den Zeitpunkt einer Ereigniszeile.
func eventAt(row store.Event) int64 {
	if !row.At.Valid {
		return 0
	}
	return row.At.Int64
}
