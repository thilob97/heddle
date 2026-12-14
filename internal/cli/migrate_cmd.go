// `migrate`: eine frische Datenbank im aktuellen Schema anlegen, eine
// bestehende über die Migrationen hochziehen und den Stand melden. Jeder
// andere Befehl zieht eine alte Ablage ebenfalls hoch (bootstrap.Ensure);
// `migrate` zeigt dazu, was geschehen ist.
package cli

import (
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("migrate", cmdMigrate)
}

func cmdMigrate(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	report, err := bootstrap.Migrate()
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := jsonv.Marshal(jsonv.New().
			Set("status", report.Status).
			Set("db", report.DB).
			Set("schema", report.Schema).
			Set("from", report.From).
			Set("applied", migrationList(report.Applied)).
			Set("backup", nullableText(report.Backup)).
			Set("history", migrationList(report.History)))
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(text))
		return nil
	}
	fmt.Fprint(env.Stdout, migrateText(report))
	return nil
}

func migrateText(report store.MigrateReport) string {
	if report.Status == "created" {
		return "Datenbank angelegt: " + report.DB + "\n"
	}
	if report.Status == "migrated" {
		var out strings.Builder
		fmt.Fprintf(&out, "Datenbank migriert: %s (Schema %d → %d)\n", report.DB, report.From, report.Schema)
		for _, step := range report.Applied {
			fmt.Fprintf(&out, "  %d %s: %s\n", step.Version, step.Name, step.Note)
		}
		if report.Backup != "" {
			fmt.Fprintf(&out, "Sicherung: %s\n", report.Backup)
		}
		return out.String()
	}
	return "Datenbank ist aktuell: " + report.DB + "\n"
}

func migrationList(steps []store.AppliedMigration) jsonv.Array {
	out := jsonv.Array{}
	for _, step := range steps {
		out = append(out, jsonv.New().
			Set("version", int64(step.Version)).
			Set("name", step.Name).
			Set("note", step.Note).
			Set("at", step.At))
	}
	return out
}

func nullableText(text string) any {
	if text == "" {
		return nil
	}
	return text
}
