// Regeln und Helfer des Ticks: Blocker, Prüferwunsch, Erwähnungen und die
// Sofortmeldung beendeter Sessions.
package tick

import (
	"errors"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/sessions"
	"github.com/thilob97/heddle/internal/wake"
)

// blocker ist ein offener Vorgänger aus `blocked_by`.
type blocker struct {
	id      string
	status  string
	stamp   int64
	missing bool
	object  *jsonv.Object
}

// openBlockers liefert die nicht erledigten Vorgänger eines Tickets;
// fehlende zählen als offen.
func openBlockers(ticket *jsonv.Object, byID map[string]*jsonv.Object) ([]blocker, error) {
	found := []blocker{}
	value, _ := ticket.Get("blocked_by")
	for _, item := range arrayOf(value) {
		id, ok := item.(string)
		if !ok {
			continue
		}
		other, exists := byID[id]
		if !exists {
			found = append(found, blocker{id: id, status: "fehlt", missing: true})
			continue
		}
		status := ticketText(other, "status")
		if status == "done" || status == "dropped" {
			continue
		}
		found = append(found, blocker{
			id: id, status: status, stamp: stamp(other), object: other,
		})
	}
	return found, nil
}

// stalledBlocker meldet, ob dieser Vorgänger stockt.
func stalledBlocker(item blocker, byID map[string]*jsonv.Object, now int64,
	cfg map[string]int) (bool, error) {
	if item.missing {
		return true, nil
	}
	if item.status == "todo" {
		open, err := openBlockers(item.object, byID)
		if err != nil {
			return false, err
		}
		if len(open) > 0 {
			return false, nil
		}
	}
	return now-item.stamp >= int64(cfg["blocked"])*minute, nil
}

// blockedReason formuliert die offenen Blocker als Text.
func blockedReason(blockers []blocker, now int64) string {
	parts := make([]string, 0, len(blockers))
	for _, item := range blockers {
		if item.missing {
			parts = append(parts, item.id+" (fehlt)")
			continue
		}
		parts = append(parts, item.id+" ("+item.status+") seit "+
			mins(now-item.stamp))
	}
	return "offene Blocker: " + strings.Join(parts, ", ")
}

// reviewRequest liefert den Plan, den Prüfer nach einem neuen Kommentar zu
// wecken.
func reviewRequest(ticket *jsonv.Object, data *roster.Data, teamName string,
	live map[string]jsonv.Value) (planPayload, bool, error) {
	team, hasTeam, err := ticketTeam(data, ticket)
	if err != nil {
		return planPayload{}, false, err
	}
	reviewer := ""
	if hasTeam {
		reviewer = strings.ToLower(strings.TrimSpace(team.Reviewer))
	}
	if reviewer == "" {
		return planPayload{}, false, nil
	}
	comment, at, ok, err := lastMention(ticket, data, []string{reviewer})
	if err != nil || !ok {
		return planPayload{}, false, err
	}
	if value, exists := ticket.Get("verdict"); exists {
		if verdict, isObject := value.(*jsonv.Object); isObject {
			if intValue(verdict, "at") >= at {
				return planPayload{}, false, nil
			}
		}
	}
	if agentLive(ticket, reviewer, teamName, data, live) {
		return planPayload{}, false, nil
	}
	return planPayload{
		agent:  reviewer,
		at:     at,
		author: textOrQuestion(comment, "author"),
		text:   objectText(comment, "text"),
	}, true, nil
}

// mentionRequest liefert den Plan, die zuletzt erwähnte, noch unbeantwortete
// Person zu wecken.
func mentionRequest(ticket *jsonv.Object, data *roster.Data, teamName string,
	live map[string]jsonv.Value) (planPayload, bool, error) {
	reviewer := ""
	if team, hasTeam, err := ticketTeam(data, ticket); err != nil {
		return planPayload{}, false, err
	} else if hasTeam {
		reviewer = strings.ToLower(team.Reviewer)
	}
	type mention struct {
		comment *jsonv.Object
		name    string
	}
	names := []mention{}
	value, _ := ticket.Get("comments")
	comments := arrayOf(value)
	for index := len(comments) - 1; index >= 0; index-- {
		comment, ok := comments[index].(*jsonv.Object)
		if !ok {
			continue
		}
		found, err := commentMentions(comment, data)
		if err != nil {
			return planPayload{}, false, err
		}
		for _, name := range found {
			if contains(nobody, name) || name == reviewer {
				continue
			}
			names = append(names, mention{comment: comment, name: name})
		}
		if len(names) > 0 {
			break
		}
	}
	for _, item := range names {
		if answered(ticket, item.comment, item.name) {
			continue
		}
		if agentLive(ticket, item.name, teamName, data, live) {
			continue
		}
		return planPayload{
			agent:  item.name,
			at:     intValue(item.comment, "at"),
			author: textOrQuestion(item.comment, "author"),
			text:   objectText(item.comment, "text"),
		}, true, nil
	}
	return planPayload{}, false, nil
}

