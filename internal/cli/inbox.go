package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
)

func init() { register("inbox", cmdInbox) }

// cmdInbox: `inbox [--team NAME] [--json]` zeigt den Eingang, optional je Team.
func cmdInbox(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--team"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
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
	if team, ok := p.values["--team"]; ok {
		data, err := roster.Load(db)
		if err != nil {
			return rosterUserError(err)
		}
		if err := checkTeam(data, team); err != nil {
			return err
		}
		names, err := teamNamesByTicket(db, data)
		if err != nil {
			return err
		}
		kept := make(jsonv.Array, 0, len(entries))
		for _, value := range entries {
			entry, ok := value.(*jsonv.Object)
			if !ok {
				continue
			}
			id, ok := entryTicketID(entry)
			if !ok || names[id] != team {
				continue
			}
			kept = append(kept, entry)
		}
		entries = kept
	}
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(entries)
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
		fmt.Fprintln(env.Stdout, index.InboxLine(value.(*jsonv.Object)))
	}
	return nil
}
