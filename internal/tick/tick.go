// Stillstands-Wächter `heddle tick` – Regeln 1–6 aus Abschnitt 4 des Vertrags,
// wie fablib/tick.py. Ein Lauf prüft jedes offene Ticket und führt höchstens
// eine Regel aus; jede Aktion schreibt ein `tick`-Ereignis, zugestellte
// Aktionen zusätzlich ein `wake`-Ereignis.
//
// Danach folgen die Team-Orchestratoren und die Workflows (flows.TickTxState);
// alles läuft in derselben Transaktion unter der Store-Sperre, damit Index und
// `meta.rev` wie in der Python-CLI genau einmal fortgeschrieben werden.
package tick

import (
	"errors"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/flows"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/sessions"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

const (
	minute     = 60 * 1000
	maxMinutes = 1440

	// tickAlarmMS entspricht store.TICK_ALARM_MS.
	tickAlarmMS = 5 * 60 * 1000
)

// settingDefaults sind die Schwellen in Minuten ohne Roster-Angabe.
var settingDefaults = map[string]int{
	"doing":   10,
	"mention": 5,
	"review":  5,
	"blocked": 30,
	"retry":   5,
}

var settingKeys = map[string]string{
	"doing":   "tick_doing_minutes",
	"mention": "tick_mention_minutes",
	"review":  "tick_review_minutes",
	"blocked": "tick_blocked_minutes",
	"retry":   "tick_retry_minutes",
}

var ruleNumbers = map[string]int{
	"doing": 1, "mention": 2, "review": 3, "todo": 4, "blocked": 5,
}

var cooldown = map[string]string{
	"doing": "doing", "mention": "mention", "review": "review",
	"todo": "retry", "blocked": "blocked",
}

// delivered sind die Weckergebnisse, die als zugestellt zählen.
var delivered = []string{"geweckt", "gestartet", "an orchestrator"}

// silent sind die Ergebnisse, die nur eine Zeile schreiben.
var silent = []string{"unterdrückt: voll", "unterdrückt: ping-pong"}

// nobody sind Namen ohne eigenes Terminal.
var nobody = []string{"orchestrator", "mensch", "heddle"}

// frozen bleiben unangetastet.
var frozen = []string{"draft", "review", "done", "dropped"}

// Result ist die Ausgabe eines Laufs; Changed sagt, ob etwa zu schreiben
// war, IndexDirty, ob ohne Ticketänderung schon Ereignisse den Index
// schmutzig gemacht haben (Python `_index_dirty`). IDs nennt die geänderten
// Tickets fürs Lesemodell.
type Result struct {
	Lines      []string
	Changed    bool
	IndexDirty bool
	IDs        []string
}

func (r *Result) add(line string) { r.Lines = append(r.Lines, line) }

// settings entspricht tick.settings über den expandierten Roster von
// agents.load: die `tick_*`-Schwellen stehen dort auf oberster Ebene.
func settings(data *roster.Data) map[string]int {
	values := map[string]int{}
	root := pyjson.Nil()
	if data != nil {
		root = pyjson.ObjectValue(data.Root())
	}
	for rule, fallback := range settingDefaults {
		number := fallback
		if root.IsObject() {
			if parsed, ok := pyIntValue(root.Obj.GetOr(settingKeys[rule])); ok {
				number = parsed
			}
		}
		if number < 0 {
			number = 0
		}
		if number > maxMinutes {
			number = maxMinutes
		}
		values[rule] = number
	}
	return values
}

// pyIntValue entspricht `int(str(value).strip())` samt Rückfall bei Fehlern.
func pyIntValue(value pyjson.Value) (int, bool) {
	var text string
	switch value.Kind {
	case pyjson.NumberKind, pyjson.StringKind:
		text = value.Text
	default:
		return 0, false
	}
	number, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0, false
	}
	return number, true
}

