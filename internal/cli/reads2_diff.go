package cli

// `diff`: Änderungen des Tickets gegenüber der Basis, Nachweise aus Anhängen
// und Handover-Ereignissen – wie cli.cmd_diff.

import (
	"fmt"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
)

func init() { register("diff", cmdDiff) }

func cmdDiff(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--file"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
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
	if path, ok := p.values["--file"]; ok {
		text, err := reports.DiffFileText(ticket, path)
		if err != nil {
			return reportsUserError(err)
		}
		if p.switches["--json"] {
			payload := pyjson.New().Set("path", path).Set("diff", text)
			line, err := pyjson.MarshalCompact(payload)
			if err != nil {
				return err
			}
			fmt.Fprintln(env.Stdout, string(line))
			return nil
		}
		_, err = fmt.Fprint(env.Stdout, text)
		return err
	}
	result, err := reports.DiffTicket(db, ticket)
	if err != nil {
		return reportsUserError(err)
	}
	if p.switches["--json"] {
		line, err := pyjson.MarshalCompact(result.DiffPayload())
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(line))
		return nil
	}
	head := result.Head
	if len(head) > 7 {
		head = head[:7]
	}
	fmt.Fprintf(env.Stdout, "%s: %s → %s (HEAD %s)\n", result.ID, result.Branch, result.Base, head)
	fmt.Fprintln(env.Stdout, "Dateien:")
	if len(result.Files) == 0 {
		fmt.Fprintln(env.Stdout, "keine")
	}
	for _, file := range result.Files {
		if file.Binary {
			fmt.Fprintf(env.Stdout, "binär %s\n", file.Path)
			continue
		}
		fmt.Fprintf(env.Stdout, "+%d -%d %s\n", file.Added, file.Deleted, file.Path)
	}
	fmt.Fprintln(env.Stdout, "Commits:")
	if len(result.Commits) == 0 {
		fmt.Fprintln(env.Stdout, "keine")
	}
	for _, commit := range result.Commits {
		fmt.Fprintf(env.Stdout, "%s %s (%s)\n", commit.Short, commit.Subject, commit.Author)
	}
	fmt.Fprintln(env.Stdout, "Nachweise:")
	if len(result.Proofs) == 0 {
		fmt.Fprintln(env.Stdout, "keine")
	}
	for _, value := range result.Proofs {
		proof, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		fmt.Fprintf(env.Stdout, "%s %s\n",
			stringField(proof, "name"), stringField(proof, "path"))
	}
	return nil
}
