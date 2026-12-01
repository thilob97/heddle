package cli

import (
	"errors"
	"fmt"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/subagents"
)

func init() { register("show", cmdShow) }

// cmdShow: `show ID [--json]` zeigt ein Ticket.
func cmdShow(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	row, err := db.TicketData(p.rest[0])
	if err != nil {
		return asUserError(err)
	}
	ticket, err := index.Ticket(row)
	if err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	cost := index.Collect(ticket, now)
	events, err := db.EventRowsFor(row.ID)
	if err != nil {
		return err
	}
	reviewer, err := index.Reviewer(db)
	if err != nil {
		return err
	}
	waits := index.Waits(ticket, events, reviewer, now)
	if p.switches["--json"] {
		ticket.Set("cost", cost)
		ticket.Set("waits", waits)
		subagents.AttachSessions(db, ticket, now)
		text, err := jsonv.MarshalString(ticket)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}

	rows, err := db.AllTicketData()
	if err != nil {
		return err
	}
	all := make([]*jsonv.Object, 0, len(rows))
	for _, item := range rows {
		child, err := index.Ticket(item)
		if err != nil {
			return err
		}
		all = append(all, child)
	}
	children := index.ChildrenOf(all, row.ID)
	fmt.Fprint(env.Stdout, index.TicketText(ticket, children, cost, waits, events))
	return nil
}

// asUserError macht aus einem erwarteten Ablagefehler den CLI-Fehler.
func asUserError(err error) error {
	var fault store.UserError
	if errors.As(err, &fault) {
		return UserError{fault.Msg}
	}
	return err
}
