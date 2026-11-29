// Package config schreibt den Roster, wie fablib/config.py: jede Änderung
// läuft unter der Sperre, schreibt das Roster-JSON in die Tabelle `config`,
// lässt unbekannte Felder stehen, hängt ein `config`-Ereignis an und baut das
// Lesemodell `index` neu. Meldungen und Reihenfolge der Felder sind wortgleich
// mit der Python-CLI.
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

// Load entspricht config._load samt _migrate: den Roster roh lesen und die
// Altform nur im Speicher umschreiben. Fehlt er oder ist er unlesbar, sind
// die Meldungen die der Python-CLI.
func Load(db *store.DB) (*roster.Data, error) {
	data, err := rawLoad(db)
	if err != nil {
		return nil, err
	}
	if err := migrate(data); err != nil {
		return nil, err
	}
	return data, nil
}

// rawLoad entspricht agents.roster_data: der Roster ohne jede Migration.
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

// migrate entspricht config._migrate.
func migrate(data *roster.Data) error {
	root := data.Root()
	for _, key := range []string{"agents", "blueprints"} {
		if value, ok := root.Get(key); ok && value.Kind != roster.NullKind && !value.IsList() {
			return failf("Roster: „%s“ ist keine Liste", key)
		}
	}
	migrated, err := data.Migrate()
	if err != nil {
		return err
	}
	if migrated || data.Migrated() {
		return nil
	}
	if _, ok := root.Get("blueprints"); !ok {
		root.Set("blueprints", roster.List(nil))
	}
	if _, ok := root.Get("agents"); !ok {
		root.Set("agents", roster.List(nil))
	}
	_, err = data.Migrate()
	return err
}

// LoadMigrating entspricht agents.load: den Roster roh lesen und eine fällige
// Migration unter der Sperre festschreiben. Nur `prompt set` braucht das,
// weil die Python-CLI dort zuerst den Roster lädt.
func LoadMigrating(db *store.DB) (*roster.Data, error) {
	data, err := rawLoad(db)
	if err != nil {
		return nil, err
	}
	migrated, err := data.Migrate()
	if err != nil {
		return nil, err
	}
	if migrated {
		result := data
		err = db.Locked(func(tx *store.Tx) error {
			fresh := data
			raw, found, err := db.ConfigGet(store.RosterKey)
			if err != nil {
				return err
			}
			if found {
				value, decodeErr := pyjson.Decode([]byte(raw))
				if decodeErr != nil {
					return failf("Roster in heddle.db ist kein gültiges JSON: %s", decodeErr.Error())
				}
				if !value.IsObject() {
					return failf("Roster in heddle.db ist kein JSON-Objekt")
				}
				fresh = roster.NewData(value.Obj)
			}
			changed, err := fresh.Migrate()
			if err != nil {
				return err
			}
			result = fresh
			if !changed {
				return nil
			}
			return writeRosterAndIndex(db, tx, fresh)
		})
		if err != nil {
			return nil, err
		}
		data = result
	}
	if err := data.EnsureFabrics(); err != nil {
		return nil, err
	}
	return data, nil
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

// writeRosterAndIndex entspricht dem Schreiben der Migration: nur das
// Roster-JSON und das Lesemodell, ohne Ereignis.
func writeRosterAndIndex(db *store.DB, tx *store.Tx, data *roster.Data) error {
	raw, err := rosterJSON(data)
	if err != nil {
		return err
	}
	if _, err := db.ConfigSet(tx, store.RosterKey, raw); err != nil {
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
	if err := ensureMigrated(db, tx); err != nil {
		return err
	}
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

// ensureMigrated entspricht der Migration, die `index.build` über
// agents.load auslöst: Steht die Altform noch im Roster, schreibt sie der
// laufende Vorgang in derselben Transaktion um.
func ensureMigrated(db *store.DB, tx *store.Tx) error {
	raw, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		return failf("Roster in heddle.db ist kein gültiges JSON: %s", err.Error())
	}
	if !value.IsObject() {
		return failf("Roster in heddle.db ist kein JSON-Objekt")
	}
	data := roster.NewData(value.Obj)
	migrated, err := data.Migrate()
	if err != nil {
		return err
	}
	if !migrated {
		return nil
	}
	raw, err = rosterJSON(data)
	if err != nil {
		return err
	}
	// Nur das Roster: Das Lesemodell schreibt der laufende Vorgang am Ende
	// selbst, den `meta.rev`-Schritt zählt config_set wie in Python mit.
	_, err = db.ConfigSet(tx, store.RosterKey, raw)
	return err
}

// syncLegacy entspricht config._sync_legacy: die Legacy-Felder aus dem ersten
// Team spiegeln und Zusatzfelder erhalten.
func syncLegacy(data *roster.Data) error {
	if !data.Migrated() {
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

// orchestratorLegacy entspricht config._legacy_orchestrator.
func orchestratorLegacy(data *roster.Data) *roster.Object {
	raw := data.Root().GetOr("orchestrator")
	if raw.IsObject() {
		return raw.Obj
	}
	return nil
}

// joinChanges verbindet die Änderungen wie ", ".join(changes).
func joinChanges(changes []string) string { return strings.Join(changes, ", ") }
