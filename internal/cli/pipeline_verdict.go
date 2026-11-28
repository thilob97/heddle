// `verdict`: das Urteil des Prüfers auf den HEAD schreiben. Nativ nur, wenn
// niemand geweckt werden müsste (Urteil pass ohne Zuständigen); jedes Urteil,
// das jemanden weckt, bleibt bei der Python-CLI.
package cli

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("verdict", cmdVerdict)
}

// cmdVerdict entspricht cli.cmd_verdict auf dem Pfad ohne Wecken.
func cmdVerdict(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from", "--head"}})
	if err != nil || len(p.rest) != 3 {
		return errDelegate
	}
	rawActor, ok := p.values["--from"]
	if !ok {
		return errDelegate
	}
	actor := strings.TrimSpace(rawActor)
	if actor == "" {
		return UserError{"--from NAME fehlt: wer schreibt?"}
	}
	state := p.rest[1]
	if state != "pass" && state != "fail" {
		return errDelegate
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
	// Python lädt den Roster vor der Sperre; Fehler bleiben seine.
	if _, err := roster.Load(db); err != nil {
		return rosterUserError(err)
	}
	shell, err := loadShell(db, id)
	if err != nil {
		return err
	}
	if shell.worktree == "" {
		return UserError{fmt.Sprintf(
			"%s: ohne Worktree gibt es keinen HEAD für das Urteil", shell.id)}
	}
	if state == "fail" || shell.assignee != "" {
		// Dieses Urteil weckt den Zuständigen oder den Orchestrator.
		return errDelegate
	}
	head, err := verdictHead(shell, p.values["--head"])
	if err != nil {
		return err
	}
	// Ab hier schreibt der Befehl nur noch in die Ablage.
	err = db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, shell.id)
		if err != nil {
			return err
		}
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		fresh.Set("verdict", pyjson.New().
			Set("state", state).
			Set("by", actor).
			Set("head", head).
			Set("at", at).
			Set("summary", summary))
		if err := db.AppendEvent(tx, "verdict", shell.id, actor, "", state+": "+summary, ""); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, fresh, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{shell.id})
	})
	if err != nil {
		return asUserError(err)
	}
	fmt.Fprintf(env.Stdout, "%s: Urteil %s auf HEAD %s\n", shell.id, state, short(head))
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
	cmd := exec.Command("git", args...)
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