// Run entspricht tick.run. Unter der Store-Sperre aufrufen; mit dry werden
// nur lesende Aufrufe benutzt und nichts geschrieben.
func Run(db *store.DB, tx *store.Tx, data *roster.Data, dry bool) (Result, error) {
	result := Result{}
	cfg := settings(data)
	live, order := liveState()
	all, err := loadTickets(db)
	if err != nil {
		return result, err
	}
	byID := map[string]*pyjson.Object{}
	for _, ticket := range all {
		byID[ticketText(ticket, "id")] = ticket
	}
	open, err := loadTickets(db)
	if err != nil {
		return result, err
	}
	open = openOnly(open)
	ended := map[string][]sessions.Item{}
	sessionsChanged := map[string]bool{}
	if report, changed, err := sessions.Report(db, tx, open, live, &result.Lines, dry); err != nil {
		return result, err
	} else {
		ended, sessionsChanged = report, changed
	}
	for _, ticket := range open {
		id := ticketText(ticket, "id")
		changed, err := tickTicket(db, tx, ticket, data, live, cfg, byID, &result,
			dry, ended[id])
		if err != nil {
			if fault(err) {
				result.add(id + ": Fehler: " + err.Error())
				continue
			}
			return result, err
		}
		if sessionsChanged[id] {
			changed = true
		}
		if changed && !dry {
			if err := saveTicket(db, tx, ticket); err != nil {
				return result, err
			}
			result.Changed = true
			result.IDs = append(result.IDs, id)
		}
	}
	endClosedSessions(all, live, order, &result, dry)
	teams, err := wake.Teams(data)
	if err != nil {
		return result, err
	}
	for _, team := range teams {
		changed, err := tickOrchestrator(db, tx, data, team, live, &result, dry)
		if err != nil {
			if fault(err) {
				result.add(team.Name + ": Fehler: " + err.Error())
				continue
			}
			return result, err
		}
		if changed {
			result.Changed = true
		}
	}
	flowNow, err := clock.NowMS()
	if err != nil {
		return result, err
	}
	flowLines, flowDirty, flowIndexDirty, err := flows.TickTxState(db, tx, flowNow, dry)
	if err != nil {
		var flowErr *flows.Error
		if errors.As(err, &flowErr) {
			result.add("flow: Fehler: " + flowErr.Msg)
		} else {
			return result, err
		}
	} else {
		for _, line := range flowLines {
			result.add(line)
			if !dry {
				result.Changed = true
			}
		}
		if !dry {
			result.IDs = append(result.IDs, flowDirty...)
			if flowIndexDirty {
				result.IndexDirty = true
			}
		}
	}
	if !dry {
		now, err := clock.NowMS()
		if err != nil {
			return result, err
		}
		stale, err := alarmStale(db, now)
		if err != nil {
			return result, err
		}
		if stale {
			result.Changed = true
		}
		if err := setLastTick(db, tx); err != nil {
			return result, err
		}
	}
	return result, nil
}

// loadTickets entspricht store.all_tickets: Objekte mit Vorgabewerten.
func loadTickets(db *store.DB) ([]*pyjson.Object, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	out := make([]*pyjson.Object, 0, len(rows))
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		out = append(out, ticket)
	}
	return out, nil
}

// openOnly entspricht `status NOT IN ('done','dropped')` in Ticketreihenfolge.
func openOnly(tickets []*pyjson.Object) []*pyjson.Object {
	out := make([]*pyjson.Object, 0, len(tickets))
	for _, ticket := range tickets {
		status := ticketText(ticket, "status")
		if status == "done" || status == "dropped" {
			continue
		}
		out = append(out, ticket)
	}
	return out
}

