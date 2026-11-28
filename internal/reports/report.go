// Statistik wie fablib.analytics.report: Durchsatz, Kosten je Agent,
// Prüfungen, Läufe und Liegezeiten über die letzten Kalendertage.
package reports

import (
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// doneKinds und staleVerdict entsprechen analytics.DONE_KINDS und
// analytics.STALE_VERDICT.
var doneKinds = []string{"accept", "accept_noop"}

const (
	staleVerdict = "Das bisherige Urteil wird verworfen"
	topCount     = 10
)

// localDay entspricht analytics._day: lokales Datum als ISO-Text.
func localDay(ms int64) string {
	return time.UnixMilli(ms).In(time.Local).Format("2006-01-02")
}

// dayList entspricht analytics._days.
func dayList(now int64, count int) []string {
	today := time.UnixMilli(now).In(time.Local)
	days := make([]string, 0, count)
	for offset := count - 1; offset >= 0; offset-- {
		days = append(days, today.AddDate(0, 0, -offset).Format("2006-01-02"))
	}
	return days
}

// startMS entspricht analytics._start_ms: lokale Mitternacht des ersten Tags.
func startMS(now int64, count int) int64 {
	today := time.UnixMilli(now).In(time.Local)
	first := today.AddDate(0, 0, -(count - 1))
	midnight := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.Local)
	return midnight.UnixMilli()
}

// median entspricht analytics._median; gerade Längen halbieren ab.
func median(values []int64) int64 {
	ordered := append([]int64(nil), values...)
	sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })
	if len(ordered) == 0 {
		return 0
	}
	middle := len(ordered) / 2
	if len(ordered)%2 == 1 {
		return ordered[middle]
	}
	return (ordered[middle-1] + ordered[middle]) / 2
}

// numberOrZero entspricht analytics._number.
func numberOrZero(value any) float64 {
	if !truthy(value) {
		return 0
	}
	if result, ok := number(value); ok {
		return result
	}
	if text, ok := value.(string); ok {
		parsed, ok := parseFloat(text)
		if ok {
			return parsed
		}
	}
	return 0
}

// ReportOptions bündelt die Eingaben von analytics.report.
type ReportOptions struct {
	Tickets  []*pyjson.Object
	Events   []store.Event
	Runs     []store.Run
	Reviewer string
	Days     int
	Now      int64
	Roster   *roster.Data
	Teams    []TeamSpec
	Team     *string
	Fabric   *string
}

