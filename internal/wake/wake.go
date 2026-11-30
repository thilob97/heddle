// Die Weckregeln aus Abschnitt 4 des Vertrags.
package wake

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

const (
	// pingWindow ist das Zeitfenster der Ping-Pong-Bremse.
	pingWindow = 10 * 60 * 1000
	// pingLimit ist die Zahl zugestellter Weckungen, ab der gebremst wird.
	pingLimit = 8
	// startFailedText ist das Weckergebnis eines fehlgeschlagenen Starts.
	startFailedText = "unterdrückt: start fehlgeschlagen"
	// firstFailedText markiert den ersten fehlgeschlagenen Versuch.
	firstFailedText = "erster Versuch fehlgeschlagen"
	// startRetryText markiert den geglückten zweiten Versuch.
	startRetryText = "zweiter Versuch erfolgreich"
	// retryDelayDefault sind die Sekunden bis zum zweiten Versuch.
	retryDelayDefault = 5.0
)

// delivered sind die Weckergebnisse, die als zugestellt zählen.
var delivered = []string{"geweckt", "gestartet", "an orchestrator", "zweiter Versuch erfolgreich"}

// Result ist eine Zeile fürs Terminal: `@name: line`.
type Result struct {
	Name string
	Line string
}

// messageFor wählt den Wecktext je Empfänger.
type messageFor func(name string) (string, error)

// Options steuern Process.
type Options struct {
	NoWake      bool
	MessageFor  messageFor
	Attempt     int
	Direct      bool
	AllowClosed bool
}

// Process behandelt jede Erwähnung nach den Regeln und schreibt je Ergebnis
// ein wake-Ereignis.
func Process(db *store.DB, tx *store.Tx, ticket *jsonv.Object, names []string,
	author, text string, data *roster.Data, options Options) ([]Result, error) {
	printed := []Result{}
	known, err := KnownNames(data)
	if err != nil {
		return nil, err
	}
	attempt := options.Attempt
	if attempt == 0 {
		attempt = 1
	}
	for _, name := range names {
		if !known[name] {
			continue
		}
		sendText, err := processText(ticket, author, name, text, data, options, known)
		if err != nil {
			return nil, err
		}
		id, err := ticketTextValue(ticket, "id")
		if err != nil {
			return nil, err
		}
		reason := ""
		eventText, line, _, reason, err := one(db, tx, ticket, name, author, text,
			data, options, &sendText)
		if err != nil {
			if !isFault(err) {
				return nil, err
			}
			eventText, reason = startFailedText, err.Error()
			line = eventText + " (" + reason + ")"
		}
		if eventText == "" {
			printed = append(printed, Result{Name: name, Line: line})
			continue
		}
		reason = shortReason(reason, 280)
		target := name
		if name == "orchestrator" {
			target = "Team-Orchestrator"
		}
		switch {
		case attempt == 1 && eventText == startFailedText:
			detail := reason
			if detail == "" {
				detail = "unbekannt"
			}
			delay := retryDelay()
			var comment string
			var event string
			if scheduleRetry(ticket, name, sendText) {
				comment = fmt.Sprintf("Start fehlgeschlagen: %s wurde nicht gestartet.\n"+
					"Grund: %s\nZweiter Versuch in %s s.", target, detail, formatCompactFloat(delay))
				event = firstFailedText
			} else {
				comment = fmt.Sprintf("Start fehlgeschlagen: %s wurde nicht gestartet.\n"+
					"Grund: %s\nDie Wiederholung konnte nicht gestartet werden.", target, detail)
				event = startFailedText
			}
			if err := addComment(db, tx, ticket, data, "heddle", comment); err != nil {
				return nil, err
			}
			if err := db.AppendEvent(tx, "wake", id, author, name, event, reason); err != nil {
				return nil, err
			}
		case attempt == 2 && eventText == startFailedText:
			detail := reason
			if detail == "" {
				detail = "unbekannt"
			}
			comment := fmt.Sprintf("Start endgültig fehlgeschlagen: %s wurde auch im zweiten "+
				"Versuch nicht gestartet.\nGrund: %s\nIm Mod „Erneut "+
				"starten“ drücken oder `heddle wake %s %s "+
				"--from mensch`.", target, detail, id, name)
			if err := addComment(db, tx, ticket, data, "heddle", comment); err != nil {
				return nil, err
			}
			if err := db.AppendEvent(tx, "wake", id, author, name, eventText, reason); err != nil {
				return nil, err
			}
		case attempt == 2 && (eventText == "geweckt" || eventText == "gestartet"):
			comment := fmt.Sprintf("zweiter Versuch erfolgreich: %s läuft wieder.", target)
			if err := addComment(db, tx, ticket, data, "heddle", comment); err != nil {
				return nil, err
			}
			if err := db.AppendEvent(tx, "wake", id, author, name, startRetryText, eventText); err != nil {
				return nil, err
			}
		default:
			if err := db.AppendEvent(tx, "wake", id, author, name, eventText, reason); err != nil {
				return nil, err
			}
		}
		printed = append(printed, Result{Name: name, Line: line})
	}
	return printed, nil
}

