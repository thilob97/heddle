package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("list", cmdList) }

// cmdList: `list [--status S] [--team NAME] [--tree] [--json]`.
func cmdList(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--tree", "--json"},
		values: []string{"--status", "--team"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	status, filter := p.values["--status"]
	if filter && !slices.Contains(store.Statuses, status) {
		return UserError{fmt.Sprintf("Unbekannter Status %s; erlaubt: %s", status, strings.Join(store.Statuses, ", "))}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	tickets, err := db.Tickets()
	if err != nil {
		return err
	}
	if filter {
		tickets = slices.DeleteFunc(tickets, func(t store.Ticket) bool { return t.Status != status })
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
		tickets = slices.DeleteFunc(tickets, func(t store.Ticket) bool {
			return names[t.ID] != team
		})
	}
	if p.switches["--json"] {
		return listJSON(db, tickets, env)
	}
	if p.switches["--tree"] {
		fmt.Fprintln(env.Stdout, ticketTree(tickets))
		return nil
	}
	for _, t := range tickets {
		fmt.Fprintln(env.Stdout, ticketLine(t))
	}
	return nil
}

// ticketLine entspricht render.ticket_line: ID, Status, Zuständig, Titel.
func ticketLine(t store.Ticket) string {
	assignee := t.Assignee
	if assignee == "" {
		assignee = "—"
	}
	return fmt.Sprintf("%-6s %-8s %-10s %s", t.ID, t.Status, assignee, t.Title)
}

// ticketTree entspricht render.ticket_tree: Kinder eingerückt unter ihrem
// Eltern-Ticket, Waisen und Zyklen am Ende flach.
func ticketTree(tickets []store.Ticket) string {
	byParent := map[string][]store.Ticket{}
	present := map[string]bool{}
	for _, t := range tickets {
		byParent[t.Parent] = append(byParent[t.Parent], t)
		present[t.ID] = true
	}
	seen := map[string]bool{}
	var lines []string
	var walk func(t store.Ticket, depth int)
	walk = func(t store.Ticket, depth int) {
		if seen[t.ID] {
			return
		}
		seen[t.ID] = true
		lines = append(lines, strings.Repeat("  ", depth)+ticketLine(t))
		for _, child := range byParent[t.ID] {
			walk(child, depth+1)
		}
	}
	for _, t := range tickets {
		if t.Parent != "" && present[t.Parent] {
			continue
		}
		walk(t, 0)
	}
	for _, t := range tickets {
		walk(t, 0)
	}
	return strings.Join(lines, "\n")
}
