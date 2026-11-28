package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// listJSON entspricht cmd_list mit `--json`: je Ticket ein index.entry.
// `tickets` ist bereits gefiltert und sortiert.
func listJSON(db *store.DB, tickets []store.Ticket, env Env) error {
	rows, err := db.AllTicketData()
	if err != nil {
		return err
	}
	byID := make(map[string]*pyjson.Object, len(rows))
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return err
		}
		byID[row.ID] = ticket
	}
	reviewer, err := index.Reviewer(db)
	if err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	entries := make(pyjson.Array, 0, len(tickets))
	for _, ticket := range tickets {
		full := byID[ticket.ID]
		if full == nil {
			continue
		}
		events, err := db.EventRowsFor(ticket.ID)
		if err != nil {
			return err
		}
		waits := index.Waits(full, events, reviewer, now)
		entries = append(entries, index.Entry(full, waits, "", ""))
	}
	text, err := pyjson.MarshalString(entries)
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, text)
	return nil
}