// liveState entspricht hc.live samt Einfügereihenfolge (die Python-CLI
// iteriert die Terminals in der Reihenfolge von `hc ls`).
func liveState() (map[string]pyjson.Value, []string) {
	rows, err := hc.Ls(false)
	if err != nil {
		return map[string]pyjson.Value{}, nil
	}
	live := map[string]pyjson.Value{}
	order := []string{}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name := row.Obj.GetOr("name")
		if !name.Truthy() {
			continue
		}
		if row.Obj.GetOr("state").Kind != pyjson.StringKind ||
			row.Obj.GetOr("state").Text != "live" {
			continue
		}
		text, err := name.PyStr()
		if err != nil {
			continue
		}
		if _, seen := live[text]; !seen {
			order = append(order, text)
		}
		live[text] = row
	}
	return live, order
}

// ticketTeam entspricht tick._team (agents.ticket_team) ohne Fehler.
func ticketTeam(data *roster.Data, ticket *pyjson.Object) (wake.Team, bool, error) {
	if data == nil {
		return wake.Team{}, false, nil
	}
	return wake.TeamForTicket(data, ticket)
}

// tickTicket entspricht tick._tick_ticket: ein Ticket, geändert ja/nein.
func tickTicket(db *store.DB, tx *store.Tx, ticket *pyjson.Object, data *roster.Data,
	live map[string]pyjson.Value, cfg map[string]int, byID map[string]*pyjson.Object,
	result *Result, dry bool, ended []sessions.Item) (bool, error) {
	status := ticketText(ticket, "status")
	if contains(frozen, status) || (status != "todo" && status != "doing") {
		return false, nil
	}
	blocked, costChanged, err := costLimit(db, tx, ticket, &result.Lines, dry)
	if err != nil {
		return false, err
	}
	if blocked {
		return costChanged, nil
	}
	now, err := clock.NowMS()
	if err != nil {
		return false, err
	}
	changed := false
	stall := stallOf(ticket)
	team, hasTeam, err := ticketTeam(data, ticket)
	if err != nil {
		return false, err
	}
	teamName := ""
	if hasTeam {
		teamName = team.Name
	}

	blockers, err := openBlockers(ticket, byID)
	if err != nil {
		return false, err
	}
	if len(blockers) > 0 {
		if stall != nil && stallText(stall, "rule") != "blocked" {
			dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
			if err != nil {
				return false, err
			}
			changed = dissolved || changed
			stall = nil
		}
		stalled := []blocker{}
		for _, item := range blockers {
			ok, err := stalledBlocker(item, byID, now, cfg)
			if err != nil {
				return false, err
			}
			if ok {
				stalled = append(stalled, item)
			}
		}
		if len(stalled) == 0 {
			if stall != nil && stallText(stall, "rule") == "blocked" {
				dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
				if err != nil {
					return false, err
				}
				changed = dissolved || changed
			}
			return changed, nil
		}
		agent := assignee(ticket)
		if agent == "" {
			agent = "orchestrator"
		}
		since := stalled[0].stamp
		for _, item := range stalled[1:] {
			if item.stamp < since {
				since = item.stamp
			}
		}
		handled, err := attention(db, tx, ticket, "blocked", agent,
			blockedReason(stalled, now), &result.Lines, dry, 0, &since)
		if err != nil {
			return false, err
		}
		return handled || changed, nil
	}

	if stall != nil && stallText(stall, "rule") == "blocked" {
		dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
		if err != nil {
			return false, err
		}
		changed = dissolved || changed
		stall = nil
	}

	// Beendete Session eines doing-Tickets sofort melden – aber nur ohne
	// Sonderzustand.
	if status == "doing" && !liveSession(ticket, live) &&
		!containsString(waiting(ticket), "mensch") && assignee(ticket) != "mensch" {
		pending := ended
		if len(pending) == 0 && stall == nil {
			pending, err = sessions.Ended(ticket)
			if err != nil {
				return false, err
			}
		}
		if len(pending) > 0 {
			agent := assignee(ticket)
			if agent == "" {
				agent = "orchestrator"
			}
			handled, err := attention(db, tx, ticket, "doing", agent,
				endedReason(pending), &result.Lines, dry, 1, nil)
			if err != nil {
				return false, err
			}
			if dry || len(ended) > 0 || handled {
				return handled || changed || costChanged, nil
			}
		}
	}

	working := workingSession(ticket, live)
	var chosenRule string
	var payload planPayload
	haveChosen := false
	if status == "doing" && !containsString(waiting(ticket), "mensch") && !working {
		who := assignee(ticket)
		if who == "" || who == "mensch" {
			// Ohne Zuständigen weckt Regel 1 nie; die Sofortmeldung an den
			// Orchestrator bleibt stehen, bis das Ticket übernommen wird.
			keep := who == "" && stall != nil && stallText(stall, "rule") == "doing"
			if stall != nil && !keep && !liveSession(ticket, live) {
				dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
				if err != nil {
					return false, err
				}
				changed = dissolved || changed
			}
			return changed, nil
		}
		chosenRule = "doing"
		payload = planPayload{agent: who, activity: lastActivity(ticket, live)}
		haveChosen = true
	}

	if !haveChosen {
		found, ok, err := reviewRequest(ticket, data, teamName, live)
		if err != nil {
			return false, err
		}
		if ok {
			chosenRule = "review"
			payload = found
			haveChosen = true
		}
	}
	if !haveChosen {
		found, ok, err := mentionRequest(ticket, data, teamName, live)
		if err != nil {
			return false, err
		}
		if ok {
			chosenRule = "mention"
			payload = found
			haveChosen = true
		}
	}
	if !haveChosen && status == "todo" && !liveSession(ticket, live) {
		chosenRule = "todo"
		payload = planPayload{agent: "orchestrator"}
		haveChosen = true
	}

	if !haveChosen {
		if stall != nil && !liveSession(ticket, live) {
			dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
			if err != nil {
				return false, err
			}
			changed = dissolved || changed
		}
		return changed, nil
	}

	if stall != nil && stallText(stall, "rule") != chosenRule {
		dissolved, err := dissolve(db, tx, ticket, &result.Lines, dry)
		if err != nil {
			return false, err
		}
		changed = dissolved || changed
		stall = nil
	}

	number := ruleNumbers[chosenRule]
	agent, reason, text, age, err := plan(ticket, chosenRule, payload, now)
	if err != nil {
		return false, err
	}

	if stall != nil && intValue(stall, "last_attempt") != 0 {
		wait := int64(cfg[cooldown[chosenRule]]) * minute
		if now-intValue(stall, "last_attempt") < wait {
			return changed, nil
		}
	}

	if stall != nil && intValue(stall, "attempts") >= 2 {
		reason = reason + "; " + strconv.FormatInt(intValue(stall, "attempts"), 10) +
			" Versuche ohne Erfolg"
		handled, err := attention(db, tx, ticket, chosenRule, agent, reason,
			&result.Lines, dry, 6, nil)
		if err != nil {
			return false, err
		}
		return handled || changed, nil
	}

	if (chosenRule == "doing" || chosenRule == "mention" || chosenRule == "review") &&
		age < int64(cfg[chosenRule])*minute {
		return changed, nil
	}

	if dry {
		blockedText, err := plannedSuppression(db, tx, ticket, chosenRule, agent, data, live, now)
		if err != nil {
			return false, err
		}
		if blockedText != "" {
			result.add(line(ticket, number, chosenRule, blockedText, reason))
		} else {
			result.add(line(ticket, number, chosenRule, "geplant: @"+agent+" wecken", reason))
		}
		return changed, nil
	}

	value, _, _, detail, err := deliver(db, tx, ticket, chosenRule, agent, text, data, live)
	if err != nil {
		return false, err
	}
	if contains(silent, value) {
		result.add(line(ticket, number, chosenRule, value, reason))
		return changed, nil
	}
	if contains(delivered, value) {
		state := stallFor(ticket, chosenRule, agent, now)
		state.Set("attempts", intValue(state, "attempts")+1)
		state.Set("last_attempt", now)
		state.Set("attention", false)
		state.Set("reason", reason)
		state.Set("agent", agent)
		id := ticketText(ticket, "id")
		if err := db.AppendEvent(tx, "tick", id, "tick", agent, value,
			eventReason(number, chosenRule, reason)); err != nil {
			return false, err
		}
		if err := db.AppendEvent(tx, "wake", id, "tick", agent, value, ""); err != nil {
			return false, err
		}
		result.add(line(ticket, number, chosenRule, value+" → @"+agent, reason))
		return true, nil
	}
	if value == wake.StartFailed {
		state := stallFor(ticket, chosenRule, agent, now)
		attempts := intValue(state, "attempts") + 1
		state.Set("attempts", attempts)
		state.Set("last_attempt", now)
		state.Set("reason", reason)
		state.Set("agent", agent)
		if attempts >= 2 {
			state.Set("attention", true)
			failure := detail
			if failure == "" {
				failure = "unbekannt"
			}
			stateReason := reason + "; Start fehlgeschlagen: " + failure
			state.Set("reason", stateReason)
			id := ticketText(ticket, "id")
			if err := db.AppendEvent(tx, "tick", id, "tick", agent, "attention",
				eventReason(6, chosenRule, stateReason)); err != nil {
				return false, err
			}
			result.add(line(ticket, 6, chosenRule, "attention", stateReason))
		} else {
			result.add(line(ticket, number, chosenRule, value, reason))
		}
		return true, nil
	}
	result.add(line(ticket, number, chosenRule, displayValue(value), reason))
	return changed, nil
}

