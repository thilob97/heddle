package roster

// Dieser Teil enthält Fabrics, Blaupausen, Teams und die abgeleiteten
// Roster-Felder. Fehlermeldungen sind deutsch.

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

// Feste Werte der Roster-Regeln.
const (
	DefaultFabric             = "standard"
	GlobalKey                 = "max_sessions_total"
	MinSessions               = 1
	MaxSessions               = 16
	MaxSessionsTotal          = 64
	DefaultMaxSessions        = 4
	DefaultMaxVerify          = 2
	MinVerify                 = 1
	MaxVerify                 = 16
	DefaultOrchestratorPrompt = "prompts/orchestrator.md"
	DefaultContextLimit       = 6000
	MaxContextLimit           = 100000
)

// Error ist ein erwarteter Roster-Fehler; die CLI gibt ihn als
// „Fehler: …“ aus.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func failf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

// Data ist der Roster aus heddle.db/config.roster.
type Data struct {
	root *Object
}

// Load liest den Roster und normalisiert die Fabrics. Fehlt der Roster, kommt
// ein *Error.
func Load(db *store.DB) (*Data, error) {
	raw, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &Error{Msg: "Roster fehlt: heddle.db/config.roster; heddle roster init anlegen"}
	}
	data, err := rosterData(raw)
	if err != nil {
		return nil, err
	}
	if err := data.EnsureFabrics(); err != nil {
		return nil, err
	}
	return data, nil
}

// rosterData liest den gespeicherten Roster und wandelt Fehler in *Error.
func rosterData(raw string) (*Data, error) {
	value, err := Decode([]byte(raw))
	if err != nil {
		return nil, failf("Roster in heddle.db ist kein gültiges JSON: %s", err.Error())
	}
	if !value.IsObject() {
		return nil, &Error{Msg: "Roster in heddle.db ist kein JSON-Objekt"}
	}
	return &Data{root: value.Obj}, nil
}

// entries liefert eine Liste aus dem Roster; alles andere wird zur leeren Liste.
func (d *Data) entries(key string) []Value {
	value, ok := d.root.Get(key)
	if !ok || value.Kind != ArrayKind {
		return nil
	}
	return value.Items
}

// EnsureFabrics stellt sicher, dass `standard` vorn steht und jedes Team ein
// bekanntes Fabric hat.
func (d *Data) EnsureFabrics() error {
	entries := []Value{}
	names := map[string]bool{}
	for _, entry := range d.entries("fabrics") {
		if !entry.IsObject() {
			continue
		}
		name, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		if name == "" || names[name] {
			continue
		}
		names[name] = true
		note, err := orEmpty(entry.Obj.GetOr("note"))
		if err != nil {
			return err
		}
		entries = append(entries, Fields("name", String(name), "note", String(note)))
	}
	if !names[DefaultFabric] {
		entries = append([]Value{Fields("name", String(DefaultFabric), "note", String(""))}, entries...)
		names[DefaultFabric] = true
	} else {
		// `standard` nach vorn, die übrigen in Roster-Reihenfolge.
		sort.SliceStable(entries, func(left, right int) bool {
			return entries[left].Obj.At("name").Text == DefaultFabric &&
				entries[right].Obj.At("name").Text != DefaultFabric
		})
	}
	d.root.Set("fabrics", List(entries))
	for _, teamValue := range d.entries("teams") {
		if !teamValue.IsObject() {
			continue
		}
		rawFabric, err := orEmpty(teamValue.Obj.GetOr("fabric"))
		if err != nil {
			return err
		}
		fabric := strings.TrimSpace(rawFabric)
		if !names[fabric] {
			fabric = DefaultFabric
		}
		teamValue.Obj.Set("fabric", String(fabric))
	}
	return nil
}

// Orchestrator ist der Startbefehl und Prompt eines Orchestrators.
type Orchestrator struct {
	Argv   []string
	Prompt string
}

