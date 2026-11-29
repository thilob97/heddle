// `migrate`: Altdaten in die SQLite-Datenbank übernehmen und den Bericht
// zeigen. Der Befehl legt selbst keine leere Datenbank an; er meldet
// `empty`, wenn es nichts zu übernehmen gibt.
package cli

import (
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("migrate", cmdMigrate)
}

// migrateLabels sind die Zeilen des Textberichts aus cli._MIGRATE_LABELS.
var migrateLabels = [][2]string{
	{"tickets", "Tickets"},
	{"comments", "Kommentare"},
	{"sessions", "Sessions"},
	{"events", "Ereignisse"},
	{"attachments", "Anhänge"},
	{"counter", "Zähler"},
}

// cmdMigrate entspricht cli.cmd_migrate.
func cmdMigrate(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	report, err := bootstrap.Migrate(false)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := pyjson.Marshal(report.Object())
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(text))
	} else {
		fmt.Fprint(env.Stdout, migrateText(report))
	}
	if report.Status == "failed" {
		return ExitError{Code: 1}
	}
	return nil
}

// migrateText entspricht cli._migrate_text.
func migrateText(report store.MigrateReport) string {
	switch report.Status {
	case "empty":
		return "Keine Altdaten: nichts zu migrieren.\n"
	case "already":
		return "Datenbank ist aktuell: " + report.DB + "\n"
	case "failed":
		detail := report.Error
		if detail == "" {
			detail = "unbekannter Fehler"
		}
		return "Migration fehlgeschlagen: " + detail +
			"; Altdaten bleiben unverändert unter " + report.Legacy + "\n"
	case "upgraded":
		out := "Datenbank aktualisiert: " + report.DB + "\n"
		if report.Adopted {
			out += "  Datenbankdatei übernommen: fabric.db → heddle.db\n"
		}
		if report.SchemaTo > report.SchemaFrom {
			out += fmt.Sprintf("  Schema %d → %d\n", report.SchemaFrom, report.SchemaTo)
		}
		if len(report.Upgraded) > 0 {
			out += "  Altdateien übernommen: " + strings.Join(report.Upgraded, ", ") + "\n"
		}
		return out
	}
	counts := func(value store.MigrateCounts) map[string]int64 {
		return map[string]int64{
			"tickets": int64(value.Tickets), "comments": int64(value.Comments),
			"sessions": int64(value.Sessions), "events": int64(value.Events),
			"attachments": int64(value.Attachments), "counter": value.Counter,
		}
	}
	oldCounts := counts(report.Old)
	newCounts := counts(report.New)
	out := "Datenbank: " + report.DB + "\n"
	if report.Adopted {
		out += "Datenbankdatei übernommen: fabric.db → heddle.db\n"
	}
	if report.SchemaTo > report.SchemaFrom {
		out += fmt.Sprintf("Schema %d → %d\n", report.SchemaFrom, report.SchemaTo)
	}
	out += "Altdaten nach " + report.Legacy + " verschoben:\n"
	for _, path := range report.Moved {
		out += "  - " + path + "\n"
	}
	out += "Übernommen:\n"
	for _, label := range migrateLabels {
		out += fmt.Sprintf("  %s: %d → %d\n",
			label[1], oldCounts[label[0]], newCounts[label[0]])
	}
	if report.SkippedEvents != 0 {
		out += fmt.Sprintf("  Übersprungene Ereignisse: %d\n", report.SkippedEvents)
	}
	return out
}
