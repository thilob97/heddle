// `criterion`: Abnahmekriterien eines Tickets festlegen, ändern, entfernen,
// bestätigen und zeigen. Der Orchestrator legt beim Ausformulieren je Punkt
// der Checkliste ein Kriterium an (Pflicht vor `dispatch`), der Mensch darf es
// jederzeit. Umsetzer und Prüfer dürfen Kriterien weder schreiben noch
// manuell bestätigen; entsperren und bestätigen bleibt beim Menschen.
package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() { register("criterion", cmdCriterion) }

// cmdCriterion verteilt auf add, edit, rm, confirm und list.
func cmdCriterion(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "add":
		return criterionAdd(args[1:], env)
	case "edit":
		return criterionEdit(args[1:], env)
	case "rm":
		return criterionRemove(args[1:], env)
	case "confirm":
		return criterionConfirm(args[1:], env)
	case "list":
		return criterionList(args[1:], env)
	}
	return errUsage
}

// criterionAdd: `criterion add ID TEXT (--step NAME | --manual) --from NAME`.
func criterionAdd(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--manual", "--unlock"},
		values:   []string{"--step", "--reason", "--from"},
	})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errUsage
	}
	_, hasStep := p.values["--step"]
	if hasStep == p.switches["--manual"] {
		return UserError{"genau eines von --step NAME oder --manual angeben"}
	}
	text := strings.TrimSpace(p.rest[1])
	if text == "" {
		return UserError{"Kriterium ohne Text"}
	}
	return writeCriteria(p, env, p.rest[0], func(ctx *criteriaWrite) (string, error) {
		criterion := evidence.Criterion{
			ID:   evidence.NextID(ctx.criteria),
			Text: text,
			Rev:  1,
			By:   ctx.actor,
			At:   ctx.now,
		}
		if hasStep {
			step, command, err := resolveStep(ctx.ticket, p.values["--step"])
			if err != nil {
				return "", err
			}
			criterion.Step, criterion.Command = step, command
		} else {
			criterion.Manual = true
		}
		ctx.criteria = append(ctx.criteria, criterion)
		ctx.target = criterion.ID
		return "angelegt: " + text, nil
	})
}

// criterionEdit: `criterion edit ID AC [--text T] [--step NAME | --manual]`.
func criterionEdit(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--manual", "--unlock"},
		values:   []string{"--text", "--step", "--reason", "--from"},
	})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errUsage
	}
	_, hasText := p.values["--text"]
	_, hasStep := p.values["--step"]
	if hasStep && p.switches["--manual"] {
		return UserError{"--step und --manual schließen sich aus"}
	}
	if !hasText && !hasStep && !p.switches["--manual"] {
		return UserError{"Nichts zu ändern: nutze --text, --step oder --manual"}
	}
	criterionID, ok := evidence.NormalizeCriterionID(p.rest[1])
	if !ok {
		return UserError{fmt.Sprintf("Ungültige Kriteriums-ID: %s", p.rest[1])}
	}
	return writeCriteria(p, env, p.rest[0], func(ctx *criteriaWrite) (string, error) {
		position := evidence.Find(ctx.criteria, criterionID)
		if position < 0 {
			return "", UserError{fmt.Sprintf("%s: Kriterium %s gibt es nicht", ctx.id, criterionID)}
		}
		criterion := ctx.criteria[position]
		changed := []string{}
		if hasText {
			value := strings.TrimSpace(p.values["--text"])
			if value == "" {
				return "", UserError{"Kriterium ohne Text"}
			}
			criterion.Text = value
			changed = append(changed, "Text")
		}
		if hasStep {
			step, command, err := resolveStep(ctx.ticket, p.values["--step"])
			if err != nil {
				return "", err
			}
			criterion.Step, criterion.Command, criterion.Manual = step, command, false
			changed = append(changed, "Schritt")
		}
		if p.switches["--manual"] {
			criterion.Step, criterion.Command, criterion.Manual = "", "", true
			changed = append(changed, "manuell")
		}
		// Jede Änderung ist eine neue Fassung; alte Belege zählen nicht mehr.
		criterion.Rev++
		criterion.By = ctx.actor
		criterion.At = ctx.now
		criterion.Confirmed = nil
		ctx.criteria[position] = criterion
		ctx.target = criterion.ID
		return fmt.Sprintf("geändert (%s), rev %d", strings.Join(changed, ", "), criterion.Rev), nil
	})
}

