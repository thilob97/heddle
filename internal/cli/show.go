package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/evidence"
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
	card, err := evidence.Load(db, ticket)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		ticket.Set("cost", cost)
		ticket.Set("waits", waits)
		ticket.Set("evidence", card.JSON(row.ID, textField(ticket, "status")))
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
	fmt.Fprint(env.Stdout, withCard(index.TicketText(ticket, children, cost, waits, events), card.Text()))
	return nil
}

// withCard setzt die Abnahmekarte vor den Verlauf; ohne Kriterien bleibt der
// Text unverändert.
func withCard(text, card string) string {
	if card == "" {
		return text
	}
	section := "## Belege\n\n" + card
	if before, after, found := strings.Cut(text, "\n## Verlauf\n"); found {
		return before + "\n" + section + "\n## Verlauf\n" + after
	}
	return strings.TrimRight(text, "\n") + "\n\n" + section
}

// asUserError macht aus einem erwarteten Ablagefehler den CLI-Fehler.
func asUserError(err error) error {
	var fault store.UserError
	if errors.As(err, &fault) {
		return UserError{fault.Msg}
	}
	return err
}