// processText wählt den Wecktext je Empfänger und Option.
func processText(ticket *jsonv.Object, author, name, text string,
	data *roster.Data, options Options, known map[string]bool) (string, error) {
	if options.Direct {
		return text, nil
	}
	if options.MessageFor != nil {
		return options.MessageFor(name)
	}
	_ = known
	return message(ticket, author, name, text)
}

// isFault meldet die Fehler, die als Startfehler behandelt werden.
func isFault(err error) bool {
	var reported *roster.Error
	if errors.As(err, &reported) {
		return true
	}
	var hcFault *hc.Error
	if errors.As(err, &hcFault) {
		return true
	}
	var herdrFault *hc.HerdrError
	return errors.As(err, &herdrFault)
}

// AppendComment hängt einen Kommentar mit aufgelösten Erwähnungen an.
func AppendComment(db *store.DB, tx *store.Tx, ticket *jsonv.Object,
	data *roster.Data, author, text string) error {
	return addComment(db, tx, ticket, data, author, text)
}

// addComment löst Erwähnungen auf und hängt den Kommentar an.
func addComment(db *store.DB, tx *store.Tx, ticket *jsonv.Object,
	data *roster.Data, author, text string) error {
	known, err := KnownNames(data)
	if err != nil {
		return err
	}
	return lifecycle.AddCommentWithMentions(db, tx, ticket, author, text,
		Mentions(text, known))
}