// criterionRemove: `criterion rm ID AC --from NAME`.
func criterionRemove(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--unlock"},
		values:   []string{"--reason", "--from"},
	})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errUsage
	}
	criterionID, ok := evidence.NormalizeCriterionID(p.rest[1])
	if !ok {
		return UserError{fmt.Sprintf("Ungültige Kriteriums-ID: %s", p.rest[1])}
	}
	return writeCriteria(p, env, p.rest[0], func(ctx *criteriaWrite) (string, error) {
		position := evidence.Find(ctx.criteria, criterionID)
		if position < 0 {
			return "", UserError{fmt.Sprintf("%s: Kriterium %s gibt es nicht", ctx.id, criterionID)}
		}
		ctx.criteria = append(ctx.criteria[:position], ctx.criteria[position+1:]...)
		ctx.target = criterionID
		return "entfernt", nil
	})
}

// criterionConfirm: `criterion confirm ID AC --note TEXT --from NAME`
// bestätigt ein manuelles Kriterium auf dem aktuellen HEAD.
func criterionConfirm(args []string, env Env) error {
	p, err := parseTicket(args, spec{values: []string{"--note", "--from"}})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errUsage
	}
	note := strings.TrimSpace(p.values["--note"])
	if note == "" {
		return UserError{"--note TEXT fehlt: was wurde geprüft?"}
	}
	criterionID, ok := evidence.NormalizeCriterionID(p.rest[1])
	if !ok {
		return UserError{fmt.Sprintf("Ungültige Kriteriums-ID: %s", p.rest[1])}
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := refuseAgent(db, actor, false, "manuelle Kriterien bestätigt der Mensch"); err != nil {
		return err
	}
	var line string
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, p.rest[0])
		if err != nil {
			return err
		}
		id, err := lifecycle.TicketText(ticket, "id")
		if err != nil {
			return err
		}
		criteria := evidence.Criteria(ticket)
		position := evidence.Find(criteria, criterionID)
		if position < 0 {
			return UserError{fmt.Sprintf("%s: Kriterium %s gibt es nicht", id, criterionID)}
		}
		criterion := criteria[position]
		if !criterion.Manual {
			return UserError{fmt.Sprintf(
				"%s: %s wird durch den Schritt %s belegt, nicht manuell; heddle verify %s",
				id, criterionID, criterion.Step, id)}
		}
		worktree := textField(ticket, "worktree")
		if worktree == "" || !dirExists(worktree) {
			return UserError{fmt.Sprintf("%s: Worktree fehlt; ohne HEAD keine Bestätigung", id)}
		}
		head := evidence.CodeHead(worktree, reports.Head(worktree))
		if head == "" {
			return UserError{fmt.Sprintf("%s: HEAD des Worktrees %s ist nicht lesbar", id, worktree)}
		}
		if evidence.Dirty(worktree) {
			return UserError{fmt.Sprintf(
				"%s: Worktree hat uncommittete Änderungen; bestätigt wird nur ein Commit", id)}
		}
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		criterion.Confirmed = &evidence.Confirmation{
			By: actor, Head: head, At: now, Note: note, Rev: criterion.Rev,
		}
		criteria[position] = criterion
		evidence.SetCriteria(ticket, criteria)
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "criterion", id, actor, criterionID,
			"bestätigt auf "+short(head), note); err != nil {
			return err
		}
		line = fmt.Sprintf("%s: %s bestätigt auf HEAD %s", id, criterionID, short(head))
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// criterionList: `criterion list ID [--json]` zeigt die ausgewerteten
// Kriterien.
func criterionList(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return ticketError(err)
	}
	card, err := evidence.Load(db, ticket)
	if err != nil {
		return err
	}
	id := textField(ticket, "id")
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(card.JSON(id, textField(ticket, "status")))
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(card.Results) == 0 {
		fmt.Fprintf(env.Stdout, "%s: keine Kriterien hinterlegt\n", id)
		return nil
	}
	fmt.Fprint(env.Stdout, card.Text())
	return nil
}

