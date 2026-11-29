// `verdict`: das Urteil des Prüfers auf den HEAD schreiben und je nach Stand
// den Zuständigen oder den Orchestrator wecken.
package cli

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("verdict", cmdVerdict)
}

// cmdVerdict entspricht cli.cmd_verdict.
func cmdVerdict(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from", "--head"}})
	if err != nil || len(p.rest) != 3 {
		return errUsage
	}
	rawActor, ok := p.values["--from"]
	if !ok {
		return errUsage
	}
	actor := strings.TrimSpace(rawActor)
	if actor == "" {
		return UserError{"--from NAME fehlt: wer schreibt?"}
	}
	state := p.rest[1]
	if state != "pass" && state != "fail" {
		return errUsage
	}
	summary := strings.TrimSpace(p.rest[2])
	if summary == "" {
		return UserError{"Die Zusammenfassung des Urteils ist leer"}
	}
	id := p.rest[0]
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRoster(db)
	if err != nil {
		return ticketError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return ticketError(err)
	}
	var results []wake.Result
	var head string
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		worktree := textField(ticket, "worktree")
		if worktree == "" {
			return UserError{fmt.Sprintf(
				"%s: ohne Worktree gibt es keinen HEAD für das Urteil", id)}
		}
		head, err = verdictHead(&ticketShell{ticket: ticket, id: id, worktree: worktree},
			p.values["--head"])
		if err != nil {
			return err
		}
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		ticket.Set("verdict", pyjson.New().
			Set("state", state).
			Set("by", actor).
			Set("head", head).
			Set("at", at).
			Set("summary", summary))
		if err := db.AppendEvent(tx, "verdict", id, actor, "", state+": "+summary, ""); err != nil {
			return err
		}
		assignee := textField(ticket, "assignee")
		if state == "fail" {
			ticket.Set("status", "doing")
			ticket = withoutKey(ticket, "stall")
			waiting := ticketStringArray(ticket, "waiting")
			kept := []string{}
			for _, name := range waiting {
				if strings.ToLower(name) != "mensch" {
					kept = append(kept, name)
				}
			}
			ticket.Set("waiting", ticketStringList(kept))
			if err := lifecycle.AddCommentWithMentions(db, tx, ticket, actor, summary,
				wake.Mentions(summary, known)); err != nil {
				return err
			}
			reviewer := rosterString(data.Root(), "reviewer")
			tail := ""
			if assignee != "" {
				tail = "Lies `heddle show " + id + "`, behebe die Befunde, dann " +
					"`heddle verify " + id + " --from " + assignee + "`"
				if reviewer != "" {
					tail += " und @" + reviewer + " erneut erwähnen."
				} else {
					tail += "."
				}
			}
			title := textField(ticket, "title")
			messageFor := func(name string) (string, error) {
				if name == "orchestrator" {
					return lessonWakeText(id, title, "Urteil fail", actor, summary), nil
				}
				return "Ticket " + id + " „" + title + "“: Urteil fail von " +
					actor + ": „" + prefixRunes(summary, 300) + "“. " + tail, nil
			}
			targets := []string{"orchestrator"}
			if assignee != "" {
				targets = []string{assignee, "orchestrator"}
			}
			results, err = wake.Process(db, tx, ticket, targets, actor, summary, data,
				wake.Options{MessageFor: messageFor})
			if err != nil {
				return err
			}
		} else if assignee != "" {
			title := textField(ticket, "title")
			shortHead := short(head)
			results, err = wake.Process(db, tx, ticket, []string{assignee}, actor, summary,
				data, wake.Options{MessageFor: func(name string) (string, error) {
					return "Ticket " + id + " „" + title + "“: Urteil pass auf HEAD " +
						shortHead + " (von " + actor + "). Wenn deine Checks auf diesem " +
						"HEAD grün sind, übergib mit `heddle handover " + id + " --from " +
						name + " \"…\"`.", nil
				}})
			if err != nil {
				return err
			}
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return ticketError(err)
	}
	printWakeResults(env, results)
	fmt.Fprintf(env.Stdout, "%s: Urteil %s auf HEAD %s\n", id, state, short(head))
	return nil
}

// verdictHead entspricht dem HEAD-Teil von cmd_verdict: Worktree-HEAD lesen
// und den optionalen --head dagegen prüfen.
func verdictHead(shell *ticketShell, givenArg string) (string, error) {
	head := reports.Head(shell.worktree)
	if head == "" {
		return "", UserError{fmt.Sprintf(
			"%s: HEAD des Worktrees %s ist nicht lesbar", shell.id, shell.worktree)}
	}
	givenArg = strings.TrimSpace(givenArg)
	if givenArg == "" {
		return head, nil
	}
	resolved, err := gitQuiet(shell.worktree,
		"rev-parse", "--verify", "--quiet", givenArg+"^{commit}")
	if err != nil {
		return "", err
	}
	if resolved == "" {
		return "", UserError{fmt.Sprintf(
			"%s: --head %s ist kein Commit im Worktree %s", shell.id, givenArg, shell.worktree)}
	}
	if resolved != head {
		return "", UserError{fmt.Sprintf(
			"%s: --head %s passt nicht zum Worktree-HEAD %s; es kam ein neuer Commit "+
				"seit dem Prüfbeginn. Prüfe den neuen HEAD oder buche das Urteil auf %s.",
			shell.id, short(resolved), short(head), short(resolved))}
	}
	return resolved, nil
}

// gitQuiet entspricht git.git ohne Fehlerbehandlung: Ausgabe getrimmt, Exit
// 0 liefert Text, sonst "".
func gitQuiet(cwd string, args ...string) (string, error) {
	cmd := proc.Command("git", args...)
	cmd.Dir = cwd
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if ok := asExit(err, &exitErr); ok {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func asExit(err error, target **exec.ExitError) bool {
	if exitErr, ok := err.(*exec.ExitError); ok {
		*target = exitErr
		return true
	}
	return false
}

// prefixRunes entspricht `text[:limit]` in Zeichen.
func prefixRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
