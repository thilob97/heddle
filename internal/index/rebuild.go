// Das Lesemodell `index` wie fablib.index.build: Tickets, Inbox, Roster,
// Teams, Fabrics und die letzten Ereignisse. `fab index` schreibt es unter
// der Sperre in `read_models` und zählt `meta.rev` hoch.
package index

import (
	"database/sql"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// maxEvents entspricht index.MAX_EVENTS: höchstens 300 Ereignisse im Modell.
const maxEvents = 300

// Build entspricht fablib.index.build und liefert die Nutzlast in derselben
// Schlüsselreihenfolge. Fehlt der Roster, bleibt er leer; müsste ihn erst die
// Python-CLI migrieren, kommt store.ErrDelegate.
func Build(db *store.DB) (*pyjson.Object, error) {
	rawRoster, data, err := loadRoster(db)
	if err != nil {
		return nil, err
	}
	reviewer, err := rosterReviewer(data)
	if err != nil {
		return nil, err
	}

	tickets, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	rows, err := db.EventRows()
	if err != nil {
		return nil, err
	}
	grouped := map[string][]store.Event{}
	shared := []store.Event{}
	for _, row := range rows {
		ticketID := eventString(row.Ticket)
		if ticketID == "" {
			shared = append(shared, row)
			continue
		}
		grouped[ticketID] = append(grouped[ticketID], row)
	}

	entries := make(pyjson.Array, 0, len(tickets))
	for _, row := range tickets {
		ticket, err := Ticket(row)
		if err != nil {
			return nil, err
		}
		ticketRows := append([]store.Event{}, shared...)
		ticketRows = append(ticketRows, grouped[row.ID]...)
		now, err := clock.NowMS()
		if err != nil {
			return nil, err
		}
		waits := Waits(ticket, ticketRows, reviewer, now)
		team, fabric := ticketTeam(data, ticket)
		entries = append(entries, Entry(ticket, waits, team, fabric))
	}

	nowAlarm, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	alarmState, err := AlarmStatus(db, nowAlarm)
	if err != nil {
		return nil, err
	}
	alarmRows, _ := alarmState.Get("alarms")
	alarms, _ := alarmRows.(pyjson.Array)

	nowInbox, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	inbox, err := inboxWithAlarms(db, nowInbox, alarms)
	if err != nil {
		return nil, err
	}

	nowGenerated, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	nowTick, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	tick, err := tickState(db, nowTick)
	if err != nil {
		return nil, err
	}
	_, paused, err := metaPresent(db, "tick_off")
	if err != nil {
		return nil, err
	}

	rosterRows := pyjson.Array{}
	teamRows := pyjson.Array{}
	fabricNames := pyjson.Array{}
	if data != nil {
		rosterRows, err = buildRosterRows(rawRoster, data)
		if err != nil {
			return nil, err
		}
		teamRows, err = buildTeamRows(rawRoster)
		if err != nil {
			return nil, err
		}
		fabricNames, err = buildFabricNames(rawRoster)
		if err != nil {
			return nil, err
		}
	}

	return pyjson.New().
		Set("version", 1).
		Set("generated_at", nowGenerated).
		Set("tick", tick).
		Set("paused", paused).
		Set("alarm", alarmState).
		Set("tickets", entries).
		Set("inbox", inbox).
		Set("roster", rosterRows).
		Set("teams", teamRows).
		Set("fabrics", fabricNames).
		Set("events", eventObjects(rows)), nil
}

// loadRoster entspricht agents.load(required=False) für den Index: fehlt der
// Roster, kommt (nil, nil, nil); Altformen und unlesbares JSON übernimmt die
// Python-CLI. Der rohe Roster bleibt für die Blaupausen-Zeilen erhalten.
func loadRoster(db *store.DB) (*pyjson.Object, *roster.Data, error) {
	raw, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		if roster.LegacyImportPending(db) {
			return nil, nil, store.ErrDelegate
		}
		return nil, nil, nil
	}
	data, err := roster.Load(db)
	if err != nil {
		return nil, nil, err
	}
	parsed, err := pyjson.Parse([]byte(raw))
	if err != nil {
		return nil, nil, store.ErrDelegate
	}
	root := asObject(parsed)
	if root == nil {
		return nil, nil, store.ErrDelegate
	}
	normalizeFabrics(root)
	return root, data, nil
}