// Expansion sind die abgeleiteten Roster-Felder.
type Expansion struct {
	MaxSessions      int
	MaxSessionsTotal int
	MaxVerify        int
	Reviewer         string
	Orchestrator     Orchestrator
	Agents           []Value
	Team             Value // String oder null
	ContextLimit     int
}

// Expansion baut die abgeleiteten Felder wie teams.expansion.
func (d *Data) Expansion() (*Expansion, error) {
	limit, err := d.contextLimit()
	if err != nil {
		return nil, err
	}
	maxVerify, err := d.verifyLimit()
	if err != nil {
		return nil, err
	}
	entry, ok := d.firstTeam()
	if !ok {
		entry = ObjectValue(NewObject())
	}
	maxSessions, err := teamLimit(entry)
	if err != nil {
		return nil, err
	}
	agents, err := d.allAgents()
	if err != nil {
		return nil, err
	}
	reviewer, err := orEmpty(entry.Obj.GetOr("reviewer"))
	if err != nil {
		return nil, err
	}
	teamName, err := orEmpty(entry.Obj.GetOr("name"))
	if err != nil {
		return nil, err
	}
	team := Nil()
	if teamName != "" {
		team = String(teamName)
	}
	return &Expansion{
		MaxSessions:      maxSessions,
		MaxSessionsTotal: d.total(d.teamTotal()),
		MaxVerify:        maxVerify,
		Reviewer:         reviewer,
		Orchestrator:     orchestratorConfig(entry),
		Agents:           agents,
		Team:             team,
		ContextLimit:     limit,
	}, nil
}

// allAgents liefert die Mitglieder aller Teams, je Name einmal; die erste
// Expansion gewinnt.
func (d *Data) allAgents() ([]Value, error) {
	rows := []Value{}
	index := map[string]int{}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		teamName, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil {
			return nil, err
		}
		if teamName == "" {
			continue
		}
		expanded, err := d.expandTeam(entry)
		if err != nil {
			return nil, err
		}
		for _, row := range expanded {
			rawName := row.Obj.GetOr("name")
			name := ""
			if rawName.IsTruthy() {
				name, err = rawName.ScalarText()
				if err != nil {
					return nil, err
				}
			}
			if name == "" {
				continue
			}
			position, known := index[name]
			if !known {
				item := row.Obj.Clone()
				item.Set("teams", StringList([]string{teamName}))
				index[name] = len(rows)
				rows = append(rows, ObjectValue(item))
				continue
			}
			teams, err := stringsOf(rows[position].Obj.GetOr("teams"))
			if err != nil {
				return nil, err
			}
			if !contains(teams, teamName) {
				teams = append(teams, teamName)
				rows[position].Obj.Set("teams", StringList(teams))
			}
		}
	}
	return rows, nil
}

// expandTeam löst die Mitglieder eines Teams gegen ihre Blaupausen auf.
func (d *Data) expandTeam(teamEntry Value) ([]Value, error) {
	expanded := []Value{}
	for _, member := range teamEntry.Obj.GetOr("members").ItemsOrNil() {
		if !member.IsObject() {
			continue
		}
		blueprintName := member.Obj.GetOr("blueprint")
		if !blueprintName.IsTruthy() {
			continue
		}
		base, err := d.blueprint(blueprintName)
		if err != nil {
			return nil, err
		}
		name, err := base.GetOr("name").ScalarText()
		if err != nil {
			return nil, err
		}
		row := NewObject()
		for _, key := range base.Keys() {
			if key == "name" || key == "role" || key == "color" || key == "prompt" || key == "argv" {
				continue
			}
			value, _ := base.Get(key)
			row.Set(key, value)
		}
		role, err := orEmpty(base.GetOr("role"))
		if err != nil {
			return nil, err
		}
		color, err := orEmpty(base.GetOr("color"))
		if err != nil {
			return nil, err
		}
		prompt, err := promptOf(ObjectValue(base), name)
		if err != nil {
			return nil, err
		}
		argv, err := expandArgv(base.GetOr("argv"), member.Obj.GetOr("model"), member.Obj.GetOr("max_cost"))
		if err != nil {
			return nil, err
		}
		row.Set("name", String(name))
		row.Set("role", String(role))
		row.Set("color", String(color))
		row.Set("prompt", String(prompt))
		row.Set("argv", StringList(argv))
		expanded = append(expanded, ObjectValue(row))
	}
	return expanded, nil
}