// costLimit entspricht tick._cost_limit: (blockiert, geändert).
func costLimit(db *store.DB, tx *store.Tx, ticket *pyjson.Object,
	lines *[]string, dry bool) (bool, bool, error) {
	raw, _ := ticket.Get("max_cost")
	limit, ok := pyFloat(raw)
	if !ok {
		return false, false, nil
	}
	now, err := clock.NowMS()
	if err != nil {
		return false, false, err
	}
	totalValue, _ := index.Collect(ticket, now).Get("total")
	total, _ := pyFloat(totalValue)
	if total <= limit {
		return false, false, nil
	}
	reason := "Kostenlimit überschritten: " + index.FormatCost(total) + " > " +
		index.FormatCost(limit)
	if dry {
		*lines = append(*lines, line(ticket, 6, "doing", "geplant: attention", reason))
		return true, false, nil
	}
	rawSessions, _ := ticket.Get("sessions")
	for _, value := range arrayOf(rawSessions) {
		session, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		targets := []string{}
		for _, key := range []string{"terminal", "name"} {
			item := objectText(session, key)
			if item != "" && !containsString(targets, item) {
				targets = append(targets, item)
			}
		}
		for _, target := range targets {
			if hc.Kill(target) {
				break
			}
		}
	}
	changed := false
	waitingList := waiting(ticket)
	if !containsString(waitingList, "mensch") {
		waitingList = append(waitingList, "mensch")
		values := make(pyjson.Array, 0, len(waitingList))
		for _, item := range waitingList {
			values = append(values, item)
		}
		ticket.Set("waiting", values)
		changed = true
	}
	agent := assignee(ticket)
	if agent == "" {
		agent = "mensch"
	}
	handled, err := attention(db, tx, ticket, "doing", agent, reason, lines, false, 6, nil)
	if err != nil {
		return true, changed, err
	}
	return true, handled || changed, nil
}