// textOrQuestion liest ein Textfeld und setzt "?" bei leerem Wert.
func textOrQuestion(object *jsonv.Object, key string) string {
	text := objectText(object, key)
	if text == "" {
		return "?"
	}
	return text
}

// lastMention sucht den letzten Kommentar, der einen der Namen erwähnt.
func lastMention(ticket *jsonv.Object, data *roster.Data,
	wanted []string) (*jsonv.Object, int64, bool, error) {
	value, _ := ticket.Get("comments")
	comments := arrayOf(value)
	for index := len(comments) - 1; index >= 0; index-- {
		comment, ok := comments[index].(*jsonv.Object)
		if !ok {
			continue
		}
		found, err := commentMentions(comment, data)
		if err != nil {
			return nil, 0, false, err
		}
		for _, name := range wanted {
			if contains(found, name) {
				return comment, intValue(comment, "at"), true, nil
			}
		}
	}
	return nil, 0, false, nil
}

// answered meldet, ob eine spätere Zeile des Erwähnten antwortet.
func answered(ticket *jsonv.Object, mention *jsonv.Object, name string) bool {
	seen := false
	value, _ := ticket.Get("comments")
	for _, item := range arrayOf(value) {
		comment, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		if comment == mention {
			seen = true
		}
		if seen && strings.ToLower(objectText(comment, "author")) == name {
			return true
		}
	}
	return false
}

// commentMentions liefert die erwähnten Namen eines Kommentars in
// Kleinbuchstaben.
func commentMentions(comment *jsonv.Object, data *roster.Data) ([]string, error) {
	value, _ := comment.Get("mentions")
	if list, ok := value.(jsonv.Array); ok && len(list) > 0 {
		out := make([]string, 0, len(list))
		for _, item := range list {
			text, err := textValue(item)
			if err != nil {
				return nil, err
			}
			out = append(out, strings.ToLower(text))
		}
		return out, nil
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return nil, err
	}
	return wake.Mentions(objectText(comment, "text"), known), nil
}

// textValue formatiert einen Wert als Text für Erwähnungen.
func textValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case nil:
		return "None", nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case int:
		return strconv.Itoa(typed), nil
	case float64:
		return jsonv.FormatFloat(typed), nil
	}
	return "", errors.New("Erwähnung ist kein Text")
}

// agentLive meldet, ob für den Agenten ein passendes Terminal läuft.
func agentLive(ticket *jsonv.Object, name, teamName string, data *roster.Data,
	live map[string]jsonv.Value) bool {
	id := ticketText(ticket, "id")
	targets := map[string]bool{}
	var team *string
	if teamName != "" {
		team = &teamName
	}
	targets[hc.TerminalName(name, id, team)] = true
	if teamName != "" && data != nil {
		legacy, err := wake.LegacyTeamName(data)
		if err == nil && teamName == legacy {
			targets[hc.TerminalName(name, id, nil)] = true
		}
	}
	value, _ := ticket.Get("sessions")
	for _, item := range arrayOf(value) {
		session, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		if objectText(session, "agent") == name && objectText(session, "name") != "" {
			targets[objectText(session, "name")] = true
		}
	}
	for target := range targets {
		if target == "" {
			continue
		}
		if _, exists := live[target]; exists {
			return true
		}
	}
	return false
}

// endedReason fasst beendete Sessions als Grund zusammen.
func endedReason(items []sessions.Item) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		name := objectText(item.Session, "name")
		if name == "" {
			name = "Session"
		}
		summary := item.Summary
		if summary == "" {
			summary = "beendet"
		}
		parts = append(parts, name+": "+summary)
	}
	return "beendet: " + strings.Join(parts, "; ")
}