// Report entspricht analytics.report mit fresh=True.
func Report(options ReportOptions) (*pyjson.Object, error) {
	now := options.Now
	days := options.Days
	if days < 1 {
		days = 1
	}
	dayNames := dayList(now, days)
	since := startMS(now, days)
	inRange := func(at int64) bool { return at >= since }

	tickets := options.Tickets
	teamOf := map[string]string{}
	ids := make(map[string]bool, len(tickets))
	for _, ticket := range tickets {
		id := fieldText(field(ticket, "id"))
		teamName, err := teamName(options.Roster, ticket)
		if err != nil {
			return nil, err
		}
		teamOf[id] = teamName
		ids[id] = true
	}
	fabricOf := map[string]string{}
	for _, team := range options.Teams {
		if team.Name != "" {
			fabricOf[team.Name] = team.Fabric
		}
	}
	cache := map[string]*pyjson.Object{}
	costOf := func(ticket *pyjson.Object) *pyjson.Object {
		id := fieldText(field(ticket, "id"))
		if cached, ok := cache[id]; ok {
			return cached
		}
		cost := ticketCost(ticket, now)
		cache[id] = cost
		return cost
	}
	var teamRows pyjson.Array
	if options.Team == nil {
		teamRows = buildTeamRows(tickets, teamOf, costOf, options.Events, inRange, fabricOf)
	}
	events := options.Events
	runs := options.Runs
	if options.Team != nil {
		team := *options.Team
		var filtered []*pyjson.Object
		for _, ticket := range tickets {
			if teamOf[fieldText(field(ticket, "id"))] == team {
				filtered = append(filtered, ticket)
			}
		}
		tickets = filtered
		ids = map[string]bool{}
		for _, ticket := range tickets {
			ids[fieldText(field(ticket, "id"))] = true
		}
		events = filterEvents(events, ids)
		repos := map[string]bool{}
		for _, entry := range options.Teams {
			if entry.Name != team {
				continue
			}
			for _, repo := range entry.Repos {
				repos[TrimRepo(repo)] = true
			}
		}
		runs = filterRuns(runs, ids, repos)
	} else if options.Fabric != nil {
		fabric := *options.Fabric
		allowed := map[string]bool{}
		for name, value := range fabricOf {
			if value == fabric {
				allowed[name] = true
			}
		}
		var filtered []*pyjson.Object
		for _, ticket := range tickets {
			if allowed[teamOf[fieldText(field(ticket, "id"))]] {
				filtered = append(filtered, ticket)
			}
		}
		tickets = filtered
		ids = map[string]bool{}
		for _, ticket := range tickets {
			ids[fieldText(field(ticket, "id"))] = true
		}
		events = filterEvents(events, ids)
		repos := map[string]bool{}
		for _, entry := range options.Teams {
			if !allowed[entry.Name] {
				continue
			}
			for _, repo := range entry.Repos {
				repos[TrimRepo(repo)] = true
			}
		}
		runs = filterRuns(runs, ids, repos)
		filteredRows := pyjson.Array{}
		for _, value := range teamRows {
			row, ok := value.(*pyjson.Object)
			if ok && fieldText(field(row, "fabric")) == fabric {
				filteredRows = append(filteredRows, row)
			}
		}
		teamRows = filteredRows
	}
	byID := map[string]*pyjson.Object{}
	for _, ticket := range tickets {
		if id := fieldText(field(ticket, "id")); id != "" {
			byID[id] = ticket
		}
	}
	rowsByTicket := map[string][]store.Event{}
	for _, row := range events {
		ticket := eventText(row.Ticket)
		rowsByTicket[ticket] = append(rowsByTicket[ticket], row)
	}

	// -- Durchsatz
	createdAt := map[string]int64{}
	doneAt := map[string]int64{}
	perDay := map[string]*pyjson.Object{}
	for _, day := range dayNames {
		perDay[day] = pyjson.New().
			Set("day", day).
			Set("created", int64(0)).
			Set("done", int64(0)).
			Set("dropped", int64(0))
	}
	for _, row := range events {
		at := eventAt(row)
		tid := eventText(row.Ticket)
		kind := eventText(row.Kind)
		if kind == "created" {
			if _, ok := createdAt[tid]; !ok {
				createdAt[tid] = at
			}
		}
		if isDoneKind(kind) {
			doneAt[tid] = at
		}
		if !inRange(at) {
			continue
		}
		bucket, ok := perDay[localDay(at)]
		if !ok {
			continue
		}
		switch {
		case kind == "created":
			increment(bucket, "created")
		case isDoneKind(kind):
			increment(bucket, "done")
		case kind == "drop":
			increment(bucket, "dropped")
		}
	}
	var cycles []int64
	for tid, finished := range doneAt {
		started, ok := createdAt[tid]
		if !ok || !inRange(finished) || finished < started {
			continue
		}
		cycles = append(cycles, finished-started)
	}
	statusCounts := pyjson.New()
	for _, ticket := range tickets {
		status := fieldText(field(ticket, "status"))
		if status == "" {
			status = "?"
		}
		value, _ := statusCounts.Get(status)
		current, _ := value.(int64)
		statusCounts.Set(status, current+1)
	}

	// -- Kosten
	type agentRow struct {
		name     string
		total    float64
		rangeSum float64
		sessions int64
		tickets  map[string]bool
	}
	agents := map[string]*agentRow{}
	var agentOrder []string
	ticketCosts := pyjson.Array{}
	type dayCost struct {
		order  []string
		values map[string]float64
	}
	costDays := map[string]*dayCost{}
	costDayOrder := append([]string(nil), dayNames...)
	for _, day := range costDayOrder {
		costDays[day] = &dayCost{values: map[string]float64{}}
	}
	var totalCost, rangeCost float64
	for _, ticket := range tickets {
		cost := costOf(ticket)
		totalCost += numberOrZero(field(cost, "total"))
		ticketRange := 0.0
		sessions, _ := field(cost, "sessions").(pyjson.Array)
		for _, value := range sessions {
			session, ok := value.(*pyjson.Object)
			if !ok {
				continue
			}
			amount := numberOrZero(field(session, "cost"))
			name := fieldText(field(session, "agent"))
			if name == "" {
				name = "?"
			}
			started := intOr0(field(session, "started_at"))
			entry, ok := agents[name]
			if !ok {
				entry = &agentRow{name: name, tickets: map[string]bool{}}
				agents[name] = entry
				agentOrder = append(agentOrder, name)
			}
			entry.total += amount
			entry.tickets[fieldText(field(ticket, "id"))] = true
			if inRange(started) {
				entry.rangeSum += amount
				entry.sessions++
				ticketRange += amount
				if day, ok := costDays[localDay(started)]; ok {
					if _, seen := day.values[name]; !seen {
						day.order = append(day.order, name)
					}
					day.values[name] += amount
				}
			}
		}
		rangeCost += ticketRange
		if ticketRange > 0 {
			ticketCosts = append(ticketCosts, pyjson.New().
				Set("id", field(ticket, "id")).
				Set("title", fieldOrEmpty(field(ticket, "title"))).
				Set("cost", roundPy(ticketRange, 6)))
		}
	}
	agentRows := make([]*pyjson.Object, 0, len(agentOrder))
	for _, name := range agentOrder {
		entry := agents[name]
		share := 0.0
		if rangeCost != 0 {
			share = roundPy(entry.rangeSum/rangeCost, 4)
		}
		agentRows = append(agentRows, pyjson.New().
			Set("name", entry.name).
			Set("total", roundPy(entry.total, 6)).
			Set("range", roundPy(entry.rangeSum, 6)).
			Set("sessions", entry.sessions).
			Set("tickets", int64(len(entry.tickets))).
			Set("share", share))
	}
	sort.SliceStable(agentRows, func(left, right int) bool {
		l, r := agentRows[left], agentRows[right]
		lRange, rRange := floatOf(field(l, "range")), floatOf(field(r, "range"))
		if lRange != rRange {
			return lRange > rRange
		}
		lTotal, rTotal := floatOf(field(l, "total")), floatOf(field(r, "total"))
		if lTotal != rTotal {
			return lTotal > rTotal
		}
		return fieldText(field(l, "name")) < fieldText(field(r, "name"))
	})
	agentValues := pyjson.Array{}
	for _, row := range agentRows {
		agentValues = append(agentValues, row)
	}
	perDayCosts := pyjson.Array{}
	for _, day := range costDayOrder {
		entry := costDays[day]
		names := append([]string(nil), entry.order...)
		sort.Strings(names)
		agentCosts := pyjson.New()
		var sum float64
		for _, name := range entry.order {
			sum += entry.values[name]
		}
		for _, name := range names {
			agentCosts.Set(name, roundPy(entry.values[name], 6))
		}
		var total any
		if len(entry.order) == 0 {
			total = int64(0) // Pythons sum([]) ist die ganze Zahl 0
		} else {
			total = roundPy(sum, 6)
		}
		perDayCosts = append(perDayCosts, pyjson.New().
			Set("day", day).
			Set("agents", agentCosts).
			Set("total", total))
	}
	sortedTickets := append(pyjson.Array(nil), ticketCosts...)
	sort.SliceStable(sortedTickets, func(left, right int) bool {
		leftCost := floatOf(field(sortedTickets[left].(*pyjson.Object), "cost"))
		rightCost := floatOf(field(sortedTickets[right].(*pyjson.Object), "cost"))
		return leftCost > rightCost
	})
	if len(sortedTickets) > topCount {
		sortedTickets = sortedTickets[:topCount]
	}

	// -- Prüfungen
	verdicts := pyjson.New().Set("pass", int64(0)).Set("fail", int64(0))
	rounds := map[string]int64{}
	var roundOrder []string
	var stale, rejects int64
	for _, row := range events {
		if !inRange(eventAt(row)) {
			continue
		}
		kind := eventText(row.Kind)
		text := eventText(row.Text)
		switch {
		case kind == "verdict":
			state := "fail"
			if strings.HasPrefix(text, "pass") {
				state = "pass"
			}
			increment(verdicts, state)
			tid := eventText(row.Ticket)
			if _, seen := rounds[tid]; !seen {
				roundOrder = append(roundOrder, tid)
			}
			rounds[tid]++
		case kind == "reject":
			rejects++
		case kind == "comment" && strings.Contains(text, staleVerdict):
			stale++
		}
	}
	topRounds := make([]*pyjson.Object, 0, len(roundOrder))
	var roundTotal int64
	for _, tid := range roundOrder {
		roundTotal += rounds[tid]
		title := ""
		if ticket, ok := byID[tid]; ok {
			title = fieldOrEmpty(field(ticket, "title"))
		}
		topRounds = append(topRounds, pyjson.New().
			Set("id", tid).
			Set("title", title).
			Set("verdicts", rounds[tid]))
	}
	sort.SliceStable(topRounds, func(left, right int) bool {
		leftCount := intField(topRounds[left], "verdicts")
		rightCount := intField(topRounds[right], "verdicts")
		if leftCount != rightCount {
			return leftCount > rightCount
		}
		return fieldText(field(topRounds[left], "id")) < fieldText(field(topRounds[right], "id"))
	})
	if len(topRounds) > topCount {
		topRounds = topRounds[:topCount]
	}
	topRoundsValues := pyjson.Array{}
	for _, row := range topRounds {
		topRoundsValues = append(topRoundsValues, row)
	}
	roundsAvg := 0.0
	if len(rounds) > 0 {
		roundsAvg = roundPy(float64(roundTotal)/float64(len(rounds)), 2)
	}

	// -- Prüfläufe
	runDays := map[string]*pyjson.Object{}
	for _, day := range dayNames {
		runDays[day] = pyjson.New().
			Set("day", day).
			Set("pass", int64(0)).
			Set("fail", int64(0)).
			Set("aborted", int64(0))
	}
	runCounts := pyjson.New().
		Set("pass", int64(0)).
		Set("fail", int64(0)).
		Set("aborted", int64(0)).
		Set("open", int64(0))
	var durations []int64
	reasons := map[string]int64{}
	var reasonOrder []string
	triggers := map[string]int64{}
	for _, run := range runs {
		started := nullableInt(run.StartedAt)
		if !inRange(started) {
			continue
		}
		state := run.State
		reason := run.Reason
		aborted := state == "fail" && strings.HasPrefix(reason, "Abbruch")
		key := "open"
		if aborted {
			key = "aborted"
		} else if state == "pass" || state == "fail" {
			key = state
		}
		increment(runCounts, key)
		trigger := run.Trigger
		if trigger == "" {
			trigger = "?"
		}
		triggers[trigger]++
		if bucket, ok := runDays[localDay(started)]; ok {
			if _, known := bucket.Get(key); known {
				increment(bucket, key)
			}
		}
		if state == "pass" && run.DurationMS.Valid && run.DurationMS.Int64 != 0 {
			durations = append(durations, run.DurationMS.Int64)
		}
		if aborted {
			label := strings.TrimSpace(strings.SplitN(reason, "(", 2)[0])
			if _, seen := reasons[label]; !seen {
				reasonOrder = append(reasonOrder, label)
			}
			reasons[label]++
		}
	}
	finished := intField(runCounts, "pass") + intField(runCounts, "fail") +
		intField(runCounts, "aborted")
	var passRate any
	if finished != 0 {
		passRate = roundPy(float64(intField(runCounts, "pass"))/float64(finished), 4)
	}
	runPerDay := pyjson.Array{}
	for _, day := range dayNames {
		runPerDay = append(runPerDay, runDays[day])
	}
	sortedTriggers := pyjson.New()
	triggerNames := make([]string, 0, len(triggers))
	for name := range triggers {
		triggerNames = append(triggerNames, name)
	}
	sort.Strings(triggerNames)
	for _, name := range triggerNames {
		sortedTriggers.Set(name, triggers[name])
	}
	abortRows := make([]*pyjson.Object, 0, len(reasonOrder))
	for _, reason := range reasonOrder {
		abortRows = append(abortRows, pyjson.New().
			Set("reason", reason).
			Set("count", reasons[reason]))
	}
	sort.SliceStable(abortRows, func(left, right int) bool {
		return intField(abortRows[left], "count") > intField(abortRows[right], "count")
	})
	if len(abortRows) > topCount {
		abortRows = abortRows[:topCount]
	}
	abortValues := pyjson.Array{}
	for _, row := range abortRows {
		abortValues = append(abortValues, row)
	}

	// -- Liegezeiten der im Zeitraum abgeschlossenen Tickets
	stageSum := map[string]int64{}
	stageCount := map[string]int64{}
	labels := map[string]string{}
	var stageOrder []string
	var waitTotals []int64
	// Python iteriert done_at in der Reihenfolge, in der die Ereignisse es
	// gefüllt haben.
	doneOrder := doneOrderInEventOrder(events, doneAt)
	for _, tid := range doneOrder {
		at := doneAt[tid]
		ticket, ok := byID[tid]
		if !ok || !inRange(at) {
			continue
		}
		waits := index.Waits(ticket, rowsByTicket[tid], options.Reviewer, now)
		waitTotals = append(waitTotals, intOr0(field(waits, "total_ms")))
		stages, _ := field(waits, "stages").(pyjson.Array)
		for _, value := range stages {
			stage, ok := value.(*pyjson.Object)
			if !ok {
				continue
			}
			key := fieldText(field(stage, "key"))
			if _, seen := stageSum[key]; !seen {
				stageOrder = append(stageOrder, key)
			}
			label := fieldText(field(stage, "label"))
			if label == "" {
				label = key
			}
			labels[key] = label
			stageSum[key] += intOr0(field(stage, "ms"))
			stageCount[key]++
		}
	}
	stageRows := pyjson.Array{}
	for _, key := range stageOrder {
		average := int64(0)
		if stageCount[key] != 0 {
			average = stageSum[key] / stageCount[key]
		}
		stageRows = append(stageRows, pyjson.New().
			Set("key", key).
			Set("label", labels[key]).
			Set("avg_ms", average))
	}
	avgWait := int64(0)
	if len(waitTotals) > 0 {
		var sum int64
		for _, value := range waitTotals {
			sum += value
		}
		avgWait = sum / int64(len(waitTotals))
	}
	overview := pyjson.New().
		Set("tickets", int64(len(tickets))).
		Set("status", statusCounts).
		Set("created", totalOf(perDay, dayNames, "created")).
		Set("done", totalOf(perDay, dayNames, "done")).
		Set("cost_range", roundPy(rangeCost, 6)).
		Set("cost_total", roundPy(totalCost, 6)).
		Set("cycle_median_ms", median(cycles)).
		Set("cycle_avg_ms", averageInt(cycles)).
		Set("pass_rate", passRate)
	throughput := pyjson.Array{}
	for _, day := range dayNames {
		throughput = append(throughput, perDay[day])
	}
	reviewValues := pyjson.New().
		Set("verdicts", verdicts).
		Set("rejects", rejects).
		Set("stale_verdicts", stale).
		Set("rounds_avg", roundsAvg).
		Set("top_rounds", topRoundsValues)
	pipelineValues := pyjson.New().
		Set("counts", runCounts).
		Set("per_day", runPerDay).
		Set("triggers", sortedTriggers).
		Set("duration_median_ms", median(durations)).
		Set("abort_reasons", abortValues)
	waitValues := pyjson.New().
		Set("tickets", int64(len(waitTotals))).
		Set("avg_total_ms", avgWait).
		Set("stages", stageRows)
	costValues := pyjson.New().
		Set("agents", agentValues).
		Set("per_day", perDayCosts).
		Set("top_tickets", sortedTickets)

	result := pyjson.New().
		Set("generated_at", now).
		Set("days", int64(days)).
		Set("team", optionalString(options.Team)).
		Set("fabric", optionalString(options.Fabric)).
		Set("teams", nullableArray(teamRows)).
		Set("since", since).
		Set("overview", overview).
		Set("throughput", throughput).
		Set("costs", costValues).
		Set("reviews", reviewValues).
		Set("pipelines", pipelineValues).
		Set("waits", waitValues)
	return result, nil
}

