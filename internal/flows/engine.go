// Die Workflow-Engine aus fablib/flows.py: Läufe starten, fortsetzen,
// pausieren und abbrechen, Auslöser prüfen und Aktionen ausführen. Alle
// Zustandsänderungen eines Aufrufs laufen in einer Transaktion unter der
// Schreibsperre.
package flows

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

const maxPlan = 200

// Result ist das Ergebnis von flows.start.
type Result struct {
	Workflow string
	Run      *int64
	Status   string
	Lines    []string
}

// session bündelt die Transaktion einer Engine-Ausführung.
type session struct {
	db     *store.DB
	tx     *store.Tx
	now    int64
	actor  string
	dirty  []string
	events bool
}

// event entspricht events.append und merkt an, dass die Transaktion das
// Lesemodell `index` neu schreiben muss (Python setzt `_index_dirty`).
func (s *session) event(kind, ticket, actor, target, text, reason string) error {
	s.events = true
	return s.db.AppendEvent(s.tx, kind, ticket, actor, target, text, reason)
}

// markDirty merkt ein gespeichertes Ticket für die Lesemodelle vor.
func (s *session) markDirty(tid string) {
	for _, known := range s.dirty {
		if known == tid {
			return
		}
	}
	s.dirty = append(s.dirty, tid)
}

// finishModels entspricht dem Flush am Ende von store.locked: Lesemodelle der
// geänderten Tickets, `index` und ein Schritt `meta.rev`.
func (s *session) finishModels() error {
	if len(s.dirty) == 0 && !s.events {
		return nil
	}
	return lifecycle.FinishIDs(s.db, s.tx, s.dirty)
}

// Start entspricht flows.start.
func Start(db *store.DB, name, actor string, dry bool, now int64) (Result, error) {
	if actor == "" {
		actor = "mensch"
	}
	definition, err := Get(db, name)
	if err != nil {
		return Result{}, err
	}
	if dry {
		return Result{
			Workflow: name,
			Status:   "dry",
			Lines: []string{
				"trocken: Workflow „" + name + "“: " + strings.Join(plan(definition), " → "),
				"trocken: kein Ticket, kein Befehl",
			},
		}, nil
	}
	var result Result
	err = db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: now, actor: actor}
		var err error
		result, err = s.startLocked(definition, nil, true)
		if err != nil {
			return err
		}
		return s.finishModels()
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// startLocked entspricht flows._start_locked.
func (s *session) startLocked(definition *pyjson.Object, chain []string, advance bool) (Result, error) {
	name := definitionName(definition)
	trigger := firstTrigger(definition)
	if trigger == nil {
		return Result{}, failf("%s: Auslöser fehlt", name)
	}
	triggerID := nodeID(trigger)
	repo := repoFor(definition)
	limits, _ := definition.Get("limits")
	limitsObject := objectOf(limits)
	if limitsObject == nil {
		limitsObject = pyjson.New()
	}
	chainItems := pyjson.Array{}
	for _, item := range chain {
		chainItems = append(chainItems, item)
	}
	data := pyjson.New().
		Set("current", triggerID).
		Set("outputs", pyjson.New()).
		Set("tickets", pyjson.New()).
		Set("loops", pyjson.New()).
		Set("repo", repo).
		Set("limits", cloneObject(limitsObject)).
		Set("started_at", s.now).
		Set("chain", chainItems)
	runID, err := s.db.FlowRunNew(s.tx, name, data, false, s.now)
	if err != nil {
		return Result{}, err
	}
	if err := s.event("flow", "", s.actor, triggerID,
		fmt.Sprintf("Lauf %d gestartet", runID), name); err != nil {
		return Result{}, err
	}
	run, found, err := s.db.FlowRunLoad(runID)
	if err != nil {
		return Result{}, err
	}
	if !found {
		return Result{}, failf("Lauf %d gibt es nicht", runID)
	}
	if advance {
		if _, err := s.advance(run, definition); err != nil {
			if flowErr, ok := err.(*Error); ok {
				if err := s.finish(run, "failed", flowErr.Msg); err != nil {
					return Result{}, err
				}
			} else {
				return Result{}, err
			}
		}
	}
	lines := []string{fmt.Sprintf("Workflow „%s“ gestartet: Lauf %d (%s)",
		name, runID, run.Status)}
	if run.Status == "failed" && run.Reason != "" {
		lines = append(lines, fmt.Sprintf("Lauf %d: %s", runID, run.Reason))
	} else if run.Status == "running" {
		current := dataText(run.Data, "current")
		node := findNode(definition, current)
		waiting := ""
		if node != nil {
			tickets := dataObject(run.Data, "tickets")
			waiting = textOr(valueOf(tickets, nodeID(node)))
		}
		if waiting != "" {
			lines = append(lines, fmt.Sprintf("Lauf %d: wartet auf Ticket %s (Schritt %s)",
				runID, waiting, current))
		}
	}
	return Result{Workflow: name, Run: &runID, Status: run.Status, Lines: lines}, nil
}

// DueRuns entspricht flows.tick ohne Probelauf; `heddle tick` hängt die Zeilen
// an seine eigene Ausgabe.
func DueRuns(db *store.DB, now int64) ([]string, error) {
	return Tick(db, now, false)
}

// Step setzt genau einen benannten Lauf einmal fort; für `heddle tick`.
func Step(db *store.DB, workflow string, runID int64) (bool, error) {
	var changed bool
	err := db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: nowMS()}
		definition, err := Get(db, workflow)
		if err != nil {
			return err
		}
		run, found, err := db.FlowRunLoad(runID)
		if err != nil {
			return err
		}
		if !found {
			return failf("Lauf %d gibt es nicht", runID)
		}
		if run.Status != "running" {
			return nil
		}
		changed, err = s.advance(run, definition)
		if err != nil {
			return err
		}
		return s.finishModels()
	})
	return changed, err
}