// blueprint sucht eine Blaupause nach Namen.
func (d *Data) blueprint(name Value) (*Object, error) {
	entries := d.entries("blueprints")
	for _, entry := range entries {
		if !entry.IsObject() {
			continue
		}
		candidate, ok := entry.Obj.Get("name")
		if ok && equalValues(candidate, name) {
			return entry.Obj, nil
		}
	}
	known := []string{}
	for _, entry := range entries {
		if !entry.IsObject() {
			continue
		}
		candidate := entry.Obj.GetOr("name")
		if !candidate.IsTruthy() {
			continue
		}
		text, err := candidate.ScalarText()
		if err != nil {
			return nil, failf("Roster: Name ist kein Text: %s", err.Error())
		}
		known = append(known, text)
	}
	if len(known) == 0 {
		known = []string{"leer"}
	}
	shown, err := name.ScalarText()
	if err != nil {
		return nil, failf("Unbekannte Blaupause: %s (vorhanden: %s)", string(Dump(name)), strings.Join(known, ", "))
	}
	return nil, failf("Unbekannte Blaupause: %s (vorhanden: %s)", shown, strings.Join(known, ", "))
}

// equalValues vergleicht JSON-Werte: Strings über ihren Text, Zahlen über
// ihren Wert, Schalter untereinander. Namen sind in der Praxis Strings; alles
// andere bleibt ungleich.
func equalValues(left, right Value) bool {
	switch {
	case left.Kind == StringKind && right.Kind == StringKind:
		return left.Text == right.Text
	case left.Kind == BoolKind && right.Kind == BoolKind:
		return left.Flag == right.Flag
	}
	leftNumber, leftOK := numericText(left)
	rightNumber, rightOK := numericText(right)
	if !leftOK || !rightOK {
		return false
	}
	if left.Kind == BoolKind || right.Kind == BoolKind {
		return leftNumber == rightNumber
	}
	if !strings.ContainsAny(leftNumber, ".eE") && !strings.ContainsAny(rightNumber, ".eE") {
		leftInt, leftValid := new(big.Int).SetString(leftNumber, 10)
		rightInt, rightValid := new(big.Int).SetString(rightNumber, 10)
		return leftValid && rightValid && leftInt.Cmp(rightInt) == 0
	}
	leftFloat, leftErr := strconv.ParseFloat(leftNumber, 64)
	rightFloat, rightErr := strconv.ParseFloat(rightNumber, 64)
	return leftErr == nil && rightErr == nil && leftFloat == rightFloat
}

// numericText liefert die Textform einer Zahl oder eines Schalters.
func numericText(value Value) (string, bool) {
	switch value.Kind {
	case NumberKind:
		return value.Text, true
	case BoolKind:
		if value.Flag {
			return "1", true
		}
		return "0", true
	}
	return "", false
}

