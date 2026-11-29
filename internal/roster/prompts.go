package roster

// Prompts und Vorlagen aus der Datenbank lesen (fablib/prompts.py,
// fablib/templates.py).

import (
	"regexp"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// Feste Pfade und Platzhalter aus fablib/prompts.py.
const (
	OrchestratorPrompt = "orchestrator"
	PreamblePrompt     = "preamble"
	PreamblePath       = "prompts/preamble.md"
)

var placeholderPattern = regexp.MustCompile(`\{([a-z][a-z0-9_-]*)\}`)

// Placeholders entspricht prompts.placeholders: alle `{name}` in der
// Reihenfolge des ersten Vorkommens.
func Placeholders(text string) []string {
	found := []string{}
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		name := match[1]
		if !contains(found, name) {
			found = append(found, name)
		}
	}
	return found
}

// PromptAgents entspricht prompts._agents: alle Blaupausen; vor der Migration
// die expandierten Agenten.
func (d *Data) PromptAgents(expansion *Expansion) []Value {
	if entries := d.entries("blueprints"); len(entries) > 0 {
		return entries
	}
	return expansion.Agents
}

// PromptEntries entspricht prompts.entries. `name` und `path` bleiben roh:
// die Python-CLI gibt sie so aus, wie sie im Roster stehen (auch null).
func PromptEntries(db *store.DB, d *Data, expansion *Expansion) ([]Value, error) {
	type source struct{ name, kind, path Value }
	sources := []source{
		{String(OrchestratorPrompt), String(OrchestratorPrompt), String(expansion.Orchestrator.Prompt)},
		{String(PreamblePrompt), String(PreamblePrompt), String(PreamblePath)},
	}
	for _, entry := range d.PromptAgents(expansion) {
		if !entry.IsObject() {
			return nil, failf("Roster: Agent für Prompts ist kein JSON-Objekt")
		}
		name, ok := entry.Obj.Get("name")
		if !ok {
			return nil, failf("Roster: Agent für Prompts hat keinen Namen")
		}
		path, ok := entry.Obj.Get("prompt")
		if !ok {
			return nil, failf("Roster: Agent „%s“ hat keinen Prompt", pyjson.Repr(name.Text))
		}
		sources = append(sources, source{name, String("agent"), path})
	}
	rows := []Value{}
	for _, item := range sources {
		raw := ""
		key, ok, err := promptKey(item.path)
		if err != nil {
			return nil, err
		}
		if ok {
			if text, found, err := db.PromptGet(key); err != nil {
				return nil, err
			} else if found {
				raw = text
			}
		}
		rows = append(rows, Fields(
			"name", item.name,
			"kind", item.kind,
			"path", item.path,
			"bytes", Integer(len(raw)),
			"placeholders", StringList(Placeholders(raw)),
		))
	}
	return rows, nil
}

// promptKey bildet den Suchschlüssel für `WHERE path=?` wie sqlite ihn aus
// dem Python-Wert bindet; null trifft nie. Objekte und Listen bringen die
// Python-CLI beim Binden zum Absturz; der Aufruf geht dorthin.
func promptKey(path Value) (string, bool, error) {
	switch path.Kind {
	case StringKind, NumberKind:
		return path.Text, true, nil
	case BoolKind:
		if path.Flag {
			return "1", true, nil
		}
		return "0", true, nil
	case NullKind:
		return "", false, nil
	}
	return "", false, failf("Prompt-Pfad ist kein Text: %s", string(Dump(path)))
}

// PromptShow entspricht prompts.show: der Rohtext des Prompts.
func PromptShow(db *store.DB, d *Data, expansion *Expansion, name, team string) (string, error) {
	path, err := d.resolvePrompt(expansion, name, team)
	if err != nil {
		return "", err
	}
	text, found, err := db.PromptGet(path)
	if err != nil {
		return "", err
	}
	if !found {
		return "", failf("Prompt fehlt: %s", path)
	}
	return text, nil
}