// Tick entspricht flows.tick: offene Läufe fortsetzen und Auslöser prüfen.
func Tick(db *store.DB, now int64, dry bool) ([]string, error) {
	var lines []string
	err := db.Locked(func(tx *store.Tx) error {
		var err error
		var dirty []string
		var indexDirty bool
		lines, dirty, indexDirty, err = TickTxState(db, tx, now, dry)
		if err != nil {
			return err
		}
		if len(dirty) == 0 && !indexDirty {
			return nil
		}
		return lifecycle.FinishIDs(db, tx, dirty)
	})
	if err != nil {
		return nil, err
	}
	return lines, nil
}

// TickTx führt denselben Ablauf wie Tick in einer bestehenden Transaktion aus
// und liefert die berührten Ticket-IDs; der Aufrufer schreibt die Lesemodelle
// zusammen mit seinen eigenen Änderungen (ein `meta.rev`-Schritt).
func TickTx(db *store.DB, tx *store.Tx, now int64, dry bool) ([]string, []string, error) {
	lines, dirty, _, err := TickTxState(db, tx, now, dry)
	return lines, dirty, err
}

// TickTxState ist TickTx samt der Marke, ob Ereignisse das Lesemodell `index`
// schmutzig gemacht haben (Python `_index_dirty`). Der Aufrufer schreibt dann
// auch ohne geänderte Tickets einmal `index` und `meta.rev`.
func TickTxState(db *store.DB, tx *store.Tx, now int64, dry bool) ([]string, []string, bool, error) {
	var lines []string
	s := &session{db: db, tx: tx, now: now, actor: "tick"}
	{
		definitions, err := db.FlowDefinitions()
		if err != nil {
			return nil, nil, false, err
		}
		byName := map[string]*pyjson.Object{}
		var order []string
		for _, definition := range definitions {
			name := definitionName(definition)
			if _, seen := byName[name]; !seen {
				order = append(order, name)
			}
			byName[name] = definition
		}
		runs, err := db.FlowRunList(nil)
		if err != nil {
			return nil, nil, false, err
		}
		for index := range runs {
			run := &runs[index]
			if run.Status != "running" {
				continue
			}
			definition := byName[run.Workflow]
			if definition == nil {
				if !dry {
					if err := s.finish(run, "failed", "Workflow fehlt"); err != nil {
						return nil, nil, false, err
					}
				}
				lines = append(lines, fmt.Sprintf("Lauf %d: Workflow fehlt", run.ID))
				continue
			}
			if dry {
				lines = append(lines, fmt.Sprintf("geplant: Lauf %d fortsetzen", run.ID))
				continue
			}
			changed, err := s.advance(run, definition)
			if err != nil {
				if flowErr, ok := err.(*Error); ok {
					if finishErr := s.finish(run, "failed", flowErr.Msg); finishErr != nil {
						return nil, nil, false, finishErr
					}
					changed = true
				} else {
					return nil, nil, false, err
				}
			}
			if changed {
				detail := run.Status
				if run.Reason != "" {
					detail += " – " + run.Reason
				}
				lines = append(lines, fmt.Sprintf("Lauf %d: %s", run.ID, detail))
			}
		}
		for _, name := range order {
			definition := byName[name]
			triggerLines, err := s.triggers(definition, dry)
			if err != nil {
				if flowErr, ok := err.(*Error); ok {
					lines = append(lines, fmt.Sprintf("Workflow „%s“: Fehler: %s",
						name, flowErr.Msg))
				} else {
					return nil, nil, false, err
				}
				continue
			}
			lines = append(lines, triggerLines...)
		}
	}
	return lines, s.dirty, s.events, nil
}

