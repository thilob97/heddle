// `tui`: Terminal-Oberfläche für Posteingang, Tickets und Board.
package cli

import (
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/tui"
)

func init() { register("tui", cmdTUI) }

// cmdTUI: `tui [--from NAME]` öffnet die Terminal-Oberfläche. Gelesen wird
// ohne Sperre aus den Lesemodellen; schreibende Aktionen ruft die Oberfläche
// als eigenen heddle-Aufruf auf.
func cmdTUI(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "mensch"
	}
	if err := bootstrap.Ensure(); err != nil {
		return err
	}
	db, err := store.Open()
	if err != nil {
		return err
	}
	defer db.Close()

	source := tui.NewStoreSource(db)
	runner := &tui.Runner{Bin: selfpath.Executable(), Actor: actor}
	return tui.Run(tui.Options{
		Source:   source,
		Executor: runner,
		In:       os.Stdin,
		Out:      env.Stdout,
	})
}