// ticketCost entspricht analytics._ticket_cost mit fresh=True.
func ticketCost(ticket *pyjson.Object, now int64) *pyjson.Object {
	if truthy(field(ticket, "worktree")) && truthy(field(ticket, "sessions")) {
		return index.Collect(ticket, now)
	}
	if cost, ok := field(ticket, "cost").(*pyjson.Object); ok {
		return cost
	}
	return pyjson.New()
}

// buildTeamRows entspricht analytics._team_rows.
func buildTeamRows(tickets []*pyjson.Object, teamOf map[string]string,
	costOf func(*pyjson.Object) *pyjson.Object, events []store.Event,
	inRange func(int64) bool, fabricOf map[string]string) pyjson.Array {
	type row struct {
		name      string
		fabric    string
		costRange float64
		created   int64
		done      int64
		open      int64
	}
	rows := map[string]*row{}
	rowOf := func(name string) *row {
		entry, ok := rows[name]
		if !ok {
			entry = &row{name: name, fabric: fabricOf[name]}
			rows[name] = entry
		}
		return entry
	}
	for _, ticket := range tickets {
		entry := rowOf(teamOf[fieldText(field(ticket, "id"))])
		entry.costRange += rangeCost(costOf(ticket), inRange)
		status := fieldText(field(ticket, "status"))
		if status != "done" && status != "dropped" {
			entry.open++
		}
	}
	for _, event := range events {
		if !inRange(eventAt(event)) {
			continue
		}
		tid := eventText(event.Ticket)
		if _, ok := teamOf[tid]; !ok {
			continue
		}
		kind := eventText(event.Kind)
		if kind == "created" {
			rowOf(teamOf[tid]).created++
		} else if isDoneKind(kind) {
			rowOf(teamOf[tid]).done++
		}
	}
	order := make([]string, 0, len(rows))
	for name := range rows {
		order = append(order, name)
	}
	sort.SliceStable(order, func(left, right int) bool {
		leftEmpty := order[left] == ""
		rightEmpty := order[right] == ""
		if leftEmpty != rightEmpty {
			return !leftEmpty
		}
		return order[left] < order[right]
	})
	values := pyjson.Array{}
	for _, name := range order {
		entry := rows[name]
		values = append(values, pyjson.New().
			Set("name", entry.name).
			Set("fabric", entry.fabric).
			Set("cost_range", roundPy(entry.costRange, 6)).
			Set("created", entry.created).
			Set("done", entry.done).
			Set("open", entry.open))
	}
	return values
}

