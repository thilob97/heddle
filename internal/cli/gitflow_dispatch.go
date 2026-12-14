// `dispatch`: Branch und Worktree anlegen und den Agenten starten oder wecken.
// Dazu der Autostart, den `accept` und `link --remove` auslösen.
package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/sessions"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("dispatch", cmdDispatch)
}

// cmdDispatch startet ein Ticket.
func cmdDispatch(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--agent", "--from"}})
	if err != nil || len(p.rest) != 1 {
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
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRoster(db)
	if err != nil {
		return ticketError(err)
	}
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return ticketError(err)
	}
	id, err := lifecycle.TicketText(ticket, "id")
	if err != nil {
		return errUsage
	}
	agent := p.values["--agent"]
	if agent == "" {
		agent = textField(ticket, "assignee")
	}
	if agent == "" {
		return UserError{fmt.Sprintf(
			"%s: kein Agent; nutze --agent NAME oder heddle assign %s NAME", id, id)}
	}
	var result dispatchResult
	var persistErr error
	value, err := dispatchTicket(db, ticket, agent, actor, data)
	if err != nil {
		var persist persistError
		if errors.As(err, &persist) {
			persistErr = persist
		} else {
			return UserError{err.Error()}
		}
	}
	result = value
	printWakeResults(env, result.wake)
	if persistErr != nil {
		return UserError{persistErr.Error()}
	}
	if result.already {
		fmt.Fprintf(env.Stdout, "%s: %s läuft schon (%s); geweckt statt gestartet\n",
			id, agent, result.terminal)
		return nil
	}
	fmt.Fprintf(env.Stdout, "%s an %s verteilt: %s in %s (Terminal %s)\n",
		id, agent, result.branch, result.folder, result.terminal)
	if result.warning != "" {
		fmt.Fprintf(env.Stdout, "%s: %s\n", id, result.warning)
	}
	return nil
}

// dispatchResult entspricht dem Ergebnis-Dict von cli._dispatch.
type dispatchResult struct {
	agent      string
	terminal   string
	branch     string
	folder     string
	warning    string
	already    bool
	dispatched bool
	wake       []wake.Result
}

// persistError trägt eine Meldung, deren Zustand trotzdem festgeschrieben
// wird (store.PersistError).
type persistError struct{ msg string }

func (e persistError) Error() string { return e.msg }