// BlueprintRows liefert die Blaupausen als Zeilen.
func (d *Data) BlueprintRows() ([]Value, error) {
	teams := d.entries("teams")
	rows := []Value{}
	for _, entry := range d.entries("blueprints") {
		if !entry.IsObject() || !entry.Obj.GetOr("name").IsTruthy() {
			continue
		}
		name, err := entry.Obj.GetOr("name").ScalarText()
		if err != nil {
			return nil, err
		}
		used := []string{}
		for _, teamEntry := range teams {
			if !teamEntry.IsObject() {
				continue
			}
			for _, member := range teamEntry.Obj.GetOr("members").ItemsOrNil() {
				if member.IsObject() && equalValues(member.Obj.GetOr("blueprint"), String(name)) {
					teamName, err := orEmpty(teamEntry.Obj.GetOr("name"))
					if err != nil {
						return nil, err
					}
					used = append(used, teamName)
					break
				}
			}
		}
		role, err := orEmpty(entry.Obj.GetOr("role"))
		if err != nil {
			return nil, err
		}
		color, err := orEmpty(entry.Obj.GetOr("color"))
		if err != nil {
			return nil, err
		}
		prompt, err := promptOf(entry, name)
		if err != nil {
			return nil, err
		}
		argv, err := stringsOf(entry.Obj.GetOr("argv"))
		if err != nil {
			return nil, err
		}
		rows = append(rows, Fields(
			"name", String(name),
			"role", String(role),
			"color", String(color),
			"prompt", String(prompt),
			"argv", StringList(argv),
			"teams", StringList(used),
		))
	}
	return rows, nil
}

// TeamRows liefert die Teams als Zeilen.
func (d *Data) TeamRows() ([]Value, error) {
	entries := []Value{}
	for _, entry := range d.entries("teams") {
		if entry.IsObject() && entry.Obj.GetOr("name").IsTruthy() {
			entries = append(entries, entry)
		}
	}
	prompts := make([]string, len(entries))
	counts := map[string]int{}
	for index, entry := range entries {
		prompt := normPath(orchestratorConfig(entry).Prompt)
		prompts[index] = prompt
		counts[prompt]++
	}
	rows := []Value{}
	for index, entry := range entries {
		prompt := prompts[index]
		name, err := entry.Obj.GetOr("name").ScalarText()
		if err != nil {
			return nil, err
		}
		members := []Value{}
		for _, member := range entry.Obj.GetOr("members").ItemsOrNil() {
			if member.IsObject() {
				members = append(members, ObjectValue(member.Obj.Clone()))
			}
		}
		sharedWith := []string{}
		for otherIndex, other := range entries {
			if prompts[otherIndex] != prompt {
				continue
			}
			otherName, err := other.Obj.GetOr("name").ScalarText()
			if err != nil {
				return nil, err
			}
			if otherName != name {
				sharedWith = append(sharedWith, otherName)
			}
		}
		agents, err := d.expandTeam(entry)
		if err != nil {
			return nil, err
		}
		repos, err := stringsOf(entry.Obj.GetOr("repos"))
		if err != nil {
			return nil, err
		}
		reviewer, err := orEmpty(entry.Obj.GetOr("reviewer"))
		if err != nil {
			return nil, err
		}
		maxSessions, err := teamLimit(entry)
		if err != nil {
			return nil, err
		}
		brief, err := orEmpty(entry.Obj.GetOr("brief"))
		if err != nil {
			return nil, err
		}
		rows = append(rows, Fields(
			"name", String(name),
			"fabric", String(fabricOfTeam(entry)),
			"repos", StringList(repos),
			"orchestrator", orchestratorValue(entry),
			"members", List(members),
			"reviewer", String(reviewer),
			"max_sessions", Integer(maxSessions),
			"brief", String(brief),
			"agents", List(agents),
			"prompt_shared", Boolean(counts[prompt] > 1),
			"shared_with", StringList(sharedWith),
		))
	}
	return rows, nil
}

