// `autopilot run --until …`: die interne Schleife des Autopiloten. Sie ruft
// das laufende heddle über `internal/selfpath` auf.
package cli

import (
	"errors"

	"github.com/thilob97/heddle/internal/autopilot"
	"github.com/thilob97/heddle/internal/store"
)

// autopilotRun bedient den run-Zweig: die Autopilot-Schleife bis `--until`.
func autopilotRun(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--until"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	until := "done"
	if value, ok := p.values["--until"]; ok {
		until = value
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	code, err := autopilot.Run(db, until)
	if err != nil {
		return autopilotError(err)
	}
	if code != 0 {
		return ExitError{Code: code}
	}
	return nil
}

// autopilotError übersetzt Bedienfehler in „Fehler: …“.
func autopilotError(err error) error {
	var user store.UserError
	if errors.As(err, &user) {
		return UserError{Msg: user.Msg}
	}
	return err
}