// one behandelt eine einzelne Erwähnung; eventText "" heißt: kein
// Weckereignis.
func one(db *store.DB, tx *store.Tx, ticket *jsonv.Object, name, author, text string,
	data *roster.Data, options Options, sendText *string) (
	string, string, *string, string, error) {
	if name == "mensch" && !options.NoWake {
		if base, files, conflict := ticketConflict(ticket); conflict {
			comment, err := conflictText(ticket, base, files)
			if err != nil {
				return "", "", nil, "", err
			}
			if err := addComment(db, tx, ticket, data, author, comment); err != nil {
				return "", "", nil, "", err
			}
			id, err := ticketTextValue(ticket, "id")
			if err != nil {
				return "", "", nil, "", err
			}
			assignee, err := ticketOptional(ticket, "assignee")
			if err != nil {
				return "", "", nil, "", err
			}
			assignee = strings.ToLower(assignee)
			known, err := KnownNames(data)
			if err != nil {
				return "", "", nil, "", err
			}
			if assignee != "" && known[assignee] && assignee != "mensch" {
				wakeText, err := conflictWakeText(ticket, base, files)
				if err != nil {
					return "", "", nil, "", err
				}
				nested := options
				nested.MessageFor = func(string) (string, error) { return wakeText, nil }
				eventText, line, address, reason, err := one(db, tx, ticket, assignee,
					author, comment, data, nested, nil)
				if err != nil {
					return "", "", nil, "", err
				}
				if eventText != "" {
					if err := db.AppendEvent(tx, "wake", id, author, assignee,
						eventText, shortReason(reason, 280)); err != nil {
						return "", "", nil, "", err
					}
				}
				return "", "Merge-Konflikt mit " + base + ": " + line, address, reason, nil
			}
			return "", "Merge-Konflikt mit " + base + ": kein zuständiger Agent", nil, "", nil
		}
	}
	if name == strings.ToLower(author) {
		return "", "kein Wecken: du bist der Autor", nil, "", nil
	}
	if options.NoWake {
		return "", "kein Wecken (--no-wake)", nil, "", nil
	}
	if name == "mensch" {
		if err := addWaiting(ticket, "mensch"); err != nil {
			return "", "", nil, "", err
		}
		return "unterdrückt: mensch", "unterdrückt: mensch", nil, "", nil
	}
	status, _ := ticket.Get("status")
	statusText, _ := status.(string)
	if (statusText == "done" || statusText == "dropped") && !options.AllowClosed {
		return "unterdrückt: abgeschlossen", "unterdrückt: abgeschlossen", nil, "", nil
	}
	disabled, err := tickDisabled(db)
	if err != nil {
		return "", "", nil, "", err
	}
	if disabled {
		return "unterdrückt: pausiert", "unterdrückt: pausiert", nil, "", nil
	}
	now, err := nowMS()
	if err != nil {
		return "", "", nil, "", err
	}
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return "", "", nil, "", err
	}
	count, err := countWakes(tx, id, name, now-pingWindow, delivered)
	if err != nil {
		return "", "", nil, "", err
	}
	if count > pingLimit {
		if err := pingpongNotice(db, tx, ticket, name, author, data); err != nil {
			return "", "", nil, "", err
		}
		return "unterdrückt: ping-pong", "unterdrückt: ping-pong", nil, "", nil
	}
	if sendText == nil {
		var computed string
		if options.MessageFor != nil {
			computed, err = options.MessageFor(name)
		} else {
			computed, err = message(ticket, author, name, text)
		}
		if err != nil {
			return "", "", nil, "", err
		}
		sendText = &computed
	}
	team, hasTeam, err := TeamForTicket(data, ticket)
	if err != nil {
		return "", "", nil, "", err
	}
	if name == "orchestrator" {
		if !hasTeam {
			return "unterdrückt: kein Team", "unterdrückt: kein Team", nil, "", nil
		}
		result, address, reason, err := orchestratorWake(db, tx, data, *sendText, &team, author)
		if err != nil {
			return "", "", nil, "", err
		}
		line := result
		if reason != "" {
			line = result + " (" + reason + ")"
		}
		return result, line, address, reason, nil
	}
	if !hasTeam {
		return "unterdrückt: kein Team", "unterdrückt: kein Team", nil, "", nil
	}
	if _, err := AgentInTeam(team, name); err != nil {
		return "unterdrückt: nicht im Team", "unterdrückt: nicht im Team", nil, "", nil
	}
	targets := []string{hc.TerminalName(name, id, &team.Name)}
	legacy, err := LegacyTeamName(data)
	if err != nil {
		return "", "", nil, "", err
	}
	if team.Name == legacy {
		targets = append(targets, hc.TerminalName(name, id, nil))
	}
	live, err := hc.Live()
	if err != nil {
		live = map[string]jsonv.Value{}
	}
	for _, terminalName := range targets {
		row, ok := live[terminalName]
		if !ok {
			continue
		}
		address := rowAddress(row, terminalName)
		if err := RememberSession(ticket, name, terminalName, &address); err != nil {
			return "", "", nil, "", err
		}
		ok, detail := hc.SendDetail(address, *sendText)
		if ok {
			return "geweckt", "geweckt", &address, "", nil
		}
		line := startFailedText
		if detail != "" {
			line = startFailedText + " (" + detail + ")"
		}
		return startFailedText, line, nil, detail, nil
	}
	worktree, err := ticketOptional(ticket, "worktree")
	if err != nil {
		return "", "", nil, "", err
	}
	if worktree != "" {
		started, err := StartAgent(db, tx, data, ticket, name)
		if err != nil {
			if !isFault(err) {
				return "", "", nil, "", err
			}
			reason := err.Error()
			return startFailedText, startFailedText + " (" + reason + ")", nil, reason, nil
		}
		result := started.Result
		reason := ""
		line := result
		switch {
		case result == startFailedText:
			if started.Error != "" {
				reason = started.Error
				line = result + " (" + reason + ")"
			}
		case result == "gestartet":
			if err := RememberSession(ticket, name, *started.Name, started.Terminal); err != nil {
				return "", "", nil, "", err
			}
			if started.Warning != "" {
				line = result + " (" + started.Warning + ")"
			}
		}
		return result, line, started.Terminal, reason, nil
	}
	title, err := ticketTextValue(ticket, "title")
	if err != nil {
		return "", "", nil, "", err
	}
	notice := "Ticket " + id + " „" + title + "“: @" + author + " hat @" + name +
		" erwähnt, aber das Ticket hat keinen Worktree. Lies `heddle show " + id +
		"` und entscheide (`heddle dispatch " + id + " --agent " + name + "`)."
	result, address, reason, err := orchestratorWake(db, tx, data, notice, &team, author)
	if err != nil {
		return "", "", nil, "", err
	}
	if result == "geweckt" || result == "gestartet" {
		return "an orchestrator", "an orchestrator", address, "", nil
	}
	line := startFailedText
	if reason != "" {
		line = startFailedText + " (" + reason + ")"
	}
	return startFailedText, line, nil, reason, nil
}