// FabricRows liefert die Fabrics; mit counts kommt `open_tickets` dazu.
func (d *Data) FabricRows(counts map[string]int, withCounts bool) ([]Value, error) {
	rows := []Value{}
	for _, entry := range d.entries("fabrics") {
		name, err := entry.Obj.GetOr("name").ScalarText()
		if err != nil {
			return nil, err
		}
		teamNames := []string{}
		repos := []string{}
		for _, teamEntry := range d.entries("teams") {
			if !teamEntry.IsObject() || fabricOfTeam(teamEntry) != name {
				continue
			}
			if teamEntry.Obj.GetOr("name").IsTruthy() {
				teamName, err := teamEntry.Obj.GetOr("name").ScalarText()
				if err != nil {
					return nil, err
				}
				teamNames = append(teamNames, teamName)
			}
			candidates, err := stringsOf(teamEntry.Obj.GetOr("repos"))
			if err != nil {
				return nil, err
			}
			for _, repo := range candidates {
				if !contains(repos, repo) {
					repos = append(repos, repo)
				}
			}
		}
		note, err := orEmpty(entry.Obj.GetOr("note"))
		if err != nil {
			return nil, err
		}
		row := NewObject()
		row.Set("name", String(name))
		row.Set("note", String(note))
		row.Set("default", Boolean(name == DefaultFabric))
		row.Set("teams", StringList(teamNames))
		row.Set("repos", StringList(repos))
		if withCounts {
			row.Set("open_tickets", Integer(counts[name]))
		}
		rows = append(rows, ObjectValue(row))
	}
	return rows, nil
}

// fabricOfTeam liefert das Fabric eines Teams.
func fabricOfTeam(entry Value) string {
	if !entry.IsObject() {
		return ""
	}
	fabric, err := orEmpty(entry.Obj.GetOr("fabric"))
	if err != nil {
		return ""
	}
	fabric = strings.TrimSpace(fabric)
	if fabric == "" {
		return DefaultFabric
	}
	return fabric
}

// firstTeam liefert das erste Team-Objekt.
func (d *Data) firstTeam() (Value, bool) {
	for _, entry := range d.entries("teams") {
		if entry.IsObject() {
			return entry, true
		}
	}
	return Value{}, false
}

// firstTeamName liefert den Namen des ersten Teams oder "".
func (d *Data) firstTeamName() string {
	entry, ok := d.firstTeam()
	if !ok {
		return ""
	}
	name, err := orEmpty(entry.Obj.GetOr("name"))
	if err != nil {
		return ""
	}
	return name
}

// orchestratorConfig liest den Orchestrator eines Teams.
func orchestratorConfig(entry Value) Orchestrator {
	raw := Value{Kind: NullKind}
	if entry.IsObject() {
		raw = entry.Obj.GetOr("orchestrator")
	}
	return normalizeOrchestrator(raw)
}

// normalizeOrchestrator füllt fehlende Orchestrator-Felder auf.
func normalizeOrchestrator(raw Value) Orchestrator {
	fields := NewObject()
	if raw.IsObject() {
		fields = raw.Obj
	}
	argv, err := stringsOf(fields.GetOr("argv"))
	if err != nil {
		argv = nil
	}
	prompt, err := orDefault(fields.GetOr("prompt"), DefaultOrchestratorPrompt)
	if err != nil {
		prompt = DefaultOrchestratorPrompt
	}
	return Orchestrator{Argv: argv, Prompt: prompt}
}

// orchestratorValue ist die JSON-Form von Orchestrator.
func orchestratorValue(entry Value) Value {
	config := orchestratorConfig(entry)
	return Fields("argv", StringList(config.Argv), "prompt", String(config.Prompt))
}

// teamLimit liefert das Session-Limit eines Teams.
func teamLimit(entry Value) (int, error) {
	if !entry.IsObject() {
		return DefaultMaxSessions, nil
	}
	limit, ok := entry.Obj.Get("max_sessions")
	if !ok || limit.Kind == NullKind {
		return DefaultMaxSessions, nil
	}
	return checkSessions(limit, "max_sessions")
}

// teamTotal summiert die Team-Limits.
func (d *Data) teamTotal() int {
	total := 0
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		limit, err := teamLimit(entry)
		if err != nil {
			total += DefaultMaxSessions
			continue
		}
		total += limit
	}
	if total < MinSessions {
		return MinSessions
	}
	return total
}

