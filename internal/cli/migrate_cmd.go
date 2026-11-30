// `migrate`: eine frische Datenbank im aktuellen Schema anlegen oder den
// Stand der bestehenden melden.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/pyjson"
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
		text, err := pyjson.Marshal(pyjson.New().
			Set("status", report.Status).
			Set("db", report.DB))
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
	return "Datenbank ist aktuell: " + report.DB + "\n"
}