// addWaiting trägt einen Namen ohne Dubletten in `waiting` ein.
func addWaiting(ticket *jsonv.Object, name string) error {
	raw, _ := ticket.Get("waiting")
	waiting := arrayOf(raw)
	for _, item := range waiting {
		text, ok := item.(string)
		if !ok {
			return fmt.Errorf("Ticket-Feld waiting enthält keinen Namen")
		}
		if text == name {
			return nil
		}
	}
	waiting = append(waiting, name)
	ticket.Set("waiting", jsonv.Array(waiting))
	return nil
}

// orchestratorWake weckt oder startet den Orchestrator eines Teams und liefert
// Ergebnis, Adresse und Grund.
func orchestratorWake(db *store.DB, tx *store.Tx, data *roster.Data, text string,
	team *Team, actor string) (string, *string, string, error) {
	if team == nil {
		return "unterdrückt: kein Team", nil, "", nil
	}
	live, err := hc.Live()
	if err != nil {
		live = map[string]jsonv.Value{}
	}
	due, reason := restartDue(db, data, *team)
	for _, target := range data.OrchestratorTargets(team.Name) {
		row, ok := live[target]
		if !ok {
			continue
		}
		if due {
			started, err := Restart(db, tx, data, *team, reason, actor, 1)
			if err != nil {
				return startFailedText, nil, err.Error(), nil
			}
			address := started.Name
			if started.Terminal != nil {
				address = *started.Terminal
			}
			ok, detail := hc.SendDetail(address, text)
			if ok {
				return "gestartet", &started.Name, "", nil
			}
			return startFailedText, nil, detail, nil
		}
		address := rowAddress(row, target)
		ok, detail := hc.SendDetail(address, text)
		if ok {
			return "geweckt", &address, "", nil
		}
		return startFailedText, nil, detail, nil
	}
	started, err := StartOrchestrator(db, tx, data, team.Name)
	if err != nil {
		return startFailedText, nil, err.Error(), nil
	}
	if err := clearStart(db, tx, *team); err != nil {
		return "", nil, "", err
	}
	address := started.Name
	if started.Terminal != nil {
		address = *started.Terminal
	}
	ok, detail := hc.SendDetail(address, text)
	if ok {
		return "gestartet", &started.Name, "", nil
	}
	return startFailedText, nil, detail, nil
}