// total liefert das globale Session-Limit, sonst `fallback`.
func (d *Data) total(fallback int) int {
	if raw, ok := d.root.Get(GlobalKey); ok && raw.Kind != NullKind {
		if value, err := checkTotalSessions(raw); err == nil {
			return value
		}
	}
	if fallback < MinSessions {
		return MinSessions
	}
	return fallback
}

// verifyLimit liefert das globale Verify-Limit.
func (d *Data) verifyLimit() (int, error) {
	value, err := checkVerify(d.root.GetOr("max_verify"), "max_verify")
	if err != nil {
		return DefaultMaxVerify, nil
	}
	return value, nil
}

// contextLimit liefert das globale Kontext-Limit.
func (d *Data) contextLimit() (int, error) {
	raw := d.root.GetOr("context_limit")
	if raw.Kind == NullKind {
		return DefaultContextLimit, nil
	}
	value, err := checkContextLimit(raw)
	if err != nil {
		return DefaultContextLimit, nil
	}
	return value, nil
}

// checkSessions prüft ein Session-Limit auf ganze Zahl und Wertebereich.
func checkSessions(raw Value, what string) (int, error) {
	value, ok, err := intText(raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, failf("%s muss eine ganze Zahl zwischen %d und %d sein", what, MinSessions, MaxSessions)
	}
	if value < MinSessions || value > MaxSessions {
		return 0, failf("%s muss zwischen %d und %d liegen, nicht %d", what, MinSessions, MaxSessions, value)
	}
	return value, nil
}

// checkVerify prüft ein Verify-Limit auf ganze Zahl und Wertebereich.
func checkVerify(raw Value, what string) (int, error) {
	value, ok, err := intText(raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, failf("%s muss eine ganze Zahl zwischen %d und %d sein", what, MinVerify, MaxVerify)
	}
	if value < MinVerify || value > MaxVerify {
		return 0, failf("%s muss zwischen %d und %d liegen, nicht %d", what, MinVerify, MaxVerify, value)
	}
	return value, nil
}

// checkTotalSessions prüft das globale Session-Limit.
func checkTotalSessions(raw Value) (int, error) {
	value, ok, err := intText(raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, failf("%s muss eine ganze Zahl zwischen %d und %d sein", GlobalKey, MinSessions, MaxSessionsTotal)
	}
	if value < MinSessions || value > MaxSessionsTotal {
		return 0, failf("%s muss zwischen %d und %d liegen, nicht %d", GlobalKey, MinSessions, MaxSessionsTotal, value)
	}
	return value, nil
}

// checkContextLimit prüft ein Kontext-Limit.
func checkContextLimit(raw Value) (int, error) {
	value, ok, err := intText(raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, failf("context_limit muss eine ganze Zahl zwischen 0 und %d sein", MaxContextLimit)
	}
	if value < 0 || value > MaxContextLimit {
		return 0, failf("context_limit muss zwischen 0 und %d liegen, nicht %d", MaxContextLimit, value)
	}
	return value, nil
}

// intText liest eine ganze Zahl aus einem Textwert; ok ist falsch, wenn der
// Text keine Zahl ist.
func intText(raw Value) (value int, ok bool, err error) {
	text, err := raw.ScalarText()
	if err != nil {
		return 0, false, err
	}
	value, err = strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0, false, nil
	}
	return value, true, nil
}

// expandArgv baut argv auf und setzt Modell- und Kosten-Flags.
func expandArgv(argv, model, maxCost Value) ([]string, error) {
	parts, err := stringsOf(argv)
	if err != nil {
		return nil, err
	}
	if argv.Kind != ArrayKind && argv.Kind != NullKind && argv.IsTruthy() {
		return nil, failf("argv muss eine JSON-Liste sein")
	}
	if model.IsTruthy() {
		text, err := model.ScalarText()
		if err != nil {
			return nil, err
		}
		parts = replaceFlag(parts, "--model", text)
	}
	if maxCost.Kind != NullKind && !(maxCost.Kind == StringKind && maxCost.Text == "") {
		text, err := maxCost.ScalarText()
		if err != nil {
			return nil, err
		}
		parts = replaceFlag(parts, "--max-cost", text)
	}
	return parts, nil
}

