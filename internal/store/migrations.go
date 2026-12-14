// Migrationen: Eine neue heddle-Version hebt eine bestehende Ablage Schritt
// für Schritt auf ihren Stand. Jeder Schritt erhöht `PRAGMA user_version` um
// eins und darf Schema und Inhalte ändern (etwa mitgelieferte Prompts). Eine
// frische Ablage entsteht dagegen direkt im aktuellen Stand (installEmpty);
// was ein Schritt ändert, muss deshalb auch in schemaStatements bzw.
// freshPrompts stehen. TestMigrationenErgebenFrischeAblage hält beides gleich.
//
// Regeln für neue Schritte:
//   - nur anhängen, nie umnummerieren oder nachträglich ändern;
//   - idempotent und schonend: Inhalte, die der Mensch geändert hat, nicht
//     überschreiben, sondern ergänzen oder stehen lassen;
//   - alles in der übergebenen Transaktion, ohne eigene Sperre.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
)

// BaseSchemaVersion ist die älteste Ablage, die heddle selbst hochziehen
// kann. Ältere Ablagen lehnt es weiterhin ab.
const BaseSchemaVersion = 5

// Migration ist ein Schritt von Version-1 auf Version.
type Migration struct {
	Version int
	Name    string
	// Apply ändert die Ablage in tx und liefert eine kurze Notiz für den
	// Bericht („Abschnitt ergänzt“, „nichts zu tun“ …).
	Apply func(tx *sql.Tx, at int64) (string, error)
}

// Migrations sind alle Schritte in Reihenfolge; der letzte bestimmt
// SchemaVersion.
var Migrations = []Migration{
	{
		Version: 6,
		Name:    "orchestrator-prompt-abnahmekriterien",
		Apply:   migrateOrchestratorPrompt,
	},
}

// AppliedMigration ist ein ausgeführter Schritt im Bericht von `migrate`.
type AppliedMigration struct {
	Version int
	Name    string
	Note    string
	At      int64
}

// migrationMetaKey ist der meta-Schlüssel, unter dem ein Schritt vermerkt wird.
func migrationMetaKey(version int) string {
	return fmt.Sprintf("migration:%04d", version)
}

// pendingFrom liefert die Schritte nach `version`.
func pendingFrom(version int) []Migration {
	out := []Migration{}
	for _, migration := range Migrations {
		if migration.Version > version {
			out = append(out, migration)
		}
	}
	return out
}

// checkVersion meldet, ob eine Ablage dieser Version hochgezogen werden kann.
func checkVersion(path string, version int) error {
	if version > SchemaVersion {
		return fmt.Errorf("%s: Schema %d stammt von einem neueren heddle (dieses kennt bis %d); "+
			"heddle aktualisieren", path, version, SchemaVersion)
	}
	if version < BaseSchemaVersion {
		return fmt.Errorf("%s: Schema %d wird nicht unterstützt (erwartet %d)",
			path, version, SchemaVersion)
	}
	return nil
}

// upgrade hebt die Ablage unter der Dateisperre auf SchemaVersion. Vorher
// legt es eine Sicherung unter `backups/` an. Ist nichts zu tun, bleibt die
// Datei unberührt.
func upgrade(home string) ([]AppliedMigration, string, error) {
	path := dbPath(home)
	version, err := schemaVersionOf(path)
	if err != nil {
		return nil, "", err
	}
	if err := checkVersion(path, version); err != nil {
		return nil, "", err
	}
	if version == SchemaVersion {
		return nil, "", nil
	}
	var applied []AppliedMigration
	backup := ""
	err = withFileLock(home, func() error {
		// Ein anderer Aufruf kann inzwischen migriert haben.
		current, err := schemaVersionOf(path)
		if err != nil {
			return err
		}
		if err := checkVersion(path, current); err != nil {
			return err
		}
		steps := pendingFrom(current)
		if len(steps) == 0 {
			return nil
		}
		conn, err := openPath(path)
		if err != nil {
			return err
		}
		defer conn.Close()
		saved, err := (&DB{SQL: conn, Home: home}).BackupNow()
		if err != nil {
			return fmt.Errorf("Sicherung vor der Migration fehlgeschlagen: %w", err)
		}
		backup = saved
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		tx, err := conn.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, step := range steps {
			note, err := step.Apply(tx, at)
			if err != nil {
				return fmt.Errorf("Migration %d (%s): %w", step.Version, step.Name, err)
			}
			record, err := jsonv.MarshalString(jsonv.New().
				Set("name", step.Name).
				Set("note", note).
				Set("at", at).
				Set("from", current))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(
				"INSERT INTO meta(key,value) VALUES (?,?) "+
					"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
				migrationMetaKey(step.Version), record); err != nil {
				return err
			}
			if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", step.Version)); err != nil {
				return err
			}
			applied = append(applied, AppliedMigration{
				Version: step.Version, Name: step.Name, Note: note, At: at,
			})
		}
		return tx.Commit()
	})
	if err != nil {
		return nil, backup, err
	}
	return applied, backup, nil
}

