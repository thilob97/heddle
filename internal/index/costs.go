// Kosten und Liegezeiten je Ticket aus den Session-Protokollen, wie
// fablib.costs: omp unter HEDDLE_OMP_SESSIONS, Claude unter HEDDLE_CLAUDE_PROJECTS.
package index

import (
	"bufio"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

const windowMS = 600_000

var (
	startRE  = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2})T(\d{2})-(\d{2})-(\d{2})-(\d{3})Z`)
	folderRE = regexp.MustCompile(`[^A-Za-z0-9]`)
)

// costRecord ist ein gelesenes Protokoll.
type costRecord struct {
	Start  int64
	Cost   float64
	Source string
}

// sessionRow ist eine Zeile der Kostenaufstellung.
type sessionRow struct {
	Agent     any
	Name      any
	StartedAt int64
	Cost      float64
	Source    string
	Files     int
}

// Collect entspricht costs.collect: Kosten eines Tickets je Session, gesamt
// und für den heutigen Tag.
func Collect(ticket *pyjson.Object, now int64) *pyjson.Object {
	sessions := asArray(field(ticket, "sessions"))
	rows := make([]sessionRow, 0, len(sessions))
	for _, value := range sessions {
		session := asObject(value)
		rows = append(rows, sessionRow{
			Agent:     field(session, "agent"),
			Name:      field(session, "name"),
			StartedAt: intOr0(field(session, "started_at")),
		})
	}
	total := 0.0
	today := 0.0
	worktree, _ := field(ticket, "worktree").(string)
	if worktree != "" && len(rows) > 0 {
		records := recordsFor(worktree)
		starts := make([]int64, len(rows))
		for position, row := range rows {
			starts[position] = row.StartedAt
		}
		targets := attachRecords(records, starts)
		sources := make([]map[string]bool, len(rows))
		costs := make([]float64, len(rows))
		counts := make([]int, len(rows))
		for index := range rows {
			sources[index] = map[string]bool{}
		}
		for position, record := range records {
			target := targets[position]
			sources[target][record.Source] = true
			costs[target] += record.Cost
			counts[target]++
		}
		day := localDay(now)
		for index := range rows {
			row := &rows[index]
			row.Cost = round6(costs[index])
			row.Files = counts[index]
			switch len(sources[index]) {
			case 2:
				row.Source = "omp+claude"
			case 1:
				for source := range sources[index] {
					row.Source = source
				}
			}
			total += costs[index]
			if localDay(row.StartedAt) == day {
				today += costs[index]
			}
		}
	}
	outRows := make(pyjson.Array, 0, len(rows))
	for _, row := range rows {
		outRows = append(outRows, pyjson.New().
			Set("agent", row.Agent).
			Set("name", row.Name).
			Set("started_at", row.StartedAt).
			Set("cost", row.Cost).
			Set("source", row.Source).
			Set("files", row.Files))
	}
	return pyjson.New().
		Set("currency", "USD").
		Set("total", round6(total)).
		Set("today", round6(today)).
		Set("sessions", outRows).
		Set("at", now)
}

// Waits entspricht costs.waits: Liegezeiten je Stufe aus dem
// Ereignisverlauf.
func Waits(ticket *pyjson.Object, events []store.Event, reviewer string, now int64) *pyjson.Object {
	type stage struct {
		key     string
		label   string
		started int64
		open    bool
		spent   int64
	}
	stages := []*stage{
		{key: "doing", label: "In Arbeit"},
		{key: "review", label: "Prüfung bei " + reviewer},
		{key: "mensch", label: "wartet auf mensch"},
	}
	byKey := map[string]*stage{}
	for _, item := range stages {
		byKey[item.key] = item
	}
	ticketID := pyStr(field(ticket, "id"))
	openStage := func(key string, at int64) {
		item := byKey[key]
		if !item.open {
			item.started = at
			item.open = true
		}
	}
	closeStage := func(key string, at int64) {
		item := byKey[key]
		if item.open {
			if delta := at - item.started; delta > 0 {
				item.spent += delta
			}
			item.open = false
		}
	}
	closeAll := func(at int64) {
		for _, item := range stages {
			closeStage(item.key, at)
		}
	}

	ordered := make([]store.Event, len(events))
	copy(ordered, events)
	sort.SliceStable(ordered, func(left, right int) bool {
		return eventAt(ordered[left]) < eventAt(ordered[right])
	})
	for _, event := range ordered {
		other := eventString(event.Ticket)
		if ticketID != "" && other != "" && other != ticketID {
			continue
		}
		at := eventAt(event)
		kind := eventString(event.Kind)
		text := eventString(event.Text)
		switch kind {
		case "status":
			switch newStatus(text) {
			case "doing":
				openStage("doing", at)
			case "done", "dropped":
				closeAll(at)
			default:
				closeStage("doing", at)
			}
		case "dispatch":
			openStage("doing", at)
		case "handover":
			closeStage("doing", at)
			closeStage("review", at)
			openStage("mensch", at)
		case "verdict":
			closeStage("review", at)
			if strings.HasPrefix(text, "fail") {
				closeStage("mensch", at)
				openStage("doing", at)
			}
		case "wake":
			target := eventString(event.Target)
			if target == reviewer {
				openStage("review", at)
			} else if target == "mensch" {
				openStage("mensch", at)
			}
		case "comment":
			if eventString(event.Actor) == "mensch" {
				closeStage("mensch", at)
			}
		case "accept", "reject", "drop":
			closeAll(at)
		}
	}
	outStages := make(pyjson.Array, 0, len(stages))
	total := int64(0)
	for _, item := range stages {
		openNow := item.open
		if openNow {
			if delta := now - item.started; delta > 0 {
				item.spent += delta
			}
		}
		total += item.spent
		outStages = append(outStages, pyjson.New().
			Set("key", item.key).
			Set("label", item.label).
			Set("ms", item.spent).
			Set("open", openNow))
	}
	return pyjson.New().
		Set("total_ms", total).
		Set("stages", outStages)
}

func eventAt(event store.Event) int64 {
	if !event.At.Valid {
		return 0
	}
	return event.At.Int64
}

func eventString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func newStatus(text string) string {
	for _, separator := range []string{"→", "->"} {
		if position := strings.LastIndex(text, separator); position >= 0 {
			return strings.TrimSpace(text[position+len(separator):])
		}
	}
	return ""
}

func localDay(milliseconds int64) string {
	return time.UnixMilli(milliseconds).In(time.Local).Format("2006-01-02")
}

// ---------------------------------------------------------------- Protokolle

func recordsFor(worktree string) []costRecord {
	type rootSpec struct {
		root  string
		parse func(string) costRecord
		key   func(string) string
	}
	roots := []rootSpec{
		{rootFromEnv("HEDDLE_OMP_SESSIONS", "~/.omp/agent/sessions"), ompRecord, ompKey},
		{rootFromEnv("HEDDLE_CLAUDE_PROJECTS", "~/.claude/projects"), claudeRecord, claudeKey},
	}
	var found []costRecord
	for _, spec := range roots {
		seen := map[string]bool{}
		for _, key := range sessionKeys(worktree, spec.key) {
			directory := filepath.Join(spec.root, key)
			real, err := filepath.EvalSymlinks(directory)
			if err != nil {
				real, _ = filepath.Abs(directory)
			}
			if seen[real] {
				continue
			}
			info, err := os.Stat(directory)
			if err != nil || !info.IsDir() {
				continue
			}
			seen[real] = true
			found = append(found, walkJSONL(directory, spec.parse)...)
		}
	}
	return found
}

func walkJSONL(directory string, parse func(string) costRecord) []costRecord {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	var files, dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, entry.Name())
			continue
		}
		if entry.Type().IsRegular() || entry.Type()&os.ModeSymlink != 0 {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	sort.Strings(dirs)
	var out []costRecord
	for _, name := range files {
		if !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		path := filepath.Join(directory, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, parse(path))
	}
	for _, name := range dirs {
		out = append(out, walkJSONL(filepath.Join(directory, name), parse)...)
	}
	return out
}

func sessionKeys(worktree string, keyfn func(string) string) []string {
	keys := []string{}
	for _, path := range []string{worktree, realPath(worktree)} {
		key := keyfn(path)
		if !contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func realPath(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return real
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func rootFromEnv(name, fallback string) string {
	raw := strings.TrimSpace(envconfig.Get(name))
	if raw == "" {
		raw = fallback
	}
	return expandHome(raw)
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

func ompKey(path string) string {
	value := path
	home, err := os.UserHomeDir()
	if err == nil {
		home = strings.TrimRight(home, string(os.PathSeparator))
		if home != "" && (value == home || strings.HasPrefix(value, home+string(os.PathSeparator))) {
			value = value[len(home):]
		}
	}
	value = strings.ReplaceAll(value, string(os.PathSeparator), "-")
	// Windows kennt keinen Doppelpunkt im Dateinamen: "C:-Users-…" ließe
	// sich nicht anlegen noch nachschlagen. omp ersetzt ihn wie den Trenner.
	if os.PathSeparator == '\\' {
		value = strings.ReplaceAll(value, ":", "-")
	}
	return value
}

func claudeKey(path string) string {
	return folderRE.ReplaceAllString(path, "-")
}

// jsonObjects liest die JSON-Zeilen einer Datei; kaputte Zeilen und
// Nicht-Objekte fallen weg.
func jsonObjects(path string) []*pyjson.Object {
	handle, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer handle.Close()
	var out []*pyjson.Object
	scanner := bufio.NewScanner(handle)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parsed, err := pyjson.Parse([]byte(line))
		if err != nil {
			continue
		}
		if object := asObject(parsed); object != nil {
			out = append(out, object)
		}
	}
	return out
}

func usageCost(container *pyjson.Object) (float64, bool) {
	if container == nil {
		return 0, false
	}
	usage := fieldObject(container, "usage")
	if usage == nil {
		return 0, false
	}
	entry := fieldObject(usage, "cost")
	if entry == nil {
		return 0, false
	}
	return numberCost(field(entry, "total"))
}

func numberCost(value any) (float64, bool) {
	switch typed := value.(type) {
	case int64:
		return float64(typed), true
	case float64:
		return typed, true
	}
	return 0, false
}

func ompRecord(path string) costRecord {
	cost := 0.0
	start := int64(0)
	haveStart := false
	for _, object := range jsonObjects(path) {
		if !haveStart && pyStr(field(object, "type")) == "session" {
			if value, ok := clock.ISOUTCMillis(strOrEmpty(field(object, "timestamp"))); ok {
				start = value
				haveStart = true
			}
		}
		total, ok := usageCost(fieldObject(object, "message"))
		if !ok {
			total, ok = usageCost(object)
		}
		if !ok && pyStr(field(object, "type")) != "model_usage" {
			if entry := fieldObject(object, "cost"); entry != nil {
				total, ok = numberCost(field(entry, "total"))
			}
		}
		if ok {
			cost += total
		}
	}
	if !haveStart {
		start, haveStart = nameMillis(path)
	}
	if !haveStart {
		start, haveStart = nameMillis(filepath.Dir(path))
	}
	if !haveStart {
		start = mtimeMillis(path)
	}
	return costRecord{Start: start, Cost: cost, Source: "omp"}
}

func claudeRecord(path string) costRecord {
	totalCost := 0.0
	haveTotal := false
	fallback := 0.0
	start := int64(0)
	haveStart := false
	for _, object := range jsonObjects(path) {
		if pyStr(field(object, "type")) == "cost-state" {
			if value, ok := toIntNoBool(field(object, "startTime")); ok {
				start = value
				haveStart = true
			}
			if usage := fieldObject(object, "modelUsage"); usage != nil {
				sum := 0.0
				for _, key := range usage.Keys() {
					entry := asObject(field(usage, key))
					if entry == nil {
						continue
					}
					if value, ok := numberCost(field(entry, "costUSD")); ok {
						sum += value
					}
				}
				fallback = sum
			}
		}
		if value, ok := numberCost(field(object, "totalCostUSD")); ok {
			totalCost = value
			haveTotal = true
		}
	}
	if !haveTotal {
		totalCost = fallback
	}
	if !haveStart {
		start = mtimeMillis(path)
	}
	return costRecord{Start: start, Cost: totalCost, Source: "claude"}
}

func toIntNoBool(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case float64:
		return int64(typed), true
	}
	return 0, false
}

func nameMillis(path string) (int64, bool) {
	match := startRE.FindStringSubmatch(filepath.Base(path))
	if match == nil {
		return 0, false
	}
	parts := make([]int, 7)
	for index := range parts {
		value, err := strconv.Atoi(match[index+1])
		if err != nil {
			return 0, false
		}
		parts[index] = value
	}
	if parts[1] < 1 || parts[1] > 12 || parts[2] < 1 || parts[3] > 23 || parts[4] > 59 || parts[5] > 59 {
		return 0, false
	}
	parsed := time.Date(parts[0], time.Month(parts[1]), parts[2], parts[3], parts[4],
		parts[5], parts[6]*int(time.Millisecond), time.UTC)
	if parsed.Year() != parts[0] || int(parsed.Month()) != parts[1] || parsed.Day() != parts[2] {
		return 0, false
	}
	return parsed.UnixMilli(), true
}

func mtimeMillis(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixMilli()
}

// attachRecords entspricht costs._attach: Ordnet Dateien den
// Session-Fenstern zu; frühe an die erste, späte an die letzte.
func attachRecords(records []costRecord, starts []int64) []int {
	if len(starts) == 0 {
		return nil
	}
	order := make([]int, len(starts))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(left, right int) bool {
		return starts[order[left]] < starts[order[right]]
	})
	bounds := make([]int64, len(order))
	for position, index := range order {
		bounds[position] = starts[index] - windowMS
	}
	targets := make([]int, len(records))
	for position, record := range records {
		slot := sort.Search(len(bounds), func(index int) bool {
			return bounds[index] > record.Start
		}) - 1
		if slot < 0 {
			slot = 0
		}
		if slot > len(order)-1 {
			slot = len(order) - 1
		}
		targets[position] = order[slot]
	}
	return targets
}