// rosterReviewer entspricht index._reviewer: Prüferin aus dem geladenen
// Roster, sonst „ada“.
func rosterReviewer(data *roster.Data) (string, error) {
	if data == nil {
		return "ada", nil
	}
	expansion, err := data.Expansion()
	if err != nil {
		return "", err
	}
	if expansion.Reviewer == "" {
		return "ada", nil
	}
	return expansion.Reviewer, nil
}

// ticketTeam entspricht agents.ticket_team + teams.fabric_of_team für den
// Ticket-Eintrag.
func ticketTeam(data *roster.Data, ticket *pyjson.Object) (string, string) {
	if data == nil {
		return "", ""
	}
	entry, err := data.TicketTeam(roster.Ticket{Repo: strOrEmpty(field(ticket, "repo"))})
	if err != nil || !entry.IsObject() {
		return "", ""
	}
	name := rosterText(entry.Obj.GetOr("name"))
	fabric := strings.TrimSpace(rosterText(entry.Obj.GetOr("fabric")))
	if fabric == "" {
		fabric = "standard"
	}
	return name, fabric
}

// rosterText entspricht `str(value or "")` für skalare Roster-Werte.
func rosterText(value roster.Value) string {
	if !value.Truthy() {
		return ""
	}
	text, err := value.PyStr()
	if err != nil {
		return ""
	}
	return text
}

// buildRosterRows entspricht agents.roster_rows: Blaupausen mit ihren Teams,
// vor der Migration die (erweiterten) Agenten.
func buildRosterRows(root *pyjson.Object, data *roster.Data) (pyjson.Array, error) {
	var entries []*pyjson.Object
	if truthy(field(root, "blueprints")) {
		for _, value := range asArray(field(root, "blueprints")) {
			if object := asObject(value); object != nil {
				entries = append(entries, object)
			}
		}
	} else {
		expansion, err := data.Expansion()
		if err != nil {
			return nil, err
		}
		for _, value := range expansion.Agents {
			if object := asObject(valueAny(value)); object != nil {
				entries = append(entries, object)
			}
		}
	}

	membership := map[string][]string{}
	for _, value := range asArray(field(root, "teams")) {
		team := asObject(value)
		if team == nil || !truthy(field(team, "name")) {
			continue
		}
		teamName := pyStr(field(team, "name"))
		for _, memberValue := range asArray(field(team, "members")) {
			member := asObject(memberValue)
			if member == nil || !truthy(field(member, "blueprint")) {
				continue
			}
			key := pyStr(field(member, "blueprint"))
			membership[key] = append(membership[key], teamName)
		}
	}

	rows := pyjson.Array{}
	for _, entry := range entries {
		if !truthy(field(entry, "name")) {
			continue
		}
		name := pyStr(field(entry, "name"))
		program, model := splitArgv(field(entry, "argv"))
		teams := membership[name]
		if teams == nil {
			teams = []string{}
		}
		rows = append(rows, pyjson.New().
			Set("name", name).
			Set("role", orDefault(field(entry, "role"), "")).
			Set("color", orDefault(field(entry, "color"), "")).
			Set("program", program).
			Set("model", model).
			Set("teams", stringArray(teams)))
	}
	return rows, nil
}

// buildTeamRows entspricht index._teams: die sechs Felder der Team-Zeile.
func buildTeamRows(root *pyjson.Object) (pyjson.Array, error) {
	rows := pyjson.Array{}
	for _, value := range asArray(field(root, "teams")) {
		team := asObject(value)
		if team == nil || !truthy(field(team, "name")) {
			continue
		}
		rows = append(rows, pyjson.New().
			Set("name", pyStr(field(team, "name"))).
			Set("fabric", fabricOfTeam(team)).
			Set("repos", pyStringList(field(team, "repos"))).
			Set("reviewer", orDefault(field(team, "reviewer"), "")).
			Set("max_sessions", teamLimitValue(field(team, "max_sessions"))).
			Set("orchestrator", orchestratorConfig(field(team, "orchestrator"))))
	}
	return rows, nil
}

// buildFabricNames entspricht `[row["name"] for row in fabric_rows(roster)]`.
func buildFabricNames(root *pyjson.Object) (pyjson.Array, error) {
	names := pyjson.Array{}
	for _, value := range asArray(field(root, "fabrics")) {
		entry := asObject(value)
		if entry == nil {
			continue
		}
		names = append(names, pyStr(field(entry, "name")))
	}
	return names, nil
}