// resolvePrompt entspricht prompts._resolve.
func (d *Data) resolvePrompt(expansion *Expansion, name, team string) (string, error) {
	value := strings.TrimSpace(name)
	if value == "" {
		return "", &Error{Msg: "Prompt-Name fehlt"}
	}
	if value == OrchestratorPrompt {
		entry, found, err := d.TeamEntry(team)
		if err != nil {
			return "", err
		}
		if found {
			return orchestratorConfig(entry).Prompt, nil
		}
		return expansion.Orchestrator.Prompt, nil
	}
	if value == PreamblePrompt {
		return PreamblePath, nil
	}
	agents := d.PromptAgents(expansion)
	for _, entry := range agents {
		if !entry.IsObject() {
			return "", failf("Roster: Agent für Prompts ist kein JSON-Objekt")
		}
		if equalValues(entry.Obj.GetOr("name"), String(value)) {
			return orDefault(entry.Obj.GetOr("prompt"), "prompts/"+value+".md")
		}
	}
	known := []string{OrchestratorPrompt, PreamblePrompt}
	for _, entry := range agents {
		if !entry.IsObject() {
			continue
		}
		candidate := entry.Obj.GetOr("name")
		if !candidate.Truthy() {
			continue
		}
		text, err := candidate.PyStr()
		if err != nil {
			return "", err
		}
		known = append(known, text)
	}
	return "", failf("Unbekannter Prompt „%s“; vorhanden: %s", value, strings.Join(known, ", "))
}

// TeamEntry entspricht prompts._team_entry.
func (d *Data) TeamEntry(team string) (Value, bool, error) {
	if team == "" {
		return Value{}, false, nil
	}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		name, err := entry.Obj.GetOr("name").PyStr()
		if err != nil {
			return Value{}, false, err
		}
		if name == team {
			return entry, true, nil
		}
	}
	known := []string{}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		candidate := entry.Obj.GetOr("name")
		if !candidate.Truthy() {
			continue
		}
		text, err := candidate.PyStr()
		if err != nil {
			return Value{}, false, err
		}
		known = append(known, text)
	}
	if len(known) == 0 {
		known = []string{"keins"}
	}
	return Value{}, false, failf("Unbekanntes Team: %s (vorhanden: %s)", team, strings.Join(known, ", "))
}

// DefaultTemplateOrder ist die feste Reihenfolge der Standardvorlagen.
var DefaultTemplateOrder = []string{"bug", "feature", "refactor", "chore"}

var templateNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// TemplateEntries entspricht templates.entries.
func TemplateEntries(db *store.DB) ([]Value, error) {
	names, err := db.TemplateNames()
	if err != nil {
		return nil, err
	}
	rows := []Value{}
	for _, name := range names {
		raw := ""
		if text, found, err := db.TemplateGet(name); err != nil {
			return nil, err
		} else if found {
			raw = text
		}
		rows = append(rows, Fields(
			"name", String(name),
			"path", String(name),
			"bytes", Integer(len(raw)),
		))
	}
	sort.SliceStable(rows, func(left, right int) bool {
		leftRank, leftIndex := templateRank(rows[left].Obj.At("name").Text)
		rightRank, rightIndex := templateRank(rows[right].Obj.At("name").Text)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if leftIndex != rightIndex {
			return leftIndex < rightIndex
		}
		return rows[left].Obj.At("name").Text < rows[right].Obj.At("name").Text
	})
	return rows, nil
}

func templateRank(name string) (rank, index int) {
	for position, candidate := range DefaultTemplateOrder {
		if name == candidate {
			return 0, position
		}
	}
	return 1, 0
}

// TemplateShow entspricht templates.show.
func TemplateShow(db *store.DB, name string) (string, error) {
	value := strings.TrimSpace(name)
	if !templateNamePattern.MatchString(value) {
		return "", failf(
			"Ungültiger Vorlagename: „%s“ (erlaubt: Buchstabe, dann Buchstaben, Ziffern, _ und -)",
			name,
		)
	}
	text, found, err := db.TemplateGet(value)
	if err != nil {
		return "", err
	}
	if found {
		return text, nil
	}
	rows, err := TemplateEntries(db)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", failf("Unbekannte Vorlage „%s“; es gibt keine Vorlagen", value)
	}
	known := make([]string, len(rows))
	for index, row := range rows {
		known[index] = row.Obj.At("name").Text
	}
	return "", failf("Unbekannte Vorlage „%s“; vorhanden: %s", value, strings.Join(known, ", "))
}