// replaceFlag ersetzt den Wert eines `--flag=wert`-Eintrags oder fügt ihn an.
func replaceFlag(parts []string, flag, value string) []string {
	prefix := flag + "="
	for index, part := range parts {
		if strings.HasPrefix(part, prefix) {
			parts[index] = prefix + value
			return parts
		}
	}
	for index, part := range parts {
		if part != flag {
			continue
		}
		if index+1 < len(parts) && !strings.HasPrefix(parts[index+1], "--") {
			parts[index+1] = value
			return parts
		}
		return append(parts[:index+1], append([]string{value}, parts[index+1:]...)...)
	}
	return append(parts, prefix+value)
}

// promptOf liefert den Prompt-Pfad aus dem Eintrag oder den Standardpfad.
func promptOf(entry Value, name string) (string, error) {
	return orDefault(entry.Obj.GetOr("prompt"), "prompts/"+name+".md")
}

// orEmpty liefert den Wert als Text, leere Werte als "".
func orEmpty(value Value) (string, error) {
	if !value.IsTruthy() {
		return "", nil
	}
	return value.ScalarText()
}

// orDefault liefert den Wert als Text, leere Werte als `fallback`.
func orDefault(value Value, fallback string) (string, error) {
	if !value.IsTruthy() {
		return fallback, nil
	}
	return value.ScalarText()
}

// stringsOf liest eine Liste als Zeichenketten; andere Werte ergeben leer.
func stringsOf(value Value) ([]string, error) {
	if value.Kind != ArrayKind {
		return nil, nil
	}
	out := make([]string, len(value.Items))
	for index, item := range value.Items {
		text, err := item.ScalarText()
		if err != nil {
			return nil, err
		}
		out[index] = text
	}
	return out, nil
}

// normPath normalisiert einen Dateipfad.
func normPath(path string) string {
	if path == "" {
		return "."
	}
	initialSlashes := 0
	if strings.HasPrefix(path, "/") {
		initialSlashes = 1
		if strings.HasPrefix(path, "//") && !strings.HasPrefix(path, "///") {
			initialSlashes = 2
		}
	}
	parts := []string{}
	for _, part := range strings.Split(path, "/") {
		switch {
		case part == "" || part == ".":
			continue
		case part != ".." || (initialSlashes == 0 && len(parts) == 0) || (len(parts) > 0 && parts[len(parts)-1] == ".."):
			parts = append(parts, part)
		case len(parts) > 0:
			parts = parts[:len(parts)-1]
		}
	}
	result := strings.Join(parts, "/")
	if initialSlashes > 0 {
		result = strings.Repeat("/", initialSlashes) + result
	}
	if result == "" {
		return "."
	}
	return result
}

// normalizeRepo normalisiert einen Repo-Pfad: Tilde, Pfadregeln, absolut und
// aufgelöste Symlinks.
func normalizeRepo(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", &Error{Msg: "Repo-Pfad ist leer"}
	}
	path := expandUser(value)
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return evalSymlinks(path), nil
}

func expandUser(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// evalSymlinks löst vorhandene Pfadteile auf und lässt fehlende stehen.
func evalSymlinks(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return canonicalPath(resolved)
	}
	missing := []string{}
	current := path
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return canonicalPath(filepath.Join(append([]string{resolved}, missing...)...))
		}
	}
}

func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// FirstTeam liefert das erste Team-Objekt.
func (d *Data) FirstTeam() (Value, bool) { return d.firstTeam() }