// triggers entspricht flows._triggers.
func (s *session) triggers(definition *pyjson.Object, dry bool) ([]string, error) {
	var lines []string
	name := definitionName(definition)
	for _, item := range nodesOf(definition) {
		value, ok := item.(*pyjson.Object)
		if !ok || nodeType(value) != "trigger" {
			continue
		}
		triggerValue, _ := value.Get("trigger")
		kind := textOr(triggerValue)
		switch kind {
		case "manual":
			continue
		case "cron":
			due, err := s.cronDue(definition, value)
			if err != nil {
				return nil, err
			}
			if !due {
				continue
			}
			if dry {
				lines = append(lines, fmt.Sprintf("geplant: Workflow „%s“ starten (cron)", name))
				continue
			}
			result, err := s.startLocked(definition, nil, true)
			if err != nil {
				return nil, err
			}
			lines = append(lines, startedLine(result))
		case "ticket_done":
			candidates, err := s.doneCandidates(name)
			if err != nil {
				return nil, err
			}
			for _, candidate := range candidates {
				candidateID := textOr(valueOf(candidate, "id"))
				number := ticketNumber(candidateID)
				chain := ticketChain(candidate)
				if contains(chain, name) {
					found := "Selbstauslösung"
					flowObject := objectOf(valueOf(candidate, "flow"))
					if creator := textOr(valueOf(flowObject, "workflow")); creator == name {
						found = "Selbstauslösung"
					} else {
						found = "Ping-Pong"
					}
					if dry {
						lines = append(lines, fmt.Sprintf(
							"geplant: %s startet Workflow „%s“ verweigert (%s)",
							candidateID, name, found))
						continue
					}
					if err := s.db.MetaSetTx(s.tx, doneMarkerKey(name), strconvInt(number)); err != nil {
						return nil, err
					}
					if found == "Ping-Pong" {
						reason := "Ping-Pong: " + strings.Join(append(append([]string{}, chain...), name), " → ")
						started, err := s.startLocked(definition, chain, false)
						if err != nil {
							return nil, err
						}
						refused, foundRun, err := s.db.FlowRunLoad(*started.Run)
						if err != nil {
							return nil, err
						}
						if !foundRun {
							return nil, failf("Lauf %d gibt es nicht", *started.Run)
						}
						if err := s.finish(refused, "failed", reason); err != nil {
							return nil, err
						}
						lines = append(lines, fmt.Sprintf(
							"%s: %s von „%s“ verweigert (Lauf %d)",
							candidateID, found, name, *started.Run))
					} else {
						lines = append(lines, fmt.Sprintf(
							"%s: %s von „%s“ verweigert", candidateID, found, name))
					}
					continue
				}
				if dry {
					lines = append(lines, fmt.Sprintf(
						"geplant: Workflow „%s“ starten (%s)", name, candidateID))
					continue
				}
				result, err := s.startLocked(definition, chain, true)
				if err != nil {
					return nil, err
				}
				lines = append(lines, startedLine(result))
				if err := s.db.MetaSetTx(s.tx, doneMarkerKey(name), strconvInt(number)); err != nil {
					return nil, err
				}
			}
		case "github_issue":
			due, err := s.issueDue(definition)
			if err != nil {
				return nil, err
			}
			if !due {
				continue
			}
			if dry {
				lines = append(lines, fmt.Sprintf(
					"geplant: Workflow „%s“ starten (GitHub-Issue)", name))
				continue
			}
			result, err := s.startLocked(definition, nil, true)
			if err != nil {
				return nil, err
			}
			lines = append(lines, startedLine(result))
		case "main_red":
			due, err := s.mainRedDue(definition)
			if err != nil {
				return nil, err
			}
			if !due {
				continue
			}
			if dry {
				lines = append(lines, fmt.Sprintf(
					"geplant: Workflow „%s“ starten (main rot)", name))
				continue
			}
			result, err := s.startLocked(definition, nil, true)
			if err != nil {
				return nil, err
			}
			lines = append(lines, startedLine(result))
		}
	}
	return lines, nil
}

// startedLine entspricht flows._started_line.
func startedLine(result Result) string {
	line := result.Lines[0]
	if len(result.Lines) > 1 {
		parts := strings.SplitN(result.Lines[1], ": ", 2)
		line += " – " + parts[len(parts)-1]
	}
	return line
}

// advance entspricht flows._advance.
func (s *session) advance(run *store.FlowRun, definition *pyjson.Object) (bool, error) {
	changed := false
	guard := 0
	for run.Status == "running" {
		guard++
		if guard > maxPlan {
			if err := s.finish(run, "failed", "Schrittlimit des Laufs erreicht"); err != nil {
				return false, err
			}
			return true, nil
		}
		current := dataText(run.Data, "current")
		node := findNode(definition, current)
		if node == nil {
			if err := s.finish(run, "failed", "Knoten fehlt"); err != nil {
				return false, err
			}
			return true, nil
		}
		if limit, err := s.limitReason(run); err != nil {
			return false, err
		} else if limit != "" {
			if err := s.finish(run, "failed", limit); err != nil {
				return false, err
			}
			return true, nil
		}
		switch nodeType(node) {
		case "end":
			if err := s.step(run, node, "done", pyjson.New()); err != nil {
				return false, err
			}
			if err := s.finish(run, "done", ""); err != nil {
				return false, err
			}
			return true, nil
		case "trigger":
			outgoing := outgoingOf(definition, nodeID(node))
			if len(outgoing) == 0 {
				if err := s.finish(run, "failed",
					"kein Folgeknoten nach "+nodeID(node)); err != nil {
					return false, err
				}
				return true, nil
			}
			if err := s.step(run, node, "done", pyjson.New()); err != nil {
				return false, err
			}
			ok, err := s.traverse(run, outgoing[0])
			if err != nil {
				return false, err
			}
			if !ok {
				return true, nil
			}
			changed = true
		case "agent":
			tickets := dataObject(run.Data, "tickets")
			ticketID := textOr(valueOf(tickets, nodeID(node)))
			if ticketID == "" {
				created, err := s.ticketCreate(run, definition, node)
				if err != nil {
					return false, err
				}
				tickets.Set(nodeID(node), created)
				if err := s.db.FlowRunSave(s.tx, run); err != nil {
					return false, err
				}
				if err := s.step(run, node, "wartet",
					pyjson.New().Set("ticket", created)); err != nil {
					return false, err
				}
				return true, nil
			}
			ticket, err := lifecycle.LoadTicket(s.db, ticketID)
			if err != nil {
				if finishErr := s.finish(run, "failed", "Ticket "+ticketID+" fehlt"); finishErr != nil {
					return false, finishErr
				}
				return true, nil
			}
			status := textOr(valueOf(ticket, "status"))
			if status != "done" && status != "dropped" {
				return changed, nil
			}
			output := s.ticketOutputs(ticket)
			dataObject(run.Data, "outputs").Set(nodeID(node), output)
			if err := s.step(run, node, "done", output); err != nil {
				return false, err
			}
			edge := pickEdge(definition, nodeID(node), status)
			if edge == nil {
				if err := s.finish(run, "failed", fmt.Sprintf(
					"kein Ausgang für %s (%s)", nodeID(node), status)); err != nil {
					return false, err
				}
				return true, nil
			}
			ok, err := s.traverse(run, edge)
			if err != nil {
				return false, err
			}
			if !ok {
				return true, nil
			}
			changed = true
		case "condition":
			exprValue, _ := node.Get("expr")
			passed, err := evaluate(textOr(exprValue), dataObject(run.Data, "outputs"))
			if err != nil {
				return false, err
			}
			dataObject(run.Data, "outputs").Set(nodeID(node),
				pyjson.New().Set("pass", passed))
			outcome := "fail"
			if passed {
				outcome = "pass"
			}
			if err := s.step(run, node, outcome,
				pyjson.New().Set("pass", passed)); err != nil {
				return false, err
			}
			edge := pickEdge(definition, nodeID(node), outcome)
			if edge == nil {
				if err := s.finish(run, "failed", fmt.Sprintf(
					"kein Ausgang für %s (%s)", nodeID(node), outcome)); err != nil {
					return false, err
				}
				return true, nil
			}
			ok, err := s.traverse(run, edge)
			if err != nil {
				return false, err
			}
			if !ok {
				return true, nil
			}
			changed = true
		case "action":
			output, err := s.action(run, definition, node)
			if err != nil {
				return false, err
			}
			dataObject(run.Data, "outputs").Set(nodeID(node), output)
			code, _ := intValue(valueOf(output, "code"))
			ok := code == 0
			status := "fail"
			outcome := "fail"
			if ok {
				status = "done"
				outcome = "pass"
			}
			if err := s.step(run, node, status, output); err != nil {
				return false, err
			}
			edge := pickEdge(definition, nodeID(node), outcome)
			if edge == nil {
				if err := s.finish(run, "failed",
					"kein Ausgang für "+nodeID(node)); err != nil {
					return false, err
				}
				return true, nil
			}
			traversed, err := s.traverse(run, edge)
			if err != nil {
				return false, err
			}
			if !traversed {
				return true, nil
			}
			changed = true
		case "approval":
			textValue, _ := node.Get("text")
			text := textOr(textValue)
			if text == "" {
				text = fmt.Sprintf("Freigabe für Lauf %d", run.ID)
			}
			text = resolve(text, dataObject(run.Data, "outputs"), false)
			if err := s.step(run, node, "wartet",
				pyjson.New().Set("text", text)); err != nil {
				return false, err
			}
			if err := s.event("flow", "", "flow", nodeID(node),
				"freigabe: "+text, definitionName(definition)); err != nil {
				return false, err
			}
			run.Status = "paused"
			run.Reason = "Freigabe offen: " + text
			run.Data.Set("paused_at", pyjson.New().
				Set("node", nodeID(node)).Set("kind", "approval"))
			if err := s.db.FlowRunSave(s.tx, run); err != nil {
				return false, err
			}
			return true, nil
		default:
			return false, failf("Knoten %s hat unbekannten Typ", nodeID(node))
		}
	}
	return changed, nil
}

