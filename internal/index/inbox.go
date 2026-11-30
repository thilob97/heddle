// Inbox-Liste aus Stillstand, Alarmen, Fragen, Prüfungen, Aufmerksamkeits-
// Weckungen, Freigaben und Vorschlägen – wie fablib.index._inbox.
package index

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// attentionTexts sind die Weck-Ergebnisse, die einen Inbox-Eintrag erzeugen
// (events.ATTENTION_TEXTS).
var attentionTexts = []string{
	"unterdrückt: ping-pong",
	"unterdrückt: voll",
	"unterdrückt: start fehlgeschlagen",
	"rücksetzen: check rot",
}

type inboxEntry struct {
	object *pyjson.Object
	at     int64
}

// Inbox baut die Inbox-Liste in der Reihenfolge von fablib.index._inbox.
func Inbox(db *store.DB, now int64) (pyjson.Array, error) {
	alarms, err := Alarms(db, now)
	if err != nil {
		return nil, err
	}
	return inboxWithAlarms(db, now, alarms)
}

// inboxWithAlarms baut die Inbox mit bereits abgeleiteten Alarmen, wie
// index.build sie an _inbox übergibt.
func inboxWithAlarms(db *store.DB, now int64, alarms pyjson.Array) (pyjson.Array, error) {
	stalledRows, err := db.StalledTickets()
	if err != nil {
		return nil, err
	}
	questionRows, err := db.QuestionTickets()
	if err != nil {
		return nil, err
	}
	reviewRows, err := db.ReviewTickets()
	if err != nil {
		return nil, err
	}
	attentionRows, err := db.AttentionEventRows(attentionTexts)
	if err != nil {
		return nil, err
	}
	approvalRows, err := db.PausedFlowRuns()
	if err != nil {
		return nil, err
	}
	allRows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}

	entries := []inboxEntry{}
	add := func(object *pyjson.Object) {
		entries = append(entries, inboxEntry{object: object, at: sortAt(field(object, "at"))})
	}

	stalledIDs := map[string]bool{}
	for _, row := range stalledRows {
		ticket, err := Ticket(row)
		if err != nil {
			return nil, err
		}
		stall := fieldObject(ticket, "stall")
		if stall == nil || !truthy(field(stall, "attention")) {
			continue
		}
		sinceValue := field(stall, "since")
		since, ok := intValue(sinceValue)
		if !ok {
			continue
		}
		reason := orDefault(field(stall, "reason"), "")
		ticketID := pyStr(field(ticket, "id"))
		add(pyjson.New().
			Set("id", fmt.Sprintf("attention:%s:%d", ticketID, since)).
			Set("kind", "attention").
			Set("ticket", ticketID).
			Set("at", since).
			Set("from", "heddle").
			Set("text", "stockt seit "+ageText(since, now)+" – "+reason).
			Set("agent", orDefault(field(stall, "agent"), "orchestrator")).
			Set("reason", reason).
			Set("since", since))
		stalledIDs[ticketID] = true
	}

	for _, value := range alarms {
		alarm := asObject(value)
		alarmID := pyStr(field(alarm, "id"))
		ticket := field(alarm, "ticket")
		if !truthy(ticket) {
			ticket = ""
		}
		entry := pyjson.New().
			Set("id", "attention:"+alarmID).
			Set("kind", "attention").
			Set("ticket", ticket).
			Set("at", field(alarm, "at")).
			Set("from", "heddle").
			Set("text", field(alarm, "text")).
			Set("reason", field(alarm, "reason")).
			Set("alarm", alarmID).
			Set("run", field(alarm, "run"))
		if pyStr(field(alarm, "kind")) == "tick" {
			entry.Set("since", field(alarm, "since"))
		}
		add(entry)
	}

	waiting := append(append([]*store.TicketData{}, questionRows...), reviewRows...)
	ticketsByRow := map[*store.TicketData]*pyjson.Object{}
	for _, row := range waiting {
		ticket, err := Ticket(row)
		if err != nil {
			return nil, err
		}
		ticketsByRow[row] = ticket
	}
	sort.SliceStable(waiting, func(left, right int) bool {
		leftID := pyStr(field(ticketsByRow[waiting[left]], "id"))
		rightID := pyStr(field(ticketsByRow[waiting[right]], "id"))
		return ticketNumber(leftID) < ticketNumber(rightID)
	})
	for _, row := range waiting {
		ticket := ticketsByRow[row]
		comments := asArray(field(ticket, "comments"))
		var last *pyjson.Object
		if len(comments) > 0 {
			last = asObject(comments[len(comments)-1])
		}
		kind := "question"
		at := field(ticket, "updated_at")
		if pyStr(field(ticket, "status")) == "review" {
			kind = "review"
		} else if last != nil {
			at = field(last, "at")
		}
		from := field(ticket, "assignee")
		text := field(ticket, "title")
		if last != nil {
			from = field(last, "author")
			text = field(last, "text")
		}
		add(pyjson.New().
			Set("id", fmt.Sprintf("%s:%s:%s", kind, pyStr(field(ticket, "id")), pyStr(at))).
			Set("kind", kind).
			Set("ticket", field(ticket, "id")).
			Set("at", at).
			Set("from", orDefault(from, "heddle")).
			Set("text", pySlice(text, 300)))
	}

	for _, event := range attentionRows {
		ticketID := eventString(event.Ticket)
		if stalledIDs[ticketID] {
			continue
		}
		text := eventString(event.Text)
		target := eventString(event.Target)
		reason := eventString(event.Reason)
		actor := pyStr(eventActor(event))
		agent := ""
		var summary string
		switch text {
		case "unterdrückt: ping-pong":
			summary = "Ping-Pong zwischen " + actor + " und " + target
		case "unterdrückt: voll":
			summary = "Start fehlgeschlagen: " + target + " (voll)"
		case "rücksetzen: check rot":
			summary = "Merge zurückgesetzt: " + reason
			agent = target
		default:
			summary = "Start fehlgeschlagen: " + target
			if reason != "" {
				summary += " — " + reason
			}
			agent = target
		}
		if agent == "" {
			reason = ""
		}
		var at any
		if event.At.Valid {
			at = event.At.Int64
		}
		var ticketValue any
		if event.Ticket.Valid {
			ticketValue = event.Ticket.String
		}
		add(pyjson.New().
			Set("id", fmt.Sprintf("attention:%s:%s:%s:%s", ticketID, pyStr(at), target, summary)).
			Set("kind", "attention").
			Set("ticket", ticketValue).
			Set("at", at).
			Set("from", "heddle").
			Set("text", summary).
			Set("agent", agent).
			Set("reason", reason))
	}

	for _, row := range approvalRows {
		data := pyjson.New()
		if row.Data.Valid && row.Data.String != "" {
			if parsed, err := pyjson.Parse([]byte(row.Data.String)); err == nil {
				if object := asObject(parsed); object != nil {
					data = object
				}
			}
		}
		paused := fieldObject(data, "paused_at")
		if paused == nil || pyStr(field(paused, "kind")) != "approval" {
			continue
		}
		text := ""
		if row.Reason.Valid {
			text = row.Reason.String
		}
		text = strings.TrimPrefix(text, "Freigabe offen: ")
		var at any
		if row.UpdatedAt.Valid {
			at = row.UpdatedAt.Int64
		}
		add(pyjson.New().
			Set("id", fmt.Sprintf("approval:%d", row.ID)).
			Set("kind", "approval").
			Set("ticket", "").
			Set("at", at).
			Set("from", "flow").
			Set("text", text).
			Set("run", orDefault(field(paused, "node"), "")).
			Set("reason", row.Workflow))
	}

	proposalTickets := make([]*pyjson.Object, 0, len(allRows))
	for _, row := range allRows {
		ticket, err := Ticket(row)
		if err != nil {
			return nil, err
		}
		proposalTickets = append(proposalTickets, ticket)
	}

	// Erst alle Lehren, dann alle Entscheidungen – wie fablib.index._inbox.
	for _, ticket := range proposalTickets {
		ticketID := pyStr(field(ticket, "id"))
		repo := orDefault(field(ticket, "repo"), "")
		for _, value := range asArray(field(ticket, "lesson_proposals")) {
			proposal := asObject(value)
			if proposal == nil {
				continue
			}
			add(pyjson.New().
				Set("id", fmt.Sprintf("lesson:%s:%s", ticketID, pyStr(field(proposal, "id")))).
				Set("kind", "lesson").
				Set("ticket", ticketID).
				Set("at", field(proposal, "at")).
				Set("from", orDefault(field(proposal, "by"), "heddle")).
				Set("text", strOrEmpty(field(proposal, "text"))).
				Set("proposal", field(proposal, "id")).
				Set("repo", repo))
		}
	}
	for _, ticket := range proposalTickets {
		ticketID := pyStr(field(ticket, "id"))
		repo := orDefault(field(ticket, "repo"), "")
		for _, value := range asArray(field(ticket, "decision_proposals")) {
			proposal := asObject(value)
			if proposal == nil {
				continue
			}
			add(pyjson.New().
				Set("id", fmt.Sprintf("decision:%s:%s", ticketID, pyStr(field(proposal, "id")))).
				Set("kind", "decision").
				Set("ticket", ticketID).
				Set("at", field(proposal, "at")).
				Set("from", orDefault(field(proposal, "by"), "heddle")).
				Set("text", strOrEmpty(field(proposal, "text"))).
				Set("reason", orDefault(field(proposal, "reason"), "")).
				Set("proposal", field(proposal, "id")).
				Set("repo", repo))
		}
	}

	sort.SliceStable(entries, func(left, right int) bool {
		return entries[left].at > entries[right].at
	})
	out := make(pyjson.Array, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.object)
	}
	return out, nil
}

func eventActor(event store.Event) any {
	if !event.Actor.Valid {
		return nil
	}
	return event.Actor.String
}

func sortAt(value any) int64 {
	if !truthy(value) {
		return 0
	}
	number, _ := toInt(value)
	return number
}

// intValue liest eine Zahl aus einem JSON-Wert; Wahrheitswerte zählen als 0
// bzw. 1.
func intValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func ticketNumber(id string) int64 {
	parts := strings.Split(id, "-")
	number, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		return 0
	}
	return number
}