// criteriaWrite ist der Zustand einer schreibenden Kriterien-Änderung.
type criteriaWrite struct {
	ticket   *jsonv.Object
	id       string
	actor    string
	now      int64
	criteria []evidence.Criterion
	target   string
}

// writeCriteria lädt das Ticket unter der Sperre, prüft Akteur und
// Einfrieren, wendet change an und schreibt Ticket und Ereignis.
func writeCriteria(p parsed, env Env, rawID string, change func(*criteriaWrite) (string, error)) error {
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	unlock := p.switches["--unlock"]
	reason := strings.TrimSpace(p.values["--reason"])
	if unlock && reason == "" {
		return UserError{"--unlock braucht --reason TEXT"}
	}
	if !unlock && reason != "" {
		return UserError{"--reason gilt nur zusammen mit --unlock"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := refuseAgent(db, actor, !unlock,
		"Abnahmekriterien legen Orchestrator und Mensch fest; entsperren darf nur der Mensch"); err != nil {
		return err
	}
	var line string
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, rawID)
		if err != nil {
			return err
		}
		id, err := lifecycle.TicketText(ticket, "id")
		if err != nil {
			return err
		}
		status := textField(ticket, "status")
		if status == "done" || status == "dropped" {
			return UserError{fmt.Sprintf("%s: Ticket ist %s; Kriterien sind abgeschlossen", id, status)}
		}
		frozen := !evidence.Editable(status)
		if frozen && !unlock {
			return UserError{fmt.Sprintf(
				"%s: Kriterien sind ab doing eingefroren (Status %s); "+
					"ändern nur mit --unlock --reason TEXT", id, status)}
		}
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		ctx := &criteriaWrite{
			ticket: ticket, id: id, actor: actor, now: now,
			criteria: evidence.Criteria(ticket),
		}
		summary, err := change(ctx)
		if err != nil {
			return err
		}
		evidence.SetCriteria(ticket, ctx.criteria)
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		eventReason := ""
		if frozen {
			eventReason = "entsperrt: " + reason
		}
		if err := db.AppendEvent(tx, "criterion", id, actor, ctx.target, summary, eventReason); err != nil {
			return err
		}
		line = fmt.Sprintf("%s: %s %s", id, ctx.target, summary)
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// resolveStep sucht den Pipeline-Schritt in der Hauptablage des Repos (nicht
// im Worktree des Agenten) und liefert Name und Kommando als Schnappschuss.
func resolveStep(ticket *jsonv.Object, rawName string) (string, string, error) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return "", "", UserError{"--step NAME ist leer"}
	}
	id := textField(ticket, "id")
	repo := textField(ticket, "repo")
	if repo == "" {
		return "", "", UserError{fmt.Sprintf("%s: kein Repo; erst heddle edit %s --repo PFAD", id, id)}
	}
	top := reports.MainToplevel(repo)
	if top == "" {
		top = reports.Toplevel(repo)
	}
	if top == "" {
		return "", "", UserError{fmt.Sprintf("%s: %s ist kein Git-Repository", id, repo)}
	}
	steps, err := pipeline.LoadSteps(top)
	if err != nil {
		return "", "", asUserError(err)
	}
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		if step.Name == name {
			return step.Name, step.Run, nil
		}
		names = append(names, step.Name)
	}
	return "", "", UserError{fmt.Sprintf(
		"%s: Schritt %s fehlt in %s; vorhanden: %s", id, name,
		filepath.Join(top, filepath.FromSlash(pipeline.StepsFile)), strings.Join(names, ", "))}
}

// refuseAgent weist Agenten aus dem Roster ab; der Mensch und unbekannte
// Namen dürfen schreiben, der Orchestrator nur mit `orchestrator`.
func refuseAgent(db *store.DB, actor string, orchestrator bool, why string) error {
	name := strings.ToLower(strings.TrimSpace(actor))
	if name == "mensch" || (orchestrator && name == "orchestrator") {
		return nil
	}
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return ticketError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return ticketError(err)
	}
	if known[name] {
		return UserError{fmt.Sprintf("%s ist ein Agent; %s", actor, why)}
	}
	return nil
}