// rangeCost entspricht analytics._range_cost.
func rangeCost(cost *pyjson.Object, inRange func(int64) bool) float64 {
	var sum float64
	sessions, _ := field(cost, "sessions").(pyjson.Array)
	for _, value := range sessions {
		session, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		if inRange(intOr0(field(session, "started_at"))) {
			sum += numberOrZero(field(session, "cost"))
		}
	}
	return sum
}

func filterEvents(events []store.Event, ids map[string]bool) []store.Event {
	var out []store.Event
	for _, event := range events {
		if ids[eventText(event.Ticket)] {
			out = append(out, event)
		}
	}
	return out
}

func filterRuns(runs []store.Run, ids, repos map[string]bool) []store.Run {
	var out []store.Run
	for _, run := range runs {
		ticket := eventText(run.Ticket)
		if ids[ticket] {
			out = append(out, run)
			continue
		}
		if ticket == "" && repos[TrimRepo(eventText(run.Repo))] {
			out = append(out, run)
		}
	}
	return out
}

func eventAt(event store.Event) int64 { return nullableInt(event.At) }

func eventText(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func nullableInt(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}

func isDoneKind(kind string) bool {
	for _, candidate := range doneKinds {
		if kind == candidate {
			return true
		}
	}
	return false
}

func increment(object *pyjson.Object, key string) {
	value, _ := object.Get(key)
	current, _ := value.(int64)
	object.Set(key, current+1)
}

func intOr0(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case float64:
		return int64(typed)
	case bool:
		if typed {
			return 1
		}
		return 0
	case string:
		if parsed, ok := parseInt(typed); ok {
			return parsed
		}
	}
	return 0
}

// doneOrderInEventOrder entspricht der Einfügereihenfolge von `done_at`:
// jedes Ticket zählt beim ersten Abschluss-Ereignis.
func doneOrderInEventOrder(events []store.Event, doneAt map[string]int64) []string {
	seen := map[string]bool{}
	var order []string
	for _, event := range events {
		if !isDoneKind(eventText(event.Kind)) {
			continue
		}
		tid := eventText(event.Ticket)
		if _, ok := doneAt[tid]; !ok || seen[tid] {
			continue
		}
		seen[tid] = true
		order = append(order, tid)
	}
	return order
}

func totalOf(days map[string]*pyjson.Object, order []string, key string) int64 {
	var sum int64
	for _, day := range order {
		sum += intField(days[day], key)
	}
	return sum
}

func averageInt(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	var sum int64
	for _, value := range values {
		sum += value
	}
	return sum / int64(len(values))
}

func optionalString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableArray(value pyjson.Array) any {
	if value == nil {
		return nil
	}
	return value
}

func fieldOrEmpty(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