// traverse entspricht flows._traverse samt Schleifenlimit.
func (s *session) traverse(run *store.FlowRun, edge *pyjson.Object) (bool, error) {
	sourceValue, _ := edge.Get("from")
	targetValue, _ := edge.Get("to")
	key := textOr(sourceValue) + "->" + textOr(targetValue)
	loops := dataObject(run.Data, "loops")
	used := int64(0)
	if value, ok := loops.Get(key); ok {
		if parsed, valid := intValue(value); valid {
			used = parsed
		}
	}
	used++
	if limitValue, ok := edge.Get("max_loops"); ok && limitValue != nil {
		limit, _ := intValue(limitValue)
		if used > limit {
			if err := s.finish(run, "failed", fmt.Sprintf(
				"Schleifenlimit der Kante %s erreicht (%d)", key, limit)); err != nil {
				return false, err
			}
			return false, nil
		}
	}
	loops.Set(key, used)
	run.Data.Set("current", textOr(targetValue))
	return true, nil
}

// finish entspricht flows._finish.
func (s *session) finish(run *store.FlowRun, status, reason string) error {
	run.Status = status
	run.Reason = reason
	if err := s.db.FlowRunSave(s.tx, run); err != nil {
		return err
	}
	text := fmt.Sprintf("Lauf %d: %s", run.ID, status)
	if reason != "" {
		text += " – " + reason
	}
	if err := s.event("flow", "", "flow",
		dataText(run.Data, "current"), text, run.Workflow); err != nil {
		return err
	}
	if status == "failed" {
		return s.commentOpenTickets(run, reason)
	}
	return nil
}

// commentOpenTickets entspricht flows._comment_open_tickets.
func (s *session) commentOpenTickets(run *store.FlowRun, reason string) error {
	tickets := dataObject(run.Data, "tickets")
	seen := map[string]bool{}
	for _, key := range tickets.Keys() {
		ticketID := textOr(valueOf(tickets, key))
		if ticketID == "" || seen[ticketID] {
			continue
		}
		seen[ticketID] = true
		ticket, err := lifecycle.LoadTicket(s.db, ticketID)
		if err != nil {
			continue
		}
		status := textOr(valueOf(ticket, "status"))
		if status == "done" || status == "dropped" {
			continue
		}
		text := fmt.Sprintf("Workflow „%s“: %s. Bitte Arbeit einstellen.", run.Workflow, reason)
		if err := lifecycle.AddCommentToTicket(s.db, s.tx, ticket, "flow", text); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(s.db, s.tx, ticket, true); err != nil {
			return err
		}
		s.markDirty(ticketID)
	}
	return nil
}

// step entspricht flows._step.
func (s *session) step(run *store.FlowRun, node *pyjson.Object, status string, data any) error {
	if _, err := s.db.FlowStepAdd(s.tx, run.ID, nodeID(node), nodeType(node), status, data); err != nil {
		return err
	}
	return s.event("flow", "", "flow", nodeID(node),
		fmt.Sprintf("Lauf %d %s: %s", run.ID, nodeID(node), status), run.Workflow)
}

