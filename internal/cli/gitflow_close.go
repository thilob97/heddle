// `close` und `drop`: ein Ticket abschließen, dessen Arbeit schon auf der
// Basis liegt, oder es verwerfen.
package cli

import (
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("close", cmdClose)
	register("drop", cmdDrop)
}

// cmdClose schließt ein Ticket mit Commit-Hash, optionaler Notiz und Akteur.
func cmdClose(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--commit", "--note", "--from"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	sha, ok := p.values["--commit"]
	if !ok {
		return errUsage
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "mensch"
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return ticketError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return err
	}
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return ticketError(err)
	}
	id := textField(ticket, "id")
	rev, err := ticketRevision(ticket)
	if err != nil {
		return err
	}
	status := textField(ticket, "status")
	if status == "done" || status == "dropped" {
		fmt.Fprintf(env.Stdout, "%s: bereits %s\n", id, status)
		return nil
	}
	repo := textField(ticket, "repo")
	top := ""
	if repo != "" {
		top = gitflow.Toplevel(repo)
	}
	if top == "" {
		return UserError{fmt.Sprintf("%s: kein Git-Repository am Ticket", id)}
	}
	base := textField(ticket, "base")
	if base == "" {
		base = gitflow.BaseBranch(top)
	}
	ref, err := gitflow.BaseRef(top, base)
	if err != nil {
		return gitflowError(err)
	}
	commit, err := gitflow.RevParse(top, sha)
	if err != nil {
		return gitflowError(err)
	}
	if !gitflow.IsAncestor(top, commit, ref) {
		return UserError{fmt.Sprintf(
			"%s: Commit %s liegt nicht auf %s; erst mergen, dann abschließen",
			id, short(commit), base)}
	}
	branch := textField(ticket, "branch")
	if branch != "" && gitflow.BranchExists(top, branch) {
		extra, err := gitflow.CommitCount(top, ref, branch)
		if err != nil {
			return gitflowError(err)
		}
		if extra > 0 {
			return UserError{fmt.Sprintf(
				"%s: %s hat noch %d Commit(s) über %s; nicht abgeschlossen",
				id, branch, extra, base)}
		}
	}
	events := []ticketEvent{}
	ended := []string{}
	if branch != "" {
		ended, err = acceptClean(ticket, top, branch, "if-present")
	} else {
		ended, err = endSessions(ticket)
		if err == nil {
			stopPreview(id)
		}
	}
	if err != nil {
		return gitflowError(err)
	}
	ticket.Set("status", "done")
	ticket = withoutKey(ticket, "stall")
	ticket.Set("waiting", jsonv.Array{})
	note := strings.TrimSpace(p.values["--note"])
	text := "Abgeschlossen: Arbeit liegt auf " + base + " @ " + short(commit)
	if note != "" {
		text += " – " + note
	}
	if err := stageComment(ticket, actor, text, known, &events); err != nil {
		return err
	}
	stageEvent(&events, "accept", id, actor, "", base+" @ "+short(commit), "")
	if _, err := commitTicketEvents(db, ticket, rev, &events); err != nil {
		return ticketError(err)
	}
	suffix := ""
	if len(ended) > 0 {
		suffix = fmt.Sprintf("; %d Session(s) beendet", len(ended))
	}
	fmt.Fprintf(env.Stdout, "%s: abgeschlossen (%s @ %s)%s\n",
		id, base, short(commit), suffix)
	return autostartUnblocked(db, id, env)
}

// cmdDrop verwirft ein Ticket mit Akteur und Grund.
func cmdDrop(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 {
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
	reason := strings.TrimSpace(p.rest[1])
	if reason == "" {
		return UserError{"Der Grund ist leer"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return ticketError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return err
	}
	var id string
	var ended []string
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, p.rest[0])
		if err != nil {
			return err
		}
		id = textField(ticket, "id")
		if textField(ticket, "status") == "done" {
			return UserError{fmt.Sprintf("%s ist fertig und kann nicht verworfen werden", id)}
		}
		ticket.Set("status", "dropped")
		ticket = withoutKey(ticket, "stall")
		ticket.Set("waiting", jsonv.Array{})
		if err := lifecycle.AddCommentWithMentions(db, tx, ticket, actor, reason,
			wake.Mentions(reason, known)); err != nil {
			return err
		}
		ended, err = endSessions(ticket)
		if err != nil {
			return err
		}
		stopPreview(id)
		if err := db.AppendEvent(tx, "drop", id, actor, "", reason, ""); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return ticketError(err)
	}
	suffix := ""
	if len(ended) > 0 {
		suffix = fmt.Sprintf("; %d Session(s) beendet", len(ended))
	}
	fmt.Fprintf(env.Stdout, "%s: verworfen%s; der Worktree bleibt\n", id, suffix)
	return nil
}
