// Textausgaben für Menschen: Ticket, Inbox-Zeile und Zeitangaben.
package index

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// FmtMS liefert „—“ für 0/nil, sonst lokale Zeit ohne Sekunden.
func FmtMS(value any) string {
	if !isTruthy(value) {
		return "—"
	}
	milliseconds, ok := toInt(value)
	if !ok {
		return "—"
	}
	return time.UnixMilli(milliseconds).In(time.Local).Format("2006-01-02 15:04")
}

// ShortHead kürzt auf höchstens sieben Zeichen.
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

func field(object *jsonv.Object, key string) any {
	value, _ := object.Get(key)
	return value
}

func fieldObject(object *jsonv.Object, key string) *jsonv.Object {
	return asObject(field(object, key))
}

// acceptLine liefert eine Zeile Fortschritt oder einen leeren Text.
func acceptLine(ticket *jsonv.Object) string {
	steps := fieldObject(fieldObject(ticket, "accept"), "steps")
	if steps == nil || steps.Len() == 0 {
		return ""
	}
	order := []string{"cleaned", "done"}
	pr := fieldObject(ticket, "pr")
	switch {
	case steps.Has("pushed") || steps.Has("pr_merged") || (pr != nil && isTruthy(field(pr, "url"))):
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

// costRows paart Kostenzeilen nach gleichem Namen, sonst nach gleicher
// Position.
func costRows(ticket, cost *jsonv.Object) [][2]*jsonv.Object {
	rows := asArray(field(cost, "sessions"))
	used := make([]bool, len(rows))
	var pairs [][2]*jsonv.Object
	for index, sessionValue := range asArray(field(ticket, "sessions")) {
		session := asObject(sessionValue)
		var row *jsonv.Object
		name := field(session, "name")
		if isTruthy(name) {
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
		pairs = append(pairs, [2]*jsonv.Object{session, row})
	}
	return pairs
}

// FormatCost formatiert einen Kostenwert als Dollar-Betrag; Unbekanntes wird
// zu „—“.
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

// FormatDuration formatiert Millisekunden als Minuten oder Stunden und
// Minuten; Unbekanntes wird zu „—“.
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

func costSection(ticket, cost *jsonv.Object) []string {
	lines := []string{"", "## Kosten"}
	for _, pair := range costRows(ticket, cost) {
		session, row := pair[0], pair[1]
		text := "- " + orDefault(field(session, "agent"), "—") + " · " +
			orDefault(field(session, "name"), "—") + " · " +
			FormatCost(field(row, "cost"))
		if source := field(row, "source"); isTruthy(source) {
			text += " · " + formatText(source)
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

func waitSection(waits *jsonv.Object) []string {
	lines := []string{"", "## Liegezeiten"}
	for _, value := range asArray(field(waits, "stages")) {
		stage := asObject(value)
		lines = append(lines, "- "+formatText(field(stage, "label"))+": "+
			FormatDuration(field(stage, "ms")))
	}
	return lines
}

// splitLines teilt an den in Protokollen üblichen Zeilentrennzeichen.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	return strings.Split(normalized, "\n")
}

// TicketText baut die Textausgabe eines Tickets.
func TicketText(ticket *jsonv.Object, children []*jsonv.Object, cost, waits *jsonv.Object, events []store.Event) string {
	lines := []string{
		"# " + formatText(field(ticket, "id")) + " " + formatText(field(ticket, "title")),
		"",
	}
	meta := []string{
		"Status: " + formatText(field(ticket, "status")),
		"Zuständig: " + orDefault(field(ticket, "assignee"), "—"),
		"Repo: " + orDefault(field(ticket, "repo"), "—"),
		"Basis: " + orDefault(field(ticket, "base"), "—"),
		"Branch: " + orDefault(field(ticket, "branch"), "—"),
		"Worktree: " + orDefault(field(ticket, "worktree"), "—"),
	}
	if isTruthy(field(ticket, "no_change")) {
		meta = append(meta, "ohne Änderung: keine Commits über der Basis")
	}
	if parent := field(ticket, "parent"); isTruthy(parent) {
		meta = append(meta, "Eltern-Ticket: "+formatText(parent))
	}
	if flow := fieldObject(ticket, "flow"); flow != nil && isTruthy(field(flow, "workflow")) {
		meta = append(meta, fmt.Sprintf(
			"gehört zu Workflow %s, Lauf %s, Schritt %s",
			formatText(field(flow, "workflow")), formatText(field(flow, "run")), formatText(field(flow, "step"))))
	}
	lines = append(lines, meta...)
	if accept := acceptLine(ticket); accept != "" {
		lines = append(lines, accept)
	}
	if waiting := field(ticket, "waiting"); isTruthy(waiting) {
		lines = append(lines, "Wartet auf: "+joinText(waiting))
	}
	if blocked := field(ticket, "blocked_by"); isTruthy(blocked) {
		lines = append(lines, "Blockiert durch: "+joinText(blocked))
	}
	checksValue := field(ticket, "checks")
	checks := asObject(checksValue)
	if isTruthy(checksValue) && checks != nil {
		lines = append(lines, fmt.Sprintf(
			"Checks: %s auf HEAD %s (%s)",
			formatText(field(checks, "state")), ShortHead(field(checks, "head")), FmtMS(field(checks, "at"))))
	}
	verdictValue := field(ticket, "verdict")
	verdict := asObject(verdictValue)
	if isTruthy(verdictValue) && verdict != nil {
		lines = append(lines, fmt.Sprintf(
			"Urteil: %s von %s auf HEAD %s (%s)",
			formatText(field(verdict, "state")), formatText(field(verdict, "by")),
			ShortHead(field(verdict, "head")), FmtMS(field(verdict, "at"))))
	}
	lines = append(lines, "")
	body := ""
	if value := field(ticket, "body"); isTruthy(value) {
		body = formatText(value)
	}
	lines = append(lines, strings.TrimRightFunc(body, unicode.IsSpace))

	if attachments := asArray(field(ticket, "attachments")); len(attachments) > 0 {
		lines = append(lines, "", "## Anhänge")
		for _, value := range attachments {
			item := asObject(value)
			lines = append(lines, fmt.Sprintf("- ![%s](%s)",
				formatText(field(item, "name")), formatText(field(item, "path"))))
		}
	}
	if isTruthy(checksValue) && checks != nil && isTruthy(field(checks, "tail")) {
		lines = append(lines, "", "## Letzter Prüflauf", "", "```",
			formatText(field(checks, "tail")), "```")
	}
	if len(children) > 0 {
		done := 0
		for _, child := range children {
			status := formatText(field(child, "status"))
			if status == "done" || status == "dropped" {
				done++
			}
		}
		lines = append(lines, "", fmt.Sprintf("## Unter-Tickets (%d/%d erledigt)", done, len(children)))
		for _, child := range children {
			lines = append(lines, "- "+formatText(field(child, "id"))+" · "+
				formatText(field(child, "status"))+" · "+formatText(field(child, "title")))
		}
	}
	if sessions := asArray(field(ticket, "sessions")); len(sessions) > 0 {
		lines = append(lines, "", "## Sessions")
		for _, value := range sessions {
			session := asObject(value)
			lines = append(lines, "- "+formatText(field(session, "agent"))+" · "+
				formatText(field(session, "name"))+" · "+formatText(field(session, "terminal"))+" · "+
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
		lines = append(lines, costSection(ticket, jsonv.New())...)
	}
	if waits != nil {
		if spans := asObject(waits); spans != nil && len(asArray(field(spans, "stages"))) > 0 {
			lines = append(lines, waitSection(spans)...)
		}
	}
	if comments := field(ticket, "comments"); isTruthy(comments) {
		lines = append(lines, "", "## Verlauf")
		for _, value := range asArray(comments) {
			comment := asObject(value)
			lines = append(lines, "- "+FmtMS(field(comment, "at"))+" · "+
				formatText(field(comment, "author"))+": "+formatText(field(comment, "text")))
		}
	}
	return strings.TrimRightFunc(strings.Join(lines, "\n"), unicode.IsSpace) + "\n"
}

// InboxLine baut die Textzeile eines Inbox-Eintrags.
func InboxLine(entry *jsonv.Object) string {
	return "[" + formatText(field(entry, "kind")) + "] " + formatText(field(entry, "ticket")) +
		" · " + formatText(field(entry, "from")) + " · " + FmtMS(field(entry, "at")) +
		": " + formatText(field(entry, "text"))
}
