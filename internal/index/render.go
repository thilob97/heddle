// Textausgaben für Menschen: Ticket, Inbox-Zeile und Zeitangaben wie in
// fablib.render.
package index

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// FmtMS entspricht render.fmt_ms: „—“ für 0/None, sonst lokale Zeit ohne
// Sekunden.
func FmtMS(value any) string {
	if !truthy(value) {
		return "—"
	}
	milliseconds, ok := toInt(value)
	if !ok {
		return "—"
	}
	return time.UnixMilli(milliseconds).In(time.Local).Format("2006-01-02 15:04")
}

// ShortHead entspricht render.short_head: höchstens sieben Zeichen.
func ShortHead(value any) string {
	return truncate(orDefault(value, "—"), 7)
}

var acceptLabels = map[string]string{
	"pushed":    "gepusht",
	"pr_merged": "PR gemergt",
	"merged":    "gemergt",
	"cleaned":   "aufgeräumt",
	"done":      "fertig",
}

func field(object *pyjson.Object, key string) any {
	value, _ := object.Get(key)
	return value
}

func fieldObject(object *pyjson.Object, key string) *pyjson.Object {
	return asObject(field(object, key))
}

// acceptLine entspricht render._accept_line: eine Zeile Fortschritt oder "".
func acceptLine(ticket *pyjson.Object) string {
	steps := fieldObject(fieldObject(ticket, "accept"), "steps")
	if steps == nil || steps.Len() == 0 {
		return ""
	}
	order := []string{"cleaned", "done"}
	pr := fieldObject(ticket, "pr")
	switch {
	case steps.Has("pushed") || steps.Has("pr_merged") || (pr != nil && truthy(field(pr, "url"))):
		order = []string{"pushed", "pr_merged", "cleaned", "done"}
	case steps.Has("merged"):
		order = []string{"merged", "cleaned", "done"}
	}
	parts := make([]string, 0, len(order))
	for _, name := range order {
		mark := "…"
		if steps.Has(name) {
			mark = "✓"
		}
		parts = append(parts, acceptLabels[name]+" "+mark)
	}
	return "Abnahme: " + strings.Join(parts, " · ")
}

// costRows entspricht render._cost_rows: gleicher Name, sonst gleiche
// Position.
func costRows(ticket, cost *pyjson.Object) [][2]*pyjson.Object {
	rows := asArray(field(cost, "sessions"))
	used := make([]bool, len(rows))
	var pairs [][2]*pyjson.Object
	for index, sessionValue := range asArray(field(ticket, "sessions")) {
		session := asObject(sessionValue)
		var row *pyjson.Object
		name := field(session, "name")
		if truthy(name) {
			for position, candidateValue := range rows {
				candidate := asObject(candidateValue)
				if used[position] {
					continue
				}
				if value, ok := candidate.Get("name"); ok && value == name {
					used[position] = true
					row = candidate
					break
				}
			}
		}
		if row == nil && index < len(rows) && !used[index] {
			used[index] = true
			row = asObject(rows[index])
		}
		if row == nil {
			for position := range rows {
				if !used[position] {
					used[position] = true
					row = asObject(rows[position])
					break
				}
			}
		}
		pairs = append(pairs, [2]*pyjson.Object{session, row})
	}
	return pairs
}

// FormatCost entspricht costs.format_cost.
func FormatCost(value any) string {
	if value == nil {
		return "—"
	}
	number, ok := toFloat(value)
	if !ok {
		return "—"
	}
	if number >= 1 || number <= -1 {
		return fmt.Sprintf("$%.2f", number)
	}
	if number > 0 {
		return fmt.Sprintf("$%.4f", number)
	}
	return "$0.00"
}

// FormatDuration entspricht costs.format_duration.
func FormatDuration(value any) string {
	if value == nil {
		return "—"
	}
	milliseconds, ok := toInt(value)
	if !ok {
		return "—"
	}
	switch {
	case milliseconds == 0:
		return "0 min"
	case milliseconds < 60_000:
		return "< 1 min"
	case milliseconds < 3_600_000:
		return fmt.Sprintf("%d min", milliseconds/60_000)
	}
	hours := milliseconds / 3_600_000
	rest := milliseconds % 3_600_000
	return fmt.Sprintf("%d h %02d min", hours, rest/60_000)
}