// MigrationHistory liest die vermerkten Schritte einer Ablage, älteste zuerst.
func MigrationHistory(home string) ([]AppliedMigration, error) {
	path := dbPath(home)
	if _, err := os.Stat(path); err != nil {
		return nil, nil
	}
	conn, err := openPath(path)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.Query("SELECT key, value FROM meta WHERE key LIKE 'migration:%' ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppliedMigration
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		version, err := strconv.Atoi(strings.TrimPrefix(key, "migration:"))
		if err != nil {
			continue
		}
		entry := AppliedMigration{Version: version}
		if parsed, err := jsonv.Parse([]byte(value)); err == nil {
			if object, ok := parsed.(*jsonv.Object); ok {
				entry.Name = metaText(object, "name")
				entry.Note = metaText(object, "note")
				if at, ok := object.Get("at"); ok {
					if number, ok := at.(int64); ok {
						entry.At = number
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func metaText(object *jsonv.Object, key string) string {
	value, _ := object.Get(key)
	text, _ := value.(string)
	return text
}

// ---------- 6: Orchestrator-Prompt kennt die Abnahmekriterien ----------

// orchestratorPromptV5 ist der mitgelieferte Orchestrator-Prompt bis Schema 5.
const orchestratorPromptV5 = "# Orchestrator\n\n" +
	"Du formulierst den Satz des Menschen zu ausführbarer Arbeit um und " +
	"verteilst sie an das Team. Du schreibst keinen Produktcode, du prüfst " +
	"nicht selbst und du nimmst nichts ab: `accept` und `reject` gehören " +
	"dem Menschen. Kein Merge, kein Push.\n\n" +
	"## Lehren\n\n{lessons}\n\n## Kontext\n\n{context}\n"

// orchestratorCriteriaSection ist der Abschnitt, den Schema 6 ergänzt.
const orchestratorCriteriaSection = "## Abnahmekriterien\n\n" +
	"Vor `heddle dispatch` legst du für jeden Punkt unter „## Abnahmekriterien“ " +
	"ein prüfbares Kriterium an: `heddle criterion add ID \"TEXT\" --step NAME " +
	"--from orchestrator`, wenn ein Schritt aus `.fabric/pipeline.json` ihn " +
	"belegt, sonst `--manual` (bestätigt der Mensch). Ohne Kriterien " +
	"verweigert `dispatch` das Verteilen.\n"

// withCriteriaSection fügt den Abschnitt vor „## Lehren“ ein, sonst am Ende.
func withCriteriaSection(text string) string {
	if before, after, found := strings.Cut(text, "\n## Lehren"); found {
		return strings.TrimRight(before, "\n") + "\n\n" + orchestratorCriteriaSection +
			"\n## Lehren" + after
	}
	return strings.TrimRight(text, "\n") + "\n\n" + orchestratorCriteriaSection
}

// orchestratorPromptPaths sind der Standard-Prompt und die Prompts der
// Team-Orchestratoren aus dem Roster.
func orchestratorPromptPaths(tx *sql.Tx) ([]string, error) {
	paths := []string{"prompts/orchestrator.md"}
	var raw sql.NullString
	err := tx.QueryRow("SELECT value FROM config WHERE key=?", RosterKey).Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if !raw.Valid {
		return paths, nil
	}
	parsed, err := jsonv.Parse([]byte(raw.String))
	if err != nil {
		return paths, nil
	}
	root, ok := parsed.(*jsonv.Object)
	if !ok {
		return paths, nil
	}
	add := func(object *jsonv.Object) {
		if object == nil {
			return
		}
		value, _ := object.Get("orchestrator")
		orchestrator, ok := value.(*jsonv.Object)
		if !ok {
			return
		}
		if path := metaText(orchestrator, "prompt"); path != "" {
			for _, known := range paths {
				if known == path {
					return
				}
			}
			paths = append(paths, path)
		}
	}
	add(root)
	teams, _ := root.Get("teams")
	if list, ok := teams.(jsonv.Array); ok {
		for _, item := range list {
			team, _ := item.(*jsonv.Object)
			add(team)
		}
	}
	return paths, nil
}

// migrateOrchestratorPrompt bringt den Orchestrator-Prompts den Abschnitt
// „## Abnahmekriterien“ bei. Der unveränderte Standard-Prompt wird ersetzt,
// eigene Prompts bekommen den Abschnitt ergänzt, vorhandene bleiben.
func migrateOrchestratorPrompt(tx *sql.Tx, at int64) (string, error) {
	paths, err := orchestratorPromptPaths(tx)
	if err != nil {
		return "", err
	}
	notes := []string{}
	for _, path := range paths {
		var text string
		err := tx.QueryRow("SELECT text FROM prompts WHERE path=?", path).Scan(&text)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return "", err
		}
		next := ""
		switch {
		case strings.Contains(text, "## Abnahmekriterien"):
			notes = append(notes, path+" hatte den Abschnitt schon")
			continue
		case text == orchestratorPromptV5:
			next = freshPromptText("prompts/orchestrator.md")
			notes = append(notes, path+" auf den neuen Standard gesetzt")
		default:
			next = withCriteriaSection(text)
			notes = append(notes, path+" um den Abschnitt ergänzt")
		}
		if _, err := tx.Exec("UPDATE prompts SET text=?, updated_at=? WHERE path=?",
			next, at, path); err != nil {
			return "", err
		}
	}
	if len(notes) == 0 {
		return "kein Orchestrator-Prompt in der Ablage", nil
	}
	return strings.Join(notes, "; "), nil
}

// freshPromptText liefert den mitgelieferten Text eines Prompts.
func freshPromptText(path string) string {
	for _, prompt := range freshPrompts {
		if prompt.Path == path {
			return prompt.Text
		}
	}
	return ""
}
