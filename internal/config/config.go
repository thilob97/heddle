// Package config schreibt den Roster: jede Änderung läuft unter der Sperre,
// schreibt das Roster-JSON in die Tabelle `config`, lässt unbekannte Felder
// stehen, hängt ein `config`-Ereignis an und baut das Lesemodell `index` neu.
package config

import (
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// TEMPLATE ist der Rollenprompt, den ein neuer Agent ohne --prompt-text
// bekommt.
const TEMPLATE = `# {name}

Rolle: {role}.

Lies dein Ticket mit ` + "`heddle show <ID>`" + `. Antworte im Ticket mit
` + "`heddle comment <ID> --from {name} \"…\"`" + ` und tagge, wen du brauchst. Neue Arbeit
ist ein neues Ticket mit ` + "`--blocked-by`" + `, keine Nachricht.
`

func failf(format string, args ...any) error {
	return &roster.Error{Msg: fmt.Sprintf(format, args...)}
}

// Load liest den Roster. Fehlt er oder ist er unlesbar, kommen die Fehler
// unverändert zurück.
func Load(db *store.DB) (*roster.Data, error) {
	return rawLoad(db)
}

// rawLoad liest den Roster ohne weitere Umformung.
func rawLoad(db *store.DB) (*roster.Data, error) {
	raw, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, failf("Roster fehlt: heddle.db/config.roster; heddle roster init anlegen")
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		return nil, failf("Roster in heddle.db ist kein gültiges JSON: %s", err.Error())
	}
	if !value.IsObject() {
		return nil, failf("Roster in heddle.db ist kein JSON-Objekt")
	}
	return roster.NewData(value.Obj), nil
}

// Update entspricht dem Muster von cli.cmd_team & Co: Roster unter der Sperre
// lesen, ändern und festschreiben.
func Update(db *store.DB, actor string, change func(tx *store.Tx, data *roster.Data) (string, error)) error {
	return db.Locked(func(tx *store.Tx) error {
		data, err := Load(db)
		if err != nil {
			return err
		}
		text, err := change(tx, data)
		if err != nil {
			return err
		}
		return commit(db, tx, data, actor, text)
	})
}

// commit entspricht config._commit: Roster, Ereignis und Lesemodell.
func commit(db *store.DB, tx *store.Tx, data *roster.Data, actor, text string) error {
	raw, err := rosterJSON(data)
	if err != nil {
		return err
	}
	if _, err := db.ConfigSet(tx, store.RosterKey, raw); err != nil {
		return err
	}
	if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "", text, ""); err != nil {
		return err
	}
	return rebuildIndex(db, tx)
}

// rosterJSON entspricht `json.dumps(data, ensure_ascii=False, indent=2) + "\n"`.
func rosterJSON(data *roster.Data) (string, error) {
	raw, err := pyjson.MarshalString(pyjson.ObjectValue(data.Root()))
	if err != nil {
		return "", err
	}
	return raw + "\n", nil
}

// rebuildIndex entspricht `index.rebuild()` samt dem Schreiben am Ende der
// Transaktion: Lesemodell `index` und ein weiterer `meta.rev`-Schritt.
func rebuildIndex(db *store.DB, tx *store.Tx) error {
	payload, err := index.Build(db)
	if err != nil {
		return err
	}
	line, err := pyjson.MarshalLine(payload)
	if err != nil {
		return err
	}
	if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, line); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}

// syncDerived spiegelt die abgeleiteten Felder aus dem ersten Team und
// erhält Zusatzfelder.
func syncDerived(data *roster.Data) error {
	if _, ok := data.FirstTeam(); !ok {
		return nil
	}
	expanded, err := data.Expansion()
	if err != nil {
		return err
	}
	agents := make([]roster.Value, len(expanded.Agents))
	for index, row := range expanded.Agents {
		if !row.IsObject() {
			return failf("Roster: Agent ist kein JSON-Objekt")
		}
		filtered := roster.NewObject()
		for _, key := range row.Obj.Keys() {
			if key == "teams" {
				continue
			}
			value, _ := row.Obj.Get(key)
			filtered.Set(key, value)
		}
		agents[index] = roster.ObjectValue(filtered)
	}
	root := data.Root()
	root.Set("agents", roster.List(agents))
	root.Set("reviewer", roster.String(expanded.Reviewer))
	root.Set("max_sessions", roster.Integer(expanded.MaxSessions))
	root.Set(roster.GlobalKey, roster.Integer(expanded.MaxSessionsTotal))
	orchestrator := roster.OrchestratorObject(root)
	orchestrator.Set("argv", roster.StringList(expanded.Orchestrator.Argv))
	orchestrator.Set("prompt", roster.String(expanded.Orchestrator.Prompt))
	return nil
}

// blueprints entspricht config._blueprints.
func blueprints(data *roster.Data) ([]roster.Value, error) {
	entries := data.Root().GetOr("blueprints")
	if !entries.IsList() {
		return nil, failf("Roster: „blueprints“ ist keine Liste")
	}
	return entries.Items, nil
}

// teamEntries entspricht config._team_entries.
func teamEntries(data *roster.Data) ([]roster.Value, error) {
	entries := data.Root().GetOr("teams")
	if !entries.IsList() {
		return nil, failf("Roster: „teams“ ist keine Liste")
	}
	return entries.Items, nil
}

// setList schreibt eine Liste zurück und erhält die Position des Schlüssels.
func setList(root *roster.Object, key string, items []roster.Value) {
	root.Set(key, roster.List(items))
}

// blueprintTeams entspricht config._blueprint_teams.
func blueprintTeams(data *roster.Data, name string) ([]string, error) {
	entries, err := teamEntries(data)
	if err != nil {
		return nil, err
	}
	used := []string{}
	for _, teamEntry := range entries {
		if !teamEntry.IsObject() {
			continue
		}
		for _, member := range teamEntry.Obj.GetOr("members").ItemsOrNil() {
			if !member.IsObject() {
				continue
			}
			value, ok := member.Obj.Get("blueprint")
			if !ok || value.Kind != roster.StringKind || value.Text != name {
				continue
			}
			teamName, err := stringValue(teamEntry.Obj.GetOr("name"))
			if err != nil {
				return nil, err
			}
			used = append(used, teamName)
			break
		}
	}
	return used, nil
}

// stringValue entspricht `str(wert or "")`.
func stringValue(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "", nil
	}
	return value.PyStr()
}

// requiredText entspricht `str(wert)` für Pflichtfelder.
func requiredText(value roster.Value) (string, error) { return value.PyStr() }

// rootOrchestrator liefert das Orchestrator-Objekt auf oberster Ebene.
func rootOrchestrator(data *roster.Data) *roster.Object {
	raw := data.Root().GetOr("orchestrator")
	if raw.IsObject() {
		return raw.Obj
	}
	return nil
}

// joinChanges verbindet die Änderungen wie ", ".join(changes).
func joinChanges(changes []string) string { return strings.Join(changes, ", ") }
