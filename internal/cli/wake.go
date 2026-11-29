// `wake`, `reject` und die Weckpfade von `new` und `comment` – wie
// cli.cmd_wake, cli.cmd_reject und cli.cmd_new/cmd_comment mit Erwähnungen.
package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("wake", cmdWake)
	register("reject", cmdReject)
}

// parseWake liest `wake ID NAME --from X [--retry] [TEXT]` samt `--`-Rest.
func parseWake(args []string) (id, name, text, from string, retry, ok bool) {
	body, tail := args, []string{}
	for index := range args {
		if args[index] == "--" {
			body, tail = args[:index], args[index+1:]
			break
		}
	}
	positionals := []string{}
	fromSet := false
	for index := 0; index < len(body); index++ {
		token := body[index]
		switch {
		case token == "--from":
			if index+1 >= len(body) {
				return "", "", "", "", false, false
			}
			from, fromSet = body[index+1], true
			index++
		case strings.HasPrefix(token, "--from="):
			from, fromSet = strings.TrimPrefix(token, "--from="), true
		case token == "--retry":
			retry = true
		case token == "-h" || token == "--help":
			return "", "", "", "", false, false
		case strings.HasPrefix(token, "-") && token != "-":
			return "", "", "", "", false, false
		default:
			positionals = append(positionals, token)
		}
	}
	positionals = append(positionals, tail...)
	if !fromSet || len(positionals) < 2 || len(positionals) > 3 {
		return "", "", "", "", false, false
	}
	id, name = positionals[0], positionals[1]
	if len(positionals) == 3 {
		text = positionals[2]
	}
	return id, name, text, from, retry, true
}

// cmdWake entspricht cli.cmd_wake.
func cmdWake(args []string, env Env) error {
	id, name, rawText, rawFrom, retry, ok := parseWake(args)
	if !ok {
		return errUsage
	}
	actor := strings.TrimSpace(rawFrom)
	if actor == "" {
		return UserError{Msg: "--from NAME fehlt: wer schreibt?"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	roster, err := wake.LoadRoster(db)
	if err != nil {
		return wakeError(err)
	}
	text := wake.Trim(rawText)
	if text == "" {
		text = "manuell geweckt"
	}
	attempt := 1
	if retry {
		attempt = 2
		wake.SleepRetry()
	}
	results := []wake.Result{}
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		results, err = wake.Process(db, tx, ticket, []string{strings.ToLower(name)},
			actor, text, roster, wake.Options{Attempt: attempt, Direct: retry})
		if err != nil {
			return err
		}
		for _, result := range results {
			head := strings.SplitN(result.Line, " (", 2)[0]
			if head == "geweckt" || head == "gestartet" || head == "an orchestrator" {
				wake.PopStall(ticket)
				break
			}
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return wakeError(err)
	}
	printWakeResults(env, results)
	return nil
}

// printWakeResults entspricht cli._print_wake_results.
func printWakeResults(env Env, results []wake.Result) {
	for _, result := range results {
		fmt.Fprintf(env.Stdout, "@%s: %s\n", result.Name, result.Line)
	}
}

// newWithWake entspricht cmd_new ohne --no-wake: Entwurf anlegen,
// @orchestrator-Kommentar anhängen und den Orchestrator wecken.
func newWithWake(db *store.DB, in lifecycle.NewInput, env Env) (string, error) {
	roster, err := wake.LoadRosterOptional(db)
	if err != nil {
		return "", wakeError(err)
	}
	author := strings.TrimSpace(in.From)
	if author == "" {
		author = "mensch"
	}
	if roster == nil {
		fmt.Fprintln(env.Stderr,
			"Warnung: Roster fehlt (heddle.db/config.roster); @orchestrator wird nicht geweckt")
	}
	return lifecycle.NewWith(db, in, func(tx *store.Tx, ticket *pyjson.Object) error {
		text := "@orchestrator bitte ausformulieren und verteilen"
		if parent, ok := ticket.Get("parent"); ok {
			if parentID, ok := parent.(string); ok && parentID != "" {
				text += " (Unter-Ticket von " + parentID + ")"
			}
		}
		if err := wake.AppendComment(db, tx, ticket, roster, author, text); err != nil {
			return err
		}
		if roster == nil {
			return nil
		}
		_, err := wake.Process(db, tx, ticket, []string{"orchestrator"},
			author, text, roster, wake.Options{})
		return err
	})
}

// runComment entspricht cli.cmd_comment samt Erwähnungen.
func runComment(db *store.DB, rawID, actor, text string, noWake bool, env Env) error {
	if wake.Trim(text) == "" {
		return UserError{Msg: "Der Kommentar ist leer"}
	}
	roster, err := wake.LoadRoster(db)
	if err != nil {
		return wakeError(err)
	}
	results := []wake.Result{}
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, rawID)
		if err != nil {
			return err
		}
		known, err := wake.KnownNames(roster)
		if err != nil {
			return err
		}
		mentions := wake.Mentions(text, known)
		if err := lifecycle.AddCommentWithMentions(db, tx, ticket, actor, text, mentions); err != nil {
			return err
		}
		results, err = wake.Process(db, tx, ticket, mentions, actor, text, roster,
			wake.Options{NoWake: noWake})
		if err != nil {
			return err
		}
		id, err := lifecycle.TicketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return wakeError(err)
	}
	printWakeResults(env, results)
	return nil
}