func costSection(ticket, cost *pyjson.Object) []string {
	lines := []string{"", "## Kosten"}
	for _, pair := range costRows(ticket, cost) {
		session, row := pair[0], pair[1]
		text := "- " + orDefault(field(session, "agent"), "—") + " · " +
			orDefault(field(session, "name"), "—") + " · " +
			FormatCost(field(row, "cost"))
		if source := field(row, "source"); truthy(source) {
			text += " · " + pyStr(source)
		}
		lines = append(lines, text)
	}
	summary := "Summe: " + FormatCost(field(cost, "total"))
	if maxCost, ok := ticket.Get("max_cost"); ok && maxCost != nil {
		summary += " · Limit: " + FormatCost(maxCost)
	}
	lines = append(lines, "", summary)
	return lines
}

func waitSection(waits *pyjson.Object) []string {
	lines := []string{"", "## Liegezeiten"}
	for _, value := range asArray(field(waits, "stages")) {
		stage := asObject(value)
		lines = append(lines, "- "+pyStr(field(stage, "label"))+": "+
			FormatDuration(field(stage, "ms")))
	}
	return lines
}

// splitLines entspricht str.splitlines für die in Protokollen üblichen
// Trennzeichen.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	return strings.Split(normalized, "\n")
}

// TicketText entspricht render.ticket_text.
func TicketText(ticket *pyjson.Object, children []*pyjson.Object, cost, waits *pyjson.Object, events []store.Event) string {
	lines := []string{
		"# " + pyStr(field(ticket, "id")) + " " + pyStr(field(ticket, "title")),
		"",
	}
	meta := []string{
		"Status: " + pyStr(field(ticket, "status")),
		"Zuständig: " + orDefault(field(ticket, "assignee"), "—"),
		"Repo: " + orDefault(field(ticket, "repo"), "—"),
		"Basis: " + orDefault(field(ticket, "base"), "—"),
		"Branch: " + orDefault(field(ticket, "branch"), "—"),
		"Worktree: " + orDefault(field(ticket, "worktree"), "—"),
	}
	if truthy(field(ticket, "no_change")) {
		meta = append(meta, "ohne Änderung: keine Commits über der Basis")
	}
	if parent := field(ticket, "parent"); truthy(parent) {
		meta = append(meta, "Eltern-Ticket: "+pyStr(parent))
	}
	if flow := fieldObject(ticket, "flow"); flow != nil && truthy(field(flow, "workflow")) {
		meta = append(meta, fmt.Sprintf(
			"gehört zu Workflow %s, Lauf %s, Schritt %s",
			pyStr(field(flow, "workflow")), pyStr(field(flow, "run")), pyStr(field(flow, "step"))))
	}
	lines = append(lines, meta...)
	if accept := acceptLine(ticket); accept != "" {
		lines = append(lines, accept)
	}
	if waiting := field(ticket, "waiting"); truthy(waiting) {
		lines = append(lines, "Wartet auf: "+joinPy(waiting))
	}
	if blocked := field(ticket, "blocked_by"); truthy(blocked) {
		lines = append(lines, "Blockiert durch: "+joinPy(blocked))
	}
	checksValue := field(ticket, "checks")
	checks := asObject(checksValue)
	if truthy(checksValue) && checks != nil {
		lines = append(lines, fmt.Sprintf(
			"Checks: %s auf HEAD %s (%s)",
			pyStr(field(checks, "state")), ShortHead(field(checks, "head")), FmtMS(field(checks, "at"))))
	}
	verdictValue := field(ticket, "verdict")
	verdict := asObject(verdictValue)
	if truthy(verdictValue) && verdict != nil {
		lines = append(lines, fmt.Sprintf(
			"Urteil: %s von %s auf HEAD %s (%s)",
			pyStr(field(verdict, "state")), pyStr(field(verdict, "by")),
			ShortHead(field(verdict, "head")), FmtMS(field(verdict, "at"))))
	}
	lines = append(lines, "")
	body := ""
	if value := field(ticket, "body"); truthy(value) {
		body = pyStr(value)
	}
	lines = append(lines, strings.TrimRightFunc(body, unicode.IsSpace))

	if attachments := asArray(field(ticket, "attachments")); len(attachments) > 0 {
		lines = append(lines, "", "## Anhänge")
		for _, value := range attachments {
			item := asObject(value)
			lines = append(lines, fmt.Sprintf("- ![%s](%s)",
				pyStr(field(item, "name")), pyStr(field(item, "path"))))
		}
	}
	if truthy(checksValue) && checks != nil && truthy(field(checks, "tail")) {
		lines = append(lines, "", "## Letzter Prüflauf", "", "```",
			pyStr(field(checks, "tail")), "```")
	}
	if len(children) > 0 {
		done := 0
		for _, child := range children {
			status := pyStr(field(child, "status"))
			if status == "done" || status == "dropped" {
				done++
			}
		}
		lines = append(lines, "", fmt.Sprintf("## Unter-Tickets (%d/%d erledigt)", done, len(children)))
		for _, child := range children {
			lines = append(lines, "- "+pyStr(field(child, "id"))+" · "+
				pyStr(field(child, "status"))+" · "+pyStr(field(child, "title")))
		}
	}
	if sessions := asArray(field(ticket, "sessions")); len(sessions) > 0 {
		lines = append(lines, "", "## Sessions")
		for _, value := range sessions {
			session := asObject(value)
			lines = append(lines, "- "+pyStr(field(session, "agent"))+" · "+
				pyStr(field(session, "name"))+" · "+pyStr(field(session, "terminal"))+" · "+
				FmtMS(field(session, "started_at")))
		}
	}
	var ended []store.Event
	for _, event := range events {
		if event.Kind.Valid && event.Kind.String == "session_ended" {
			ended = append(ended, event)
		}
	}
	if len(ended) > 0 {
		lines = append(lines, "", "## Beendete Sessions")
		for _, event := range ended {
			at := any(nil)
			if event.At.Valid {
				at = event.At.Int64
			}
			target := any(nil)
			if event.Target.Valid {
				target = event.Target.String
			}
			head := "- " + FmtMS(at) + " · " + orDefault(target, "—")
			reason := ""
			if event.Reason.Valid {
				reason = strings.TrimSpace(event.Reason.String)
			}
			if reason != "" {
				head += ": " + reason
			}
			lines = append(lines, head)
			text := ""
			if event.Text.Valid {
				text = event.Text.String
			}
			for _, textLine := range splitLines(text) {
				lines = append(lines, "  "+textLine)
			}
		}
	}
	if cost != nil {
		if snapshot := asObject(cost); snapshot != nil {
			lines = append(lines, costSection(ticket, snapshot)...)
		}
	} else if maxCost, ok := ticket.Get("max_cost"); ok && maxCost != nil {
		lines = append(lines, costSection(ticket, pyjson.New())...)
	}
	if waits != nil {
		if spans := asObject(waits); spans != nil && len(asArray(field(spans, "stages"))) > 0 {
			lines = append(lines, waitSection(spans)...)
		}
	}
	if comments := field(ticket, "comments"); truthy(comments) {
		lines = append(lines, "", "## Verlauf")
		for _, value := range asArray(comments) {
			comment := asObject(value)
			lines = append(lines, "- "+FmtMS(field(comment, "at"))+" · "+
				pyStr(field(comment, "author"))+": "+pyStr(field(comment, "text")))
		}
	}
	return strings.TrimRightFunc(strings.Join(lines, "\n"), unicode.IsSpace) + "\n"
}

// InboxLine entspricht render.inbox_line.
func InboxLine(entry *pyjson.Object) string {
	return "[" + pyStr(field(entry, "kind")) + "] " + pyStr(field(entry, "ticket")) +
		" · " + pyStr(field(entry, "from")) + " · " + FmtMS(field(entry, "at")) +
		": " + pyStr(field(entry, "text"))
}