// limitReason entspricht flows._limit_reason.
func (s *session) limitReason(run *store.FlowRun) (string, error) {
	limits := dataObject(run.Data, "limits")
	if value, ok := limits.Get("max_minutes"); ok {
		if minutes, valid := numberOrNone(value); valid && minutes != 0 {
			started := s.now
			if raw, ok := run.Data.Get("started_at"); ok && truthy(raw) {
				if parsed, valid := intValue(raw); valid {
					started = parsed
				}
			}
			if s.now-started > int64(minutes*60000) {
				return fmt.Sprintf("Zeitlimit überschritten (%d min)", int64(minutes)), nil
			}
		}
	}
	if value, ok := limits.Get("max_cost"); ok {
		if costLimit, valid := numberOrNone(value); valid && costLimit != 0 {
			total := 0.0
			seen := map[string]bool{}
			tickets := dataObject(run.Data, "tickets")
			for _, key := range tickets.Keys() {
				ticketID := textOr(valueOf(tickets, key))
				if ticketID == "" || seen[ticketID] {
					continue
				}
				seen[ticketID] = true
				ticket, err := lifecycle.LoadTicket(s.db, ticketID)
				if err != nil {
					continue
				}
				cost := index.Collect(ticket, s.now)
				if value, ok := cost.Get("total"); ok {
					if number, valid := numberOrNone(value); valid {
						total += number
					}
				}
			}
			if total > costLimit {
				return fmt.Sprintf("Kostenlimit überschritten (%.4g > %.4g USD)",
					total, costLimit), nil
			}
		}
	}
	return "", nil
}

// ticketCreate entspricht flows._ticket_create.
func (s *session) ticketCreate(run *store.FlowRun, definition *pyjson.Object, node *pyjson.Object) (string, error) {
	outputs := dataObject(run.Data, "outputs")
	promptValue, _ := node.Get("prompt")
	prompt := resolve(textOr(promptValue), outputs, false)
	if templateValue, ok := node.Get("template"); ok && truthy(templateValue) {
		name := textOr(templateValue)
		text, found, err := s.db.TemplateGet(name)
		if err != nil {
			return "", err
		}
		if !found {
			return "", store.UserError{Msg: "Unbekannte Vorlage „" + name + "“"}
		}
		sentence := prompt
		if sentence == "" {
			titleValue, _ := node.Get("title")
			sentence = textOr(titleValue)
			if sentence == "" {
				sentence = definitionName(definition)
			}
		}
		prompt = strings.ReplaceAll(text, "{satz}", sentence)
	}
	titleValue, _ := node.Get("title")
	title := textOr(titleValue)
	if title == "" {
		title = definitionName(definition) + ": " + nodeID(node)
	}
	title = resolve(title, outputs, false)
	title = truncateRunes(pySplitText(title), 120)
	if title == "" {
		title = definitionName(definition)
	}
	ticketID, err := s.db.NextTicketID(s.tx)
	if err != nil {
		return "", err
	}
	repo, _ := run.Data.Get("repo")
	ticket, err := lifecycle.BlankTicket(ticketID, title, prompt, textOr(repo), "flow")
	if err != nil {
		return "", err
	}
	agentValue, _ := node.Get("agent")
	agent := strings.TrimSpace(textOr(agentValue))
	if agent != "" {
		ticket.Set("assignee", strings.ToLower(agent))
	}
	ticket.Set("status", "todo")
	chain := pyjson.Array{}
	if raw, ok := run.Data.Get("chain"); ok {
		chain = append(chain, arrayOf(raw)...)
	}
	chain = append(chain, definitionName(definition))
	ticket.Set("flow", pyjson.New().
		Set("workflow", definitionName(definition)).
		Set("run", run.ID).
		Set("step", nodeID(node)).
		Set("chain", chain))
	if err := lifecycle.SaveTicket(s.db, s.tx, ticket, true); err != nil {
		return "", err
	}
	s.markDirty(ticketID)
	if err := s.event("created", ticketID, "flow", "", title, ""); err != nil {
		return "", err
	}
	return ticketID, nil
}

// ticketOutputs entspricht flows._ticket_outputs.
func (s *session) ticketOutputs(ticket *pyjson.Object) *pyjson.Object {
	ticketID := textOr(valueOf(ticket, "id"))
	summary := ""
	if rows, err := s.db.EventRowsForTicket(ticketID, new("handover")); err == nil {
		for _, row := range rows {
			if row.Text.Valid {
				summary = row.Text.String
			}
		}
	}
	if summary == "" {
		comments := arrayOf(valueOf(ticket, "comments"))
		if len(comments) > 0 {
			if last, ok := comments[len(comments)-1].(*pyjson.Object); ok {
				summary = textOr(valueOf(last, "text"))
			}
		}
	}
	files := ""
	repo := textOr(valueOf(ticket, "repo"))
	base := textOr(valueOf(ticket, "base"))
	branch := textOr(valueOf(ticket, "branch"))
	if repo != "" && base != "" && branch != "" {
		if paths, err := gitflow.DiffPaths(repo, base, branch); err == nil {
			files = strings.Join(paths, "\n")
		}
	}
	attachmentPaths := []string{}
	for _, item := range arrayOf(valueOf(ticket, "attachments")) {
		if object, ok := item.(*pyjson.Object); ok {
			attachmentPaths = append(attachmentPaths,
				textOr(valueOf(object, "path")))
		}
	}
	return pyjson.New().
		Set("status", textOr(valueOf(ticket, "status"))).
		Set("zusammenfassung", summary).
		Set("dateien", files).
		Set("branch", branch).
		Set("pr", textOr(valueOf(ticket, "pr"))).
		Set("anhaenge", strings.Join(attachmentPaths, "\n")).
		Set("ticket", ticketID)
}