// dispatchTicket prüft ohne lange Store-Sperre und committet per Revision
// (CAS). hc und git laufen außerhalb der Sperre; nur die kurzen
// Schreibschritte sperren.
func dispatchTicket(db *store.DB, ticket *jsonv.Object,
	agentName, actor string, data *roster.Data) (dispatchResult, error) {
	id, err := lifecycle.TicketText(ticket, "id")
	if err != nil {
		return dispatchResult{}, err
	}
	rev, err := ticketRevision(ticket)
	if err != nil {
		return dispatchResult{}, err
	}
	repo := textField(ticket, "repo")
	if repo == "" {
		return dispatchResult{}, fmt.Errorf(
			"%s hat kein Repo; heddle edit %s --repo PFAD --from %s", id, id, actor)
	}
	top := gitflow.Toplevel(repo)
	if top == "" {
		return dispatchResult{}, fmt.Errorf("%s: %s ist kein Git-Repository", id, repo)
	}
	team, err := wake.TeamForTicketStrict(data, ticket)
	if err != nil {
		return dispatchResult{}, err
	}
	teamName := team.Name
	if _, err := wake.AgentInTeam(team, agentName); err != nil {
		return dispatchResult{}, err
	}
	if !hasCriteria(textField(ticket, "body")) {
		return dispatchResult{}, fmt.Errorf(
			"%s: Abschnitt „## Abnahmekriterien“ fehlt oder ist leer", id)
	}
	// Jeder Punkt der Checkliste wird vor dem Verteilen ein prüfbares
	// Kriterium; das legt der Orchestrator beim Ausformulieren an.
	if db.RequireCriteria() && len(evidence.Criteria(ticket)) == 0 {
		return dispatchResult{}, fmt.Errorf(
			"%s: keine Abnahmekriterien festgelegt; je Punkt der Checkliste "+
				"heddle criterion add %s TEXT (--step NAME | --manual) --from orchestrator", id, id)
	}
	blockers, err := openBlockers(db, ticket)
	if err != nil {
		return dispatchResult{}, err
	}
	if len(blockers) > 0 {
		return dispatchResult{}, fmt.Errorf(
			"%s ist blockiert durch %s; erst abschließen oder heddle link ändern",
			id, strings.Join(blockers, ", "))
	}
	live, liveErr := hc.Live()
	if liveErr != nil {
		return dispatchResult{}, fmt.Errorf("Agenten nicht prüfbar: %s", hcErrorText(liveErr))
	}
	// Beendete Sessions zuerst festhalten: „läuft schon“ gilt nur für eine
	// lebende Session, sonst startet der Lauf unten neu. Die Ereignisse werden
	// nur vorgemerkt und mit dem nächsten Commit geschrieben.
	_, _, sessionEvents, err := sessions.Collect([]*jsonv.Object{ticket}, live, nil, false)
	if err != nil {
		return dispatchResult{}, err
	}
	events := make([]ticketEvent, 0, len(sessionEvents)+1)
	for _, event := range sessionEvents {
		events = append(events, ticketEvent{kind: event.Kind, ticket: event.Ticket,
			actor: event.Actor, target: event.Target, text: event.Text,
			reason: event.Reason})
	}
	terminal := hc.TerminalName(agentName, id, &teamName)
	candidates := []string{terminal}
	legacy, err := wake.LegacyTeamName(data)
	if err != nil {
		return dispatchResult{}, err
	}
	if teamName == legacy {
		candidates = append(candidates, hc.TerminalName(agentName, id, nil))
	}
	runningName := ""
	for _, name := range candidates {
		if _, ok := live[name]; ok {
			runningName = name
			break
		}
	}
	if runningName != "" {
		if err := wake.RememberSession(ticket, agentName, runningName,
			liveAddress(live[runningName])); err != nil {
			return dispatchResult{}, err
		}
		var results []wake.Result
		var persistErr error
		err := db.Locked(func(tx *store.Tx) error {
			var err error
			results, err = wake.Process(db, tx, ticket, []string{agentName}, actor,
				"Arbeite an "+id+" weiter.", data, wake.Options{})
			if err != nil {
				return err
			}
			if textField(ticket, "status") != "doing" {
				ticket.Set("status", "doing")
			}
			ticket = withoutKey(ticket, "stall")
			for _, event := range events {
				if err := db.AppendEvent(tx, event.kind, event.ticket, event.actor,
					event.target, event.text, event.reason); err != nil {
					return err
				}
			}
			if err := db.AppendEvent(tx, "dispatch", id, actor, agentName,
				"lief schon: "+runningName, ""); err != nil {
				return err
			}
			return saveDispatchTicket(db, tx, ticket)
		})
		if err != nil {
			persistErr = err
		}
		if persistErr != nil {
			return dispatchResult{}, persistErr
		}
		return dispatchResult{agent: agentName, terminal: runningName,
			already: true, dispatched: true, wake: results}, nil
	}
	atLimit, err := wake.AtLimit(db, data, live, team)
	if err != nil {
		return dispatchResult{}, err
	}
	if atLimit {
		total := rosterInt(data, "max_sessions_total")
		return dispatchResult{}, fmt.Errorf(
			"%s: unterdrückt: voll — höchstens %d Sessions je Team %s, %d gesamt",
			id, team.MaxSessions, teamName, total)
	}
	base := gitflow.Branch(top)
	start := gitflow.Head(top)
	branch := "heddle/" + id + "-" + mustSlug(textField(ticket, "title"))
	folder := worktreeFor(top, branch)
	folder, err = gitflow.CreateWorktree(top, folder, branch, start)
	if err != nil {
		return dispatchResult{}, err
	}
	ticket.Set("base", base)
	ticket.Set("branch", branch)
	ticket.Set("worktree", folder)
	ticket.Set("assignee", agentName)
	// Wie cli._dispatch: Zustand vor dem Start committen, dann erst den
	// Agenten starten (hc run) – ohne Store-Sperre.
	rev, err = commitTicketEvents(db, ticket, rev, &events)
	if err != nil {
		return dispatchResult{}, err
	}
	started, err := wake.StartAgent(db, nil, data, ticket, agentName)
	if err != nil {
		return dispatchResult{}, err
	}
	if started.Result != "gestartet" {
		stageEvent(&events, "dispatch", id, actor, agentName,
			"Start fehlgeschlagen: "+started.Result, "")
		if _, err := commitTicketEvents(db, ticket, rev, &events); err != nil {
			return dispatchResult{}, err
		}
		detail := started.Error
		if detail == "" {
			detail = started.Result
		}
		return dispatchResult{}, persistError{msg: fmt.Sprintf(
			"%s: Agent %s nicht gestartet (%s); Branch %s und Worktree %s bleiben für einen neuen Versuch",
			id, agentName, detail, branch, folder)}
	}
	ticket.Set("status", "doing")
	ticket = withoutKey(ticket, "stall")
	if err := wake.RememberSession(ticket, agentName, deref(started.Name), started.Terminal); err != nil {
		return dispatchResult{}, err
	}
	detail := branch + " · " + folder
	if started.Warning != "" {
		detail += " · " + started.Warning
	}
	stageEvent(&events, "dispatch", id, actor, agentName, detail, "")
	if _, err := commitTicketEvents(db, ticket, rev, &events); err != nil {
		return dispatchResult{}, err
	}
	return dispatchResult{agent: agentName, terminal: deref(started.Terminal),
		branch: branch, folder: folder, warning: started.Warning, dispatched: true}, nil
}