// normalizeFabrics entspricht teams.ensure_fabrics: `standard` steht vorn und
// existiert immer; jedes Team bekommt ein bekanntes Fabric.
func normalizeFabrics(root *pyjson.Object) {
	entries := pyjson.Array{}
	names := map[string]bool{}
	for _, value := range asArray(field(root, "fabrics")) {
		entry := asObject(value)
		if entry == nil {
			continue
		}
		name := strings.TrimSpace(orDefault(field(entry, "name"), ""))
		if name == "" || names[name] {
			continue
		}
		names[name] = true
		entries = append(entries, pyjson.New().
			Set("name", name).
			Set("note", orDefault(field(entry, "note"), "")))
	}
	if !names["standard"] {
		entries = append(pyjson.Array{pyjson.New().
			Set("name", "standard").
			Set("note", "")}, entries...)
		names["standard"] = true
	} else {
		// `standard` nach vorn, die übrigen in Roster-Reihenfolge.
		sort.SliceStable(entries, func(left, right int) bool {
			leftName := pyStr(field(asObject(entries[left]), "name"))
			rightName := pyStr(field(asObject(entries[right]), "name"))
			return leftName == "standard" && rightName != "standard"
		})
	}
	root.Set("fabrics", entries)
	for _, value := range asArray(field(root, "teams")) {
		team := asObject(value)
		if team == nil {
			continue
		}
		fabric := strings.TrimSpace(orDefault(field(team, "fabric"), ""))
		if !names[fabric] {
			fabric = "standard"
		}
		team.Set("fabric", fabric)
	}
}

// fabricOfTeam entspricht teams.fabric_of_team.
func fabricOfTeam(team *pyjson.Object) string {
	if team == nil {
		return ""
	}
	fabric := strings.TrimSpace(orDefault(field(team, "fabric"), ""))
	if fabric == "" {
		return "standard"
	}
	return fabric
}

// teamLimitValue entspricht `teams.team_limit` samt Rückfall auf den Standard.
func teamLimitValue(value any) int {
	if value == nil {
		return 4
	}
	number, ok := pyStrictInt(value)
	if !ok || number < 1 || number > 16 {
		return 4
	}
	return int(number)
}

// pyStrictInt entspricht `int(str(value).strip())` ohne Gleitkomma-Umweg.
func pyStrictInt(value any) (int64, bool) {
	text := strings.TrimSpace(pyStr(value))
	sign := int64(1)
	if strings.HasPrefix(text, "-") || strings.HasPrefix(text, "+") {
		if text[0] == '-' {
			sign = -1
		}
		text = text[1:]
	}
	if text == "" {
		return 0, false
	}
	if strings.Contains(text, "_") {
		for index := range len(text) {
			if text[index] != '_' {
				continue
			}
			if index == 0 || index == len(text)-1 ||
				text[index-1] < '0' || text[index-1] > '9' ||
				text[index+1] < '0' || text[index+1] > '9' {
				return 0, false
			}
		}
	}
	cleaned := strings.ReplaceAll(text, "_", "")
	if cleaned == "" {
		return 0, false
	}
	number, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil {
		return 0, false
	}
	return sign * number, true
}

// orchestratorConfig entspricht teams.orchestrator_config.
func orchestratorConfig(value any) *pyjson.Object {
	entry := asObject(value)
	if entry == nil {
		entry = pyjson.New()
	}
	return pyjson.New().
		Set("argv", listStringFields(field(entry, "argv"))).
		Set("prompt", orDefault(field(entry, "prompt"), "prompts/orchestrator.md"))
}

// listStringFields entspricht teams._strings: nur eine Liste wird übersetzt,
// jeder andere Typ ergibt eine leere Liste.
func listStringFields(value any) pyjson.Array {
	out := pyjson.Array{}
	for _, item := range asArray(value) {
		out = append(out, pyStr(item))
	}
	return out
}

// pyStringList entspricht `[str(part) for part in value]` für Listen; andere
// Werte, die Python durchlaufen würde, liefern ihre Zeichen bzw. Schlüssel.
func pyStringList(value any) pyjson.Array {
	out := pyjson.Array{}
	switch typed := value.(type) {
	case pyjson.Array:
		for _, item := range typed {
			out = append(out, pyStr(item))
		}
		return out
	case []any:
		return pyStringList(pyjson.Array(typed))
	case string:
		for _, runeValue := range typed {
			out = append(out, string(runeValue))
		}
		return out
	case *pyjson.Object:
		for _, key := range typed.Keys() {
			out = append(out, key)
		}
		return out
	}
	return out
}