// action entspricht flows._action.
func (s *session) action(run *store.FlowRun, definition *pyjson.Object, node *pyjson.Object) (*pyjson.Object, error) {
	outputs := dataObject(run.Data, "outputs")
	kindValue, _ := node.Get("action")
	kind := textOr(kindValue)
	if kind == "notify" {
		textValue, _ := node.Get("text")
		text := resolve(textOr(textValue), outputs, false)
		if err := s.event("flow", "", "flow", nodeID(node),
			"Benachrichtigung: "+text, definitionName(definition)); err != nil {
			return nil, err
		}
		return pyjson.New().Set("code", 0).Set("ausgabe", text).Set("fehler", ""), nil
	}
	commandValue, _ := node.Get("command")
	command := resolve(textOr(commandValue), outputs, true)
	repo := textOr(valueOf(run.Data, "repo"))
	if repo == "" {
		repo, _ = os.Getwd()
	}
	var stdout, stderr bytes.Buffer
	code := 0
	if kind == "shell" {
		cmd := proc.Shell(command)
		cmd.Dir = repo
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				return pyjson.New().Set("code", 1).Set("ausgabe", "").
					Set("fehler", err.Error()), nil
			}
		}
	} else {
		parts, err := shellSplit(command)
		if err != nil {
			return pyjson.New().Set("code", 1).Set("ausgabe", "").
				Set("fehler", err.Error()), nil
		}
		cmd := proc.Command(selfpath.Executable(), parts...)
		cmd.Dir = repo
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				return pyjson.New().Set("code", 1).Set("ausgabe", "").
					Set("fehler", err.Error()), nil
			}
		}
	}
	return pyjson.New().
		Set("code", code).
		Set("ausgabe", strings.TrimSpace(stdout.String())).
		Set("fehler", strings.TrimSpace(stderr.String())), nil
}

// cronDue entspricht flows._cron_due.
func (s *session) cronDue(definition *pyjson.Object, trigger *pyjson.Object) (bool, error) {
	runs, err := s.db.FlowRunList(new(definitionName(definition)))
	if err != nil {
		return false, err
	}
	var latest *int64
	for index := range runs {
		run := &runs[index]
		if run.Status == "running" || run.Status == "paused" {
			return false, nil
		}
		stamp := int64(0)
		if raw, ok := run.Data.Get("started_at"); ok && truthy(raw) {
			if parsed, valid := intValue(raw); valid {
				stamp = parsed
			}
		} else if value, valid := intValue(run.StartedAt); valid {
			stamp = value
		}
		if latest == nil || stamp > *latest {
			copy := stamp
			latest = &copy
		}
	}
	if latest == nil {
		return true, nil
	}
	everyValue, _ := trigger.Get("every_minutes")
	every, _ := intValue(everyValue)
	return s.now-*latest >= every*60000, nil
}

// doneCandidates entspricht flows._done_candidates.
func (s *session) doneCandidates(name string) ([]*pyjson.Object, error) {
	marker, err := s.doneMarker(name)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.AllTicketData()
	if err != nil {
		return nil, err
	}
	var candidates []*pyjson.Object
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		if textOr(valueOf(ticket, "status")) != "done" {
			continue
		}
		if ticketNumber(textOr(valueOf(ticket, "id"))) > marker {
			candidates = append(candidates, ticket)
		}
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		return ticketNumber(textOr(valueOf(candidates[left], "id"))) <
			ticketNumber(textOr(valueOf(candidates[right], "id")))
	})
	return candidates, nil
}

// doneMarker entspricht flows._done_marker.
func (s *session) doneMarker(name string) (int64, error) {
	raw, ok, err := s.db.MetaValue(doneMarkerKey(name))
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	value, valid := intValue(raw)
	if !valid {
		return 0, nil
	}
	return value, nil
}