// saveDispatchTicket speichert das Ticket und schreibt die Lesemodelle.
func saveDispatchTicket(db *store.DB, tx *store.Tx, ticket *jsonv.Object) error {
	id, err := lifecycle.TicketText(ticket, "id")
	if err != nil {
		return err
	}
	if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
		return err
	}
	return lifecycle.FinishIDs(db, tx, []string{id})
}

// hasCriteria erkennt den Abschnitt „## Abnahmekriterien“ mit mindestens einer
// echten Zeile.
func hasCriteria(body string) bool {
	heading := regexp.MustCompile(`^##\s+Abnahmekriterien\s*$`)
	next := regexp.MustCompile(`^##\s`)
	inSection := false
	for _, line := range strings.Split(body, "\n") {
		if !inSection {
			if heading.MatchString(line) {
				inSection = true
			}
			continue
		}
		if next.MatchString(line) {
			break
		}
		stripped := strings.TrimSpace(line)
		if stripped != "" && stripped != "- [ ]" && stripped != "- [x]" && stripped != "- [X]" {
			return true
		}
	}
	return false
}

// openBlockers liefert die noch offenen Blockaden des Tickets, mit Status.
func openBlockers(db *store.DB, ticket *jsonv.Object) ([]string, error) {
	raw, _ := ticket.Get("blocked_by")
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.(jsonv.Array)
	if !ok {
		return nil, UserError{Msg: "Ticket-Feld blocked_by ist keine Liste"}
	}
	open := []string{}
	for _, item := range items {
		blockerID, ok := item.(string)
		if !ok {
			return nil, UserError{Msg: "Ticket-Feld blocked_by enthält keine Ticket-ID"}
		}
		blocker, err := lifecycle.LoadTicket(db, blockerID)
		if err != nil {
			open = append(open, blockerID+" (fehlt)")
			continue
		}
		status := textField(blocker, "status")
		if status != "done" && status != "dropped" {
			open = append(open, blockerID+" ("+status+")")
		}
	}
	return open, nil
}

// worktreeFor liefert den Worktree-Pfad zu Repo und Branch.
func worktreeFor(repoTop, branch string) string {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".herdr", "worktrees")
	return filepath.Join(root, filepath.Base(repoTop),
		strings.ReplaceAll(branch, "/", "-"))
}

var slugAccents = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "ae", 'å': "a",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "oe",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "ue",
	'ç': "c", 'ñ': "n", 'ß': "ss", 'ý': "y", 'ÿ': "y",
	'À': "A", 'Á': "A", 'Â': "A", 'Ã': "A", 'Ä': "Ae", 'Å': "A",
	'È': "E", 'É': "E", 'Ê': "E", 'Ë': "E",
	'Ì': "I", 'Í': "I", 'Î': "I", 'Ï': "I",
	'Ò': "O", 'Ó': "O", 'Ô': "O", 'Õ': "O", 'Ö': "Oe",
	'Ù': "U", 'Ú': "U", 'Û': "U", 'Ü': "Ue",
	'Ç': "C", 'Ñ': "N",
}