// NotifyOrchestrator schickt eine Nachricht ohne Weckereignis und startet den
// Orchestrator, wenn keiner läuft.
func NotifyOrchestrator(db *store.DB, tx *store.Tx, data *roster.Data, text string, team *Team) (bool, error) {
	if team == nil {
		entry, ok, err := FirstTeam(data)
		if err != nil || !ok {
			return false, err
		}
		team = &entry
	}
	live, err := hc.Live()
	if err != nil {
		live = map[string]jsonv.Value{}
	}
	for _, target := range data.OrchestratorTargets(team.Name) {
		if row, ok := live[target]; ok {
			return hc.Send(rowAddress(row, target), text), nil
		}
	}
	started, err := StartOrchestrator(db, tx, data, team.Name)
	if err != nil {
		return false, nil
	}
	if err := clearStart(db, tx, *team); err != nil {
		return false, err
	}
	return hc.Send(started.Name, text), nil
}

// pingpongNotice meldet eine Ping-Pong-Bremse einmalig an den Orchestrator.
func pingpongNotice(db *store.DB, tx *store.Tx, ticket *jsonv.Object, name, author string, data *roster.Data) error {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return err
	}
	found, err := hasText(tx, id, "unterdrückt: ping-pong")
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	text := "Ping-Pong zwischen " + author + " und " + name + " in " + id +
		": mehr als " + strconv.Itoa(pingLimit) + " Weckungen in 10 Minuten. Bitte im Ticket klären " +
		"(`heddle show " + id + "`)."
	team, hasTeam, err := TeamForTicket(data, ticket)
	if err != nil {
		return err
	}
	var pointer *Team
	if hasTeam {
		pointer = &team
	}
	_, err = NotifyOrchestrator(db, tx, data, text, pointer)
	return err
}

// tickDisabled meldet, ob der Tick pausiert ist.
func tickDisabled(db *store.DB) (bool, error) {
	_, found, err := db.MetaValue("tick_off")
	return found, err
}

// countWakes zählt passende Weckereignisse eines Tickets seit `since`.
func countWakes(tx *store.Tx, ticket, target string, since int64, texts []string) (int, error) {
	if len(texts) == 0 {
		return 0, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(texts)), ",")
	args := []any{ticket, target, since}
	for _, text := range texts {
		args = append(args, text)
	}
	row := tx.QueryRow(
		"SELECT COUNT(*) FROM events WHERE kind='wake' AND ticket=? AND target=? "+
			"AND at>=? AND text IN ("+marks+")", args...)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// hasText meldet, ob ein Weckereignis mit diesem Text existiert.
func hasText(tx *store.Tx, ticket, text string) (bool, error) {
	row := tx.QueryRow(
		"SELECT 1 FROM events WHERE kind='wake' AND ticket=? AND text=? LIMIT 1",
		ticket, text)
	var marker int
	err := row.Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// retryDelay liefert die Sekunden bis zum zweiten Versuch.
func retryDelay() float64 {
	raw := envconfig.Get("HEDDLE_WAKE_RETRY_DELAY")
	if raw == "" {
		return retryDelayDefault
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) {
		return retryDelayDefault
	}
	if value > 0 {
		return value
	}
	return 0.0
}

// scheduleRetry startet den zweiten Versuch als eigenen Prozess, ohne
// Rückkopplung auf den laufenden Aufruf.
func scheduleRetry(ticket *jsonv.Object, name, sendText string) bool {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return false
	}
	command := proc.Command(selfpath.Executable(), "wake", id, name, "--from", "heddle", "--retry", "--", sendText)
	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	proc.Detach(command)
	if err := command.Start(); err != nil {
		return false
	}
	_ = command.Process.Release()
	return true
}

// SleepRetry wartet die Wiederholungszeit ab.
func SleepRetry() {
	delay := retryDelay()
	if delay <= 0 {
		return
	}
	time.Sleep(time.Duration(delay * float64(time.Second)))
}

// PopStall entfernt das Feld `stall` vom Ticket.
func PopStall(ticket *jsonv.Object) {
	*ticket = *withoutKeys(ticket, "stall")
}