// issueDue entspricht flows._issue_due.
func (s *session) issueDue(definition *pyjson.Object) (bool, error) {
	repo := repoFor(definition)
	trigger := firstTrigger(definition)
	label := ""
	if trigger != nil {
		labelValue, _ := trigger.Get("label")
		label = strings.TrimSpace(textOr(labelValue))
	}
	var payload any
	var err error
	if label != "" {
		payload, err = gitflow.GhJSON(repo, []string{
			"issue", "list", "--state", "open", "--label", label,
			"--json", "number,title,url", "--limit", "1000",
		}, "GitHub-Issues nicht lesbar")
	} else {
		payload, err = gitflow.GhIssueList(repo)
	}
	if err != nil {
		return false, nil
	}
	rows, ok := payload.(pyjson.Array)
	if !ok {
		return false, nil
	}
	var numbers []int64
	for _, row := range rows {
		object, ok := row.(*pyjson.Object)
		if !ok {
			continue
		}
		number, _ := intValue(valueOf(object, "number"))
		numbers = append(numbers, number)
	}
	if len(numbers) == 0 {
		return false, nil
	}
	key := issueMarkerKey(definitionName(definition))
	raw, found, err := s.db.MetaValue(key)
	if err != nil {
		return false, err
	}
	newest := numbers[0]
	for _, number := range numbers[1:] {
		if number > newest {
			newest = number
		}
	}
	if !found {
		if err := s.db.MetaSetTx(s.tx, key, strconvInt(newest)); err != nil {
			return false, err
		}
		return false, nil
	}
	marker, _ := intValue(raw)
	if newest > marker {
		if err := s.db.MetaSetTx(s.tx, key, strconvInt(newest)); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// mainRedDue entspricht flows._main_red_due.
func (s *session) mainRedDue(definition *pyjson.Object) (bool, error) {
	repo := repoFor(definition)
	stdout, _, code, ok := gitflow.Gh(repo, []string{
		"run", "list", "--branch", "main", "--limit", "1",
		"--json", "databaseId,conclusion",
	}, 60)
	if !ok || code != 0 {
		return false, nil
	}
	parsed, err := pyjson.Parse([]byte(stdout))
	if err != nil {
		return false, nil
	}
	rows, ok := parsed.(pyjson.Array)
	if !ok || len(rows) == 0 {
		return false, nil
	}
	row := objectOf(rows[0])
	if row == nil {
		row = pyjson.New()
	}
	if textOr(valueOf(row, "conclusion")) != "failure" {
		return false, nil
	}
	marker := textOr(valueOf(row, "databaseId"))
	if marker == "" {
		return false, nil
	}
	key := redMarkerKey(definitionName(definition))
	current, found, err := s.db.MetaValue(key)
	if err != nil {
		return false, err
	}
	if found && current == marker {
		return false, nil
	}
	if err := s.db.MetaSetTx(s.tx, key, marker); err != nil {
		return false, err
	}
	return true, nil
}

// Pause entspricht flows.pause.
func Pause(db *store.DB, rawRun, actor string) (*pyjson.Object, error) {
	return setState(db, rawRun, "paused", "pausiert", actor, "manual")
}

// Cancel entspricht flows.cancel.
func Cancel(db *store.DB, rawRun, actor string) (*pyjson.Object, error) {
	return setState(db, rawRun, "cancelled", "abgebrochen", actor, "")
}

// Resume entspricht flows.resume.
func Resume(db *store.DB, rawRun, actor string) (*pyjson.Object, error) {
	runID, err := parseRunID(rawRun)
	if err != nil {
		return nil, err
	}
	var row *pyjson.Object
	err = db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: nowMS(), actor: actor}
		run, found, err := db.FlowRunLoad(runID)
		if err != nil {
			return err
		}
		if !found {
			return failf("Lauf %d gibt es nicht", runID)
		}
		if run.Status != "paused" {
			return failf("Lauf %d ist nicht pausiert (Status %s)", runID, run.Status)
		}
		definition, err := Get(db, run.Workflow)
		if err != nil {
			return err
		}
		data := run.Data
		pausedValue, _ := data.Get("paused_at")
		paused := objectOf(pausedValue)
		if paused == nil {
			paused = pyjson.New()
		}
		pausedNode := textOr(valueOf(paused, "node"))
		target := pausedNode
		if target == "" {
			target = dataText(run.Data, "current")
		}
		data.Delete("paused_at")
		run.Status = "running"
		run.Reason = ""
		if err := s.event("flow", "", actor, target,
			fmt.Sprintf("Lauf %d fortgesetzt", runID), run.Workflow); err != nil {
			return err
		}
		if textOr(valueOf(paused, "kind")) == "approval" {
			node := findNode(definition, target)
			if node != nil {
				if err := s.step(run, node, "done", pyjson.New()); err != nil {
					return err
				}
				outgoing := outgoingOf(definition, nodeID(node))
				if len(outgoing) == 0 {
					if err := s.finish(run, "failed",
						"kein Folgeknoten nach "+nodeID(node)); err != nil {
						return err
					}
				} else {
					if _, err := s.traverse(run, outgoing[0]); err != nil {
						return err
					}
				}
			}
		}
		if err := db.FlowRunSave(tx, run); err != nil {
			return err
		}
		if run.Status == "running" {
			if _, err := s.advance(run, definition); err != nil {
				if flowErr, ok := err.(*Error); ok {
					if finishErr := s.finish(run, "failed", flowErr.Msg); finishErr != nil {
						return finishErr
					}
				} else {
					return err
				}
			}
		}
		if err := s.finishModels(); err != nil {
			return err
		}
		row = runRow(run)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

// setState entspricht flows._set_state.
func setState(db *store.DB, rawRun, status, word, actor, pausedKind string) (*pyjson.Object, error) {
	runID, err := parseRunID(rawRun)
	if err != nil {
		return nil, err
	}
	var row *pyjson.Object
	err = db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: nowMS(), actor: actor}
		run, found, err := db.FlowRunLoad(runID)
		if err != nil {
			return err
		}
		if !found {
			return failf("Lauf %s gibt es nicht", rawRun)
		}
		switch run.Status {
		case "done", "failed", "cancelled":
			return failf("Lauf %d ist bereits %s", runID, run.Status)
		}
		if run.Status == status {
			row = runRow(run)
			return nil
		}
		run.Status = status
		run.Reason = word
		if status == "paused" {
			kind := pausedKind
			if kind == "" {
				kind = "manual"
			}
			run.Data.Set("paused_at", pyjson.New().
				Set("node", dataText(run.Data, "current")).
				Set("kind", kind))
		} else {
			run.Data.Delete("paused_at")
		}
		if err := db.FlowRunSave(tx, run); err != nil {
			return err
		}
		if err := s.event("flow", "", actor,
			dataText(run.Data, "current"), fmt.Sprintf("Lauf %d %s", runID, word),
			run.Workflow); err != nil {
			return err
		}
		if status == "cancelled" {
			if err := s.commentOpenTickets(run,
				fmt.Sprintf("Lauf %d abgebrochen", runID)); err != nil {
				return err
			}
		}
		if err := s.finishModels(); err != nil {
			return err
		}
		row = runRow(run)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

// runRow entspricht flows._run_row.
func runRow(run *store.FlowRun) *pyjson.Object {
	return pyjson.New().
		Set("id", run.ID).
		Set("workflow", run.Workflow).
		Set("status", run.Status).
		Set("reason", run.Reason).
		Set("current", dataText(run.Data, "current")).
		Set("started_at", run.StartedAt).
		Set("updated_at", run.UpdatedAt)
}

// parseRunID entspricht flows._run_id.
func parseRunID(raw string) (int64, error) {
	text := strings.TrimSpace(raw)
	value, ok := intValue(text)
	if !ok || strings.ContainsAny(text, ".eE") {
		return 0, failf("Ungültige Laufnummer: %s (erwartet eine Zahl)", pyjson.Repr(raw))
	}
	return value, nil
}

// plan entspricht flows._plan.
func plan(definition *pyjson.Object) []string {
	start := firstTrigger(definition)
	if start == nil {
		return nil
	}
	path := []string{nodeID(start)}
	seen := map[string]bool{}
	node := start
	for len(path) < maxPlan {
		if seen[nodeID(node)] {
			path = append(path, "…")
			break
		}
		seen[nodeID(node)] = true
		if nodeType(node) == "end" {
			break
		}
		outgoing := outgoingOf(definition, nodeID(node))
		if len(outgoing) == 0 {
			path = append(path, "!")
			break
		}
		edge := outgoing[0]
		for _, candidate := range outgoing {
			if textOr(valueOf(candidate, "when")) == "pass" {
				edge = candidate
				break
			}
		}
		target := textOr(valueOf(edge, "to"))
		next := findNode(definition, target)
		if next == nil {
			break
		}
		node = next
		path = append(path, nodeID(node))
	}
	return path
}

// repoFor entspricht flows._repo_for.
func repoFor(definition *pyjson.Object) string {
	raw := textOr(valueOf(definition, "repo"))
	if raw != "" {
		path := expandUser(raw)
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	if top := gitflow.MainToplevel(cwd); top != "" {
		return top
	}
	return cwd
}

// Definition helpers.

func definitionName(definition *pyjson.Object) string {
	return textOr(valueOf(definition, "name"))
}

func nodesOf(definition *pyjson.Object) []any {
	return arrayOf(valueOf(definition, "nodes"))
}

func firstTrigger(definition *pyjson.Object) *pyjson.Object {
	for _, value := range nodesOf(definition) {
		if object, ok := value.(*pyjson.Object); ok && nodeType(object) == "trigger" {
			return object
		}
	}
	return nil
}

func findNode(definition *pyjson.Object, id string) *pyjson.Object {
	for _, value := range nodesOf(definition) {
		object, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		if nodeID(object) == id {
			return object
		}
	}
	return nil
}

func nodeID(node *pyjson.Object) string { return textOr(valueOf(node, "id")) }

func nodeType(node *pyjson.Object) string { return textOr(valueOf(node, "type")) }

func outgoingOf(definition *pyjson.Object, id string) []*pyjson.Object {
	var result []*pyjson.Object
	for _, value := range arrayOf(valueOf(definition, "edges")) {
		edge, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		if textOr(valueOf(edge, "from")) == id {
			result = append(result, edge)
		}
	}
	return result
}

func pickEdge(definition *pyjson.Object, id, outcome string) *pyjson.Object {
	outgoing := outgoingOf(definition, id)
	for _, edge := range outgoing {
		if textOr(valueOf(edge, "when")) == outcome {
			return edge
		}
	}
	if len(outgoing) == 1 {
		return outgoing[0]
	}
	for _, edge := range outgoing {
		if !truthy(valueOf(edge, "when")) {
			return edge
		}
	}
	return nil
}

// Data helpers.

func valueOf(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

func dataText(data *pyjson.Object, key string) string {
	return textOr(valueOf(data, key))
}

func dataObject(data *pyjson.Object, key string) *pyjson.Object {
	if object := objectOf(valueOf(data, key)); object != nil {
		return object
	}
	object := pyjson.New()
	if data != nil {
		data.Set(key, object)
	}
	return object
}

// ticketNumber entspricht flows._number.
func ticketNumber(ticketID string) int64 {
	index := strings.LastIndex(ticketID, "-")
	if index < 0 {
		return 0
	}
	value, err := strconvParseInt(ticketID[index+1:])
	if err != nil {
		return 0
	}
	return value
}

func strconvParseInt(text string) (int64, error) {
	var value int64
	var negative bool
	for position, char := range []byte(text) {
		if position == 0 && (char == '+' || char == '-') {
			negative = char == '-'
			continue
		}
		if char < '0' || char > '9' {
			return 0, errors.New("keine Zahl")
		}
		value = value*10 + int64(char-'0')
	}
	if negative {
		value = -value
	}
	return value, nil
}

// ticketChain entspricht flows._ticket_chain.
func ticketChain(ticket *pyjson.Object) []string {
	flow := objectOf(valueOf(ticket, "flow"))
	if flow == nil {
		return nil
	}
	chain := arrayOf(valueOf(flow, "chain"))
	if len(chain) > 0 {
		result := make([]string, 0, len(chain))
		for _, item := range chain {
			result = append(result, textOr(item))
		}
		return result
	}
	creator := textOr(valueOf(flow, "workflow"))
	if creator != "" {
		return []string{creator}
	}
	return nil
}

// ticketObject baut ein Ticket aus einer Ablagezeile (für Marken).
func ticketObject(row *store.TicketData) (*pyjson.Object, error) {
	return index.Ticket(row)
}

// pySplitText entspricht `" ".join(text.split())`.
func pySplitText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// truncateRunes entspricht `text[:limit]` in Zeichen.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// nowMS ist die zentrale Uhr; Fehler ergeben 0 wie ein unlesbarer Zeitstempel.
func nowMS() int64 {
	value, err := clock.NowMS()
	if err != nil {
		return 0
	}
	return value
}