// slug macht aus Text einen Kleinbuchstaben-Slug: Umlaute ausgeschrieben,
// Akzente abgebaut, alles andere zu Bindestrichen.
func slug(text string, limit int) string {
	value := strings.ToLower(text)
	value = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(value)
	var out strings.Builder
	dash := false
	for _, runeValue := range value {
		if runeValue > 0x7f {
			replacement, ok := slugAccents[runeValue]
			if !ok {
				if unicode.Is(unicode.Mn, runeValue) {
					continue
				}
				replacement = ""
			}
			for _, repl := range replacement {
				if repl == 0 {
					continue
				}
				if dash && out.Len() > 0 {
					out.WriteByte('-')
				}
				dash = false
				out.WriteRune(unicode.ToLower(repl))
			}
			continue
		}
		if runeValue >= 'a' && runeValue <= 'z' || runeValue >= '0' && runeValue <= '9' {
			if dash && out.Len() > 0 {
				out.WriteByte('-')
			}
			dash = false
			out.WriteRune(runeValue)
			continue
		}
		dash = true
	}
	result := strings.Trim(out.String(), "-")
	if len(result) > limit {
		result = result[:limit]
	}
	result = strings.Trim(result, "-")
	if result == "" {
		return "ticket"
	}
	return result
}

// mustSlug ist slug mit festem Limit; fremde Zeichen fallen weg.
func mustSlug(text string) string { return slug(text, 50) }

// autostartNote hält den Grund am Ticket fest und meldet ihn, mit
// Revisionsprüfung (CAS).
func autostartNote(db *store.DB, ticket *jsonv.Object, rev, reason string, env Env) error {
	id := textField(ticket, "id")
	text := "automatisch nicht gestartet: " + reason
	events := []ticketEvent{}
	stageEvent(&events, "dispatch", id, "heddle", textField(ticket, "assignee"), text, "")
	if _, err := commitTicketEvents(db, ticket, rev, &events); err != nil {
		return err
	}
	fmt.Fprintf(env.Stderr, "%s: %s\n", id, text)
	return nil
}

// recordAutostartFailure entspricht dem except-Zweig von cli._autostart:
// Grund am frischen Ticket festhalten, der Aufrufer gilt trotzdem als Erfolg.
func recordAutostartFailure(db *store.DB, id string, cause error, env Env) {
	text := "automatisch nicht gestartet: " + cause.Error()
	_ = db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "dispatch", id, "heddle",
			textField(fresh, "assignee"), text, ""); err != nil {
			return err
		}
		return saveDispatchTicket(db, tx, fresh)
	})
	fmt.Fprintf(env.Stderr, "%s: %s\n", id, text)
}

// autostart startet Tickets, die durch den Wegfall einer Blockade startbereit
// sind. Fehler bleiben beim Ticket; die Arbeit läuft ohne lange Store-Sperre.
func autostart(db *store.DB, ids []string, env Env) error {
	data, err := wake.LoadRoster(db)
	if err != nil {
		return ticketError(err)
	}
	seen := map[string]bool{}
	for _, candidate := range ids {
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		ticket, err := lifecycle.LoadTicket(db, candidate)
		if err != nil {
			continue
		}
		id := textField(ticket, "id")
		status := textField(ticket, "status")
		reason := ""
		if status != "todo" {
			if status == "draft" {
				reason = "Status draft"
			}
		} else if textField(ticket, "assignee") == "" {
			reason = "kein Zuständiger"
		} else if textField(ticket, "repo") == "" {
			reason = "kein Repo"
		} else if !hasCriteria(textField(ticket, "body")) {
			reason = "keine Abnahmekriterien"
		} else if db.RequireCriteria() && len(evidence.Criteria(ticket)) == 0 {
			reason = "keine festgelegten Abnahmekriterien (heddle criterion add)"
		}
		if reason != "" {
			rev, revErr := ticketRevision(ticket)
			if revErr != nil {
				recordAutostartFailure(db, id, revErr, env)
			} else if err := autostartNote(db, ticket, rev, reason, env); err != nil {
				recordAutostartFailure(db, id, err, env)
			}
			continue
		}
		if status != "todo" {
			continue
		}
		result, dispatchErr := dispatchTicket(db, ticket,
			textField(ticket, "assignee"), "heddle", data)
		if dispatchErr != nil {
			recordAutostartFailure(db, id, dispatchErr, env)
			continue
		}
		printWakeResults(env, result.wake)
		if result.already {
			fmt.Fprintf(env.Stdout, "%s: %s läuft schon (%s); geweckt statt gestartet\n",
				id, result.agent, result.terminal)
			continue
		}
		fmt.Fprintf(env.Stdout, "%s: automatisch an %s verteilt: %s in %s (Terminal %s)\n",
			id, result.agent, result.branch, result.folder, result.terminal)
		if result.warning != "" {
			fmt.Fprintf(env.Stdout, "%s: %s\n", id, result.warning)
		}
	}
	return nil
}