// tickState entspricht store.tick_alarm: Alter und Stillstand des Wächters.
func tickState(db *store.DB, now int64) (*pyjson.Object, error) {
	raw, hasLast, err := db.MetaValue("last_tick")
	if err != nil {
		return nil, err
	}
	var last any
	var lastValue int64
	if hasLast {
		if parsed, ok := toInt(raw); ok {
			last = parsed
			lastValue = parsed
		}
	}
	_, disabled, err := metaPresent(db, "tick_off")
	if err != nil {
		return nil, err
	}
	if last == nil || disabled {
		return pyjson.New().
			Set("last_tick", last).
			Set("age_ms", nil).
			Set("limit_ms", tickAlarmMS).
			Set("stale", false), nil
	}
	age := now - lastValue
	if age < 0 {
		age = 0
	}
	return pyjson.New().
		Set("last_tick", last).
		Set("age_ms", age).
		Set("limit_ms", tickAlarmMS).
		Set("stale", age > tickAlarmMS), nil
}

// eventObjects entspricht store._event_dict für die letzten 300 Zeilen.
func eventObjects(rows []store.Event) pyjson.Array {
	start := 0
	if len(rows) > maxEvents {
		start = len(rows) - maxEvents
	}
	out := make(pyjson.Array, 0, len(rows)-start)
	for _, row := range rows[start:] {
		out = append(out, pyjson.New().
			Set("at", nullableInt(row.At)).
			Set("kind", nullableString(row.Kind)).
			Set("ticket", nullableString(row.Ticket)).
			Set("actor", nullableString(row.Actor)).
			Set("target", nullableString(row.Target)).
			Set("text", nullableString(row.Text)).
			Set("reason", nullableString(row.Reason)))
	}
	return out
}

// metaPresent entspricht `meta_get(key) is not None`: NULL zählt wie fehlend.
func metaPresent(db *store.DB, key string) (string, bool, error) {
	var value sql.NullString
	err := db.SQL.QueryRow("SELECT value FROM meta WHERE key=?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value.String, value.Valid, nil
}

// nullableInt liefert einen SQL-Wert als JSON-Wert.
func nullableInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// splitArgv entspricht agents.split_argv: Programm und Modell aus einem argv.
func splitArgv(value any) (string, string) {
	parts := argvParts(value)
	program := ""
	if len(parts) > 0 {
		program = parts[0]
	}
	model := ""
	for index := 1; index < len(parts); index++ {
		token := parts[index]
		if token == "--model" && index+1 < len(parts) {
			model = parts[index+1]
			index++
			continue
		}
		if strings.HasPrefix(token, "--model=") {
			model = strings.SplitN(token, "=", 2)[1]
		}
	}
	return program, model
}

// argvParts entspricht `[str(part) for part in (argv or [])]`.
func argvParts(value any) []string {
	switch typed := value.(type) {
	case pyjson.Array:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, pyStr(item))
		}
		return parts
	case []any:
		return argvParts(pyjson.Array(typed))
	case string:
		if typed == "" {
			return nil
		}
		parts := make([]string, 0, len(typed))
		for _, runeValue := range typed {
			parts = append(parts, string(runeValue))
		}
		return parts
	}
	return nil
}

func stringArray(values []string) pyjson.Array {
	out := make(pyjson.Array, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

// valueAny bildet einen Roster-Wert auf die pyjson-Form ab; Zahlen behalten
// ihre rohe Python-Schreibweise.
func valueAny(value roster.Value) any {
	switch value.Kind {
	case roster.NullKind:
		return nil
	case roster.BoolKind:
		return value.Flag
	case roster.NumberKind:
		return pyjson.RawNumber(value.Text)
	case roster.StringKind:
		return value.Text
	case roster.ArrayKind:
		out := make(pyjson.Array, 0, len(value.Items))
		for _, item := range value.Items {
			out = append(out, valueAny(item))
		}
		return out
	case roster.ObjectKind:
		out := pyjson.New()
		if value.Obj != nil {
			for _, key := range value.Obj.Keys() {
				item, _ := value.Obj.Get(key)
				out.Set(key, valueAny(item))
			}
		}
		return out
	}
	return nil
}