// cmdReject entspricht cli.cmd_reject: zurückweisen und den Agenten wecken.
func cmdReject(args []string, env Env) error {
	p, err := parseTicket(args, spec{})
	if err != nil || len(p.rest) != 2 {
		return errUsage
	}
	feedback := wake.Trim(p.rest[1])
	if feedback == "" {
		return UserError{Msg: "Das Feedback ist leer"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	roster, err := wake.LoadRoster(db)
	if err != nil {
		return wakeError(err)
	}
	results := []wake.Result{}
	line := ""
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, p.rest[0])
		if err != nil {
			return err
		}
		id, err := lifecycle.TicketText(ticket, "id")
		if err != nil {
			return err
		}
		status, _ := ticket.Get("status")
		statusText, _ := status.(string)
		if statusText != "review" {
			return UserError{Msg: id + ": Zurückweisen nur im Status review (jetzt " +
				statusText + ")"}
		}
		ticket.Set("status", "doing")
		wake.PopStall(ticket)
		if err := wake.AppendComment(db, tx, ticket, roster, "mensch", feedback); err != nil {
			return err
		}
		assignee := ""
		if value, ok := ticket.Get("assignee"); ok && value != nil {
			text, ok := value.(string)
			if !ok {
				return UserError{Msg: "Ticket-Feld assignee ist kein Text"}
			}
			assignee = text
		}
		title, err := lifecycle.TicketText(ticket, "title")
		if err != nil {
			return err
		}
		targets := []string{"orchestrator"}
		if assignee != "" {
			targets = []string{assignee, "orchestrator"}
		}
		messageFor := func(name string) (string, error) {
			if name == "orchestrator" {
				return lessonWakeText(id, title, "Zurückweisung", "mensch", feedback), nil
			}
			return "Ticket " + id + " „" + title + "“: Zurückgewiesen von mensch: „" +
				clipRunes(feedback, 300) + "“. Lies `heddle show " + id + "`, arbeite weiter, " +
				"dann `heddle verify " + id + "` und erneut `heddle handover`.", nil
		}
		results, err = wake.Process(db, tx, ticket, targets, "mensch", feedback, roster,
			wake.Options{MessageFor: messageFor})
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "reject", id, "mensch", "", feedback, ""); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := lifecycle.FinishIDs(db, tx, []string{id}); err != nil {
			return err
		}
		line = id + ": zurückgewiesen, Status doing"
		return nil
	})
	if err != nil {
		return wakeError(err)
	}
	printWakeResults(env, results)
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// lessonWakeText entspricht cli._lesson_wake_text.
func lessonWakeText(id, title, kind, actor, summary string) string {
	return "Ticket " + id + " „" + title + "“: " + kind + " von " + actor + ": " +
		"„" + clipRunes(summary, 300) + "“. Formuliere daraus eine Lehre als einen " +
		"imperativen Satz und schlage sie mit " +
		"`heddle lesson propose " + id + " \"…\"` vor; der Mensch bestätigt sie im Fenster."
}

// clipRunes entspricht `text[:limit]` in Zeichen.
func clipRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// wakeError macht Roster- und hc-Fehler zu „Fehler: …“.
func wakeError(err error) error {
	var hcFault *hc.Error
	if errors.As(err, &hcFault) {
		return UserError{Msg: hcFault.Msg}
	}
	var herdrFault *hc.HerdrError
	if errors.As(err, &herdrFault) {
		return UserError{Msg: herdrFault.Msg}
	}
	return ticketError(err)
}