// unblockedBy liefert die Tickets, die nach dem Abschluss des Triggers frei werden.
func unblockedBy(db *store.DB, triggerID string) ([]string, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	found := []string{}
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		id := textField(ticket, "id")
		if id == triggerID {
			continue
		}
		raw, _ := ticket.Get("blocked_by")
		items, _ := raw.(jsonv.Array)
		mentions := false
		for _, item := range items {
			if text, ok := item.(string); ok && text == triggerID {
				mentions = true
				break
			}
		}
		if !mentions {
			continue
		}
		open, err := openBlockers(db, ticket)
		if err != nil {
			return nil, err
		}
		if len(open) > 0 {
			continue
		}
		found = append(found, id)
	}
	return found, nil
}

// endSessions beendet die laufenden Sessions des Tickets.
func endSessions(ticket *jsonv.Object) ([]string, error) {
	live, err := hc.Live()
	if err != nil {
		live = map[string]jsonv.Value{}
	}
	ended := []string{}
	done := map[string]bool{}
	raw, _ := ticket.Get("sessions")
	if list, ok := raw.(jsonv.Array); ok {
		for _, value := range list {
			session, ok := value.(*jsonv.Object)
			if !ok {
				continue
			}
			name := textField(session, "name")
			targets := []string{}
			for _, item := range []string{textField(session, "terminal"), name} {
				if item != "" && !containsEqual(targets, item) {
					targets = append(targets, item)
				}
			}
			for _, target := range targets {
				if hc.Kill(target) {
					ended = append(ended, target)
					break
				}
			}
			if name != "" {
				done[name] = true
			}
		}
	}
	for _, name := range ticketTerminals(ticket, live) {
		if done[name] {
			continue
		}
		if hc.Kill(name) {
			ended = append(ended, name)
		}
	}
	if sessions, ok := raw.(jsonv.Array); ok && len(sessions) > 0 {
		now, err := clock.NowMS()
		if err == nil {
			ticket.Set("cost", index.Collect(ticket, now))
		}
	}
	return ended, nil
}

// ticketTerminals liefert die Terminalnamen des Tickets, sortiert.
func ticketTerminals(ticket *jsonv.Object, live map[string]jsonv.Value) []string {
	tid := strings.ToUpper(textField(ticket, "id"))
	if tid == "" {
		return nil
	}
	found := []string{}
	for name, row := range live {
		if !row.IsObject() {
			continue
		}
		labels := row.Obj.GetOr("labels")
		if labels.IsObject() {
			value := labels.Obj.GetOr("heddle.ticket")
			if value.Kind == jsonv.StringKind && strings.ToUpper(value.Text) == tid {
				found = append(found, name)
				continue
			}
		}
		if ticketID, ok := hc.TicketOf(name); ok && ticketID == tid {
			found = append(found, name)
		}
	}
	sort.Strings(found)
	return found
}

// liveAddress entspricht `answer.get("address")`.
func liveAddress(row jsonv.Value) *string {
	if !row.IsObject() {
		return nil
	}
	value := row.Obj.GetOr("address")
	if value.Kind != jsonv.StringKind {
		return nil
	}
	text := value.Text
	return &text
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func rosterInt(data *roster.Data, key string) int {
	value := data.Root().GetOr(key)
	if value.Kind != jsonv.NumberKind {
		return 0
	}
	number, err := strconv.Atoi(value.Text)
	if err != nil {
		return 0
	}
	return number
}

func hcErrorText(err error) string {
	var reported *hc.Error
	if errors.As(err, &reported) {
		return reported.Msg
	}
	return err.Error()
}