// planPayload trägt, was die gewählte Regel zum Planen braucht.
type planPayload struct {
	agent    string
	activity int64
	at       int64
	author   string
	text     string
}

// plan entspricht tick._plan: (agent, reason, wecktext, alter in ms).
func plan(ticket *pyjson.Object, rule string, payload planPayload, now int64) (
	string, string, string, int64, error) {
	title := ticketText(ticket, "title")
	id := ticketText(ticket, "id")
	switch rule {
	case "doing":
		age := now - payload.activity
		if age < 0 {
			age = 0
		}
		entry := lastEntry(ticket)
		reason := "keine Aktivität seit " + mins(age) + "; letzter Verlauf: " + entry
		text := "Ticket " + id + " „" + title + "“ wartet seit " + mins(age) +
			" in `doing` ohne laufende Session. Letzter Verlauf: " + entry +
			". Bitte arbeite weiter oder schreibe im Ticket mit `heddle comment " + id +
			" --from " + payload.agent + " \"…\"`."
		return payload.agent, reason, text, age, nil
	case "mention":
		age := now - payload.at
		if age < 0 {
			age = 0
		}
		reason := "unbeantwortete Erwähnung von " + payload.author + " an " +
			payload.agent + " seit " + mins(age)
		text, err := wake.Message(ticket, payload.author, payload.agent, payload.text)
		return payload.agent, reason, text, age, err
	case "review":
		age := now - payload.at
		if age < 0 {
			age = 0
		}
		reason := "Prüferwunsch von " + payload.author + " an " + payload.agent +
			" seit " + mins(age)
		text := "Ticket " + id + " „" + title + "“: @" + payload.author +
			" bittet um Prüfung: „" + snippet(payload.text) + "“. Lies `heddle show " +
			id + "`, prüfe den Stand und schreibe ein Urteil mit `heddle verdict " + id +
			" pass|fail --from " + payload.agent + " \"…\"`."
		return payload.agent, reason, text, age, nil
	}
	reason := "todo ohne Blocker und Session seit " + mins(now-stamp(ticket))
	who := ticketText(ticket, "assignee")
	if who == "" {
		who = "mensch"
	}
	text := "Ticket " + id + " „" + title + "“ ist `todo`, hat keine Blocker und keine " +
		"laufende Session. Bitte dispatch den zuständigen Agenten und " +
		"koordiniere den Start (`heddle dispatch " + id + " --from " + who + "`)."
	return "orchestrator", reason, text, 0, nil
}

