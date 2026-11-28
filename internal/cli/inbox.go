package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
)

func init() { register("inbox", cmdInbox) }

// cmdInbox: `inbox [--json]` – wie cli.cmd_inbox. `--team` filtert über den
// Roster und bleibt bis zu dessen Übernahme bei der Python-CLI.
func cmdInbox(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--team"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	if _, ok := p.values["--team"]; ok {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	entries, err := index.Inbox(db, now)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := pyjson.MarshalString(entries)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(entries) == 0 {
		fmt.Fprintln(env.Stdout, "Inbox ist leer")
		return nil
	}
	for _, value := range entries {
		fmt.Fprintln(env.Stdout, index.InboxLine(value.(*pyjson.Object)))
	}
	return nil
}
