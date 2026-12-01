package cli

// `subagents [ID] [--json]`: interne Subagenten laufender Sessions als Baum.

import (
	"fmt"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/subagents"
)

func init() { register("subagents", cmdSubagents) }

// cmdSubagents: `subagents [ID] [--json]` zeigt die Subagenten laufender
// Sessions; ein optionales Ticket begrenzt die Ausgabe. Es wird nichts
// gesperrt und nichts geschrieben.
func cmdSubagents(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 1 {
		return errUsage
	}
	filter := ""
	if len(p.rest) == 1 {
		filter = p.rest[0]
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
	entries, err := subagents.List(db, now, filter)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(subagents.EntriesJSON(entries))
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	var out strings.Builder
	for _, entry := range entries {
		ticket := "—"
		if entry.Ticket != nil {
			ticket = *entry.Ticket
		}
		fmt.Fprintf(&out, "%s  %s  %s  %s  %s\n",
			ticket, orDash(entry.Team), orDash(entry.Agent),
			entry.Session, orDash(entry.Program))
		if len(entry.Subagents) == 0 {
			out.WriteString("  (keine Subagenten)\n")
			continue
		}
		writeSubagentNodes(&out, entry.Subagents, "  ")
	}
	_, err = env.Stdout.Write([]byte(out.String()))
	return err
}

// writeSubagentNodes schreibt den eingerückten Baum.
func writeSubagentNodes(out *strings.Builder, nodes []*subagents.Node, indent string) {
	for _, node := range nodes {
		line := indent + node.Name + " [" + node.Status + "] " + subagentTime(node)
		if node.Summary != nil {
			line += "  " + *node.Summary
		}
		out.WriteString(line + "\n")
		writeSubagentNodes(out, node.Children, indent+"  ")
	}
}

// subagentTime zeigt das Ende, sonst die letzte Änderung.
func subagentTime(node *subagents.Node) string {
	stamp := node.UpdatedAt
	if node.EndedAt != nil {
		stamp = *node.EndedAt
	}
	if stamp == 0 {
		return "—"
	}
	return time.UnixMilli(stamp).Format("2006-01-02 15:04")
}