// plannedSuppression entspricht tick._planned_suppression: was ein echter
// Lauf voraussichtlich unterdrückt (nur für `--dry-run`).
func plannedSuppression(db *store.DB, tx *store.Tx, ticket *pyjson.Object, rule, agent string,
	data *roster.Data, live map[string]pyjson.Value, now int64) (string, error) {
	if rule == "todo" {
		team, ok, err := ticketTeam(data, ticket)
		if err != nil {
			return "unterdrückt: kein Team", nil
		}
		if !ok {
			return "unterdrückt: kein Team", nil
		}
		targets := data.OrchestratorTargets(team.Name)
		liveOrchestrator := false
		for _, target := range targets {
			if _, exists := live[target]; exists {
				liveOrchestrator = true
				break
			}
		}
		if !liveOrchestrator {
			atLimit, err := wake.AtLimit(db, data, live, team)
			if err != nil {
				return "", err
			}
			if atLimit {
				return "unterdrückt: voll", nil
			}
		}
		return "", nil
	}
	count, err := wake.CountWakes(tx, ticketText(ticket, "id"), agent, now-wake.PingWindowMS)
	if err != nil {
		return "", err
	}
	if count > wake.PingLimit {
		return "unterdrückt: ping-pong", nil
	}
	return "", nil
}

// deliver entspricht tick._deliver: (ergebnis, zeile, adresse, grund).
func deliver(db *store.DB, tx *store.Tx, ticket *pyjson.Object, rule, agent, text string,
	data *roster.Data, live map[string]pyjson.Value) (string, string, *string, string, error) {
	if rule == "todo" {
		team, ok, err := ticketTeam(data, ticket)
		if err != nil {
			return "unterdrückt: kein Team", "", nil, "", nil
		}
		if !ok {
			return "unterdrückt: kein Team", "", nil, "", nil
		}
		targets := data.OrchestratorTargets(team.Name)
		liveOrchestrator := false
		for _, target := range targets {
			if _, exists := live[target]; exists {
				liveOrchestrator = true
				break
			}
		}
		if !liveOrchestrator {
			atLimit, err := wake.AtLimit(db, data, live, team)
			if err != nil {
				return "unterdrückt: voll", "", nil, "", nil
			}
			if atLimit {
				return "unterdrückt: voll", "", nil, "", nil
			}
		}
	}
	result, lineText, address, reason, err := wake.Once(db, tx, ticket, agent, "tick",
		text, data)
	return result, lineText, address, reason, err
}

// attention entspricht tick._attention: `attention` setzen (kein Wecken).
func attention(db *store.DB, tx *store.Tx, ticket *pyjson.Object, rule, agent,
	reason string, lines *[]string, dry bool, number int, since *int64) (bool, error) {
	if number == 0 {
		number = ruleNumbers[rule]
	}
	stall := stallOf(ticket)
	if stall != nil && stallText(stall, "rule") == rule &&
		pyTruthy(objectValue(stall, "attention")) {
		return false, nil
	}
	if dry {
		*lines = append(*lines, line(ticket, number, rule, "geplant: attention", reason))
		return false, nil
	}
	now, err := clock.NowMS()
	if err != nil {
		return false, err
	}
	start := now
	if since != nil {
		start = *since
	}
	if stall == nil || stallText(stall, "rule") != rule {
		stall = pyjson.New().
			Set("rule", rule).
			Set("since", start).
			Set("attempts", int64(0)).
			Set("last_attempt", int64(0)).
			Set("attention", true).
			Set("reason", reason).
			Set("agent", agent)
		ticket.Set("stall", stall)
	} else {
		stall.Set("attention", true)
		stall.Set("reason", reason)
		stall.Set("agent", agent)
	}
	id := ticketText(ticket, "id")
	if err := db.AppendEvent(tx, "tick", id, "tick", agent, "attention",
		eventReason(number, rule, reason)); err != nil {
		return false, err
	}
	*lines = append(*lines, line(ticket, number, rule, "attention", reason))
	return true, nil
}

// dissolve entspricht tick._dissolve: `stall` entfernen, einmal `gelöst`.
func dissolve(db *store.DB, tx *store.Tx, ticket *pyjson.Object, lines *[]string,
	dry bool) (bool, error) {
	stall := stallOf(ticket)
	if stall == nil {
		return false, nil
	}
	rule := stallText(stall, "rule")
	number := ruleNumbers[rule]
	if number == 0 {
		number = 1
	}
	agent := stallText(stall, "agent")
	if agent == "" {
		agent = "orchestrator"
	}
	if dry {
		*lines = append(*lines, line(ticket, number, rule, "geplant: gelöst",
			"Bedingung entfallen"))
		return false, nil
	}
	ticket.Delete("stall")
	id := ticketText(ticket, "id")
	if err := db.AppendEvent(tx, "tick", id, "tick", agent, "gelöst",
		eventReason(number, rule, "Bedingung entfallen")); err != nil {
		return false, err
	}
	*lines = append(*lines, line(ticket, number, rule, "gelöst", "Bedingung entfallen"))
	return true, nil
}

// stallFor entspricht tick._stall_for.
func stallFor(ticket *pyjson.Object, rule, agent string, now int64) *pyjson.Object {
	stall := stallOf(ticket)
	if stall != nil && stallText(stall, "rule") == rule {
		return stall
	}
	stall = pyjson.New().
		Set("rule", rule).
		Set("since", now).
		Set("attempts", int64(0)).
		Set("last_attempt", int64(0)).
		Set("attention", false).
		Set("reason", "").
		Set("agent", agent)
	ticket.Set("stall", stall)
	return stall
}
