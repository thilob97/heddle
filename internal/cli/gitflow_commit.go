// Gemeinsame Schreibschritte der Git-Abläufe: Revision prüfen, fremde
// Kommentare übernehmen, Ticket speichern und danach wecken.
package cli

import (
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

// commitTicketRevision entspricht cli._commit: Revision vergleichen, fremde
// Kommentare übernehmen, speichern und die neue Revision liefern.
func commitTicketRevision(db *store.DB, ticket *pyjson.Object, rev string) (string, error) {
	var updated string
	id := textField(ticket, "id")
	err := db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(id, fresh)
		}
		takeFreshComments(ticket, fresh)
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := lifecycle.FinishIDs(db, tx, []string{id}); err != nil {
			return err
		}
		value, err := revisionAfterSave(db, id)
		if err != nil {
			return err
		}
		updated = value
		return nil
	})
	if err != nil {
		return "", err
	}
	return updated, nil
}

// runAfterCommit entspricht cli._run_after_commit: Wecken erst nach dem
// erfolgreichen Commit; Kommentare und Ereignisse des Weckens zieht ein
// zweiter Commit nach.
func runAfterCommit(db *store.DB, ticket *pyjson.Object, rev string,
	action func(*store.Tx) error) (string, error) {
	if action == nil {
		return rev, nil
	}
	var updated string
	id := textField(ticket, "id")
	err := db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(id, fresh)
		}
		takeFreshComments(ticket, fresh)
		if err := action(tx); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := lifecycle.FinishIDs(db, tx, []string{id}); err != nil {
			return err
		}
		value, err := revisionAfterSave(db, id)
		if err != nil {
			return err
		}
		updated = value
		return nil
	})
	if err != nil {
		return "", err
	}
	return updated, nil
}

// takeFreshComments entspricht cli._take_fresh_comments: inzwischen
// hinzugekommene Kommentare übernehmen, eigene nicht doppeln.
func takeFreshComments(ticket, fresh *pyjson.Object) {
	own := map[commentKey]bool{}
	raw, _ := ticket.Get("comments")
	if list, ok := raw.(pyjson.Array); ok {
		for _, value := range list {
			if comment, ok := value.(*pyjson.Object); ok {
				own[commentKeyOf(comment)] = true
			}
		}
	}
	freshRaw, _ := fresh.Get("comments")
	freshList, _ := freshRaw.(pyjson.Array)
	appended := pyjson.Array{}
	if list, ok := raw.(pyjson.Array); ok {
		appended = append(appended, list...)
	}
	for _, value := range freshList {
		comment, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		key := commentKeyOf(comment)
		if own[key] {
			continue
		}
		appended = append(appended, comment)
		own[key] = true
	}
	ticket.Set("comments", appended)
}

type commentKey struct {
	at     string
	author string
	text   string
}

func commentKeyOf(comment *pyjson.Object) commentKey {
	at, _ := comment.Get("at")
	author, _ := comment.Get("author")
	text, _ := comment.Get("text")
	return commentKey{at: scalarKey(at), author: scalarKey(author), text: scalarKey(text)}
}

func scalarKey(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int64:
		return pyjson.Float(float64(typed))
	case float64:
		return pyjson.Float(typed)
	case bool:
		if typed {
			return "True"
		}
		return "False"
	}
	return ""
}

// addCommentMentions entspricht wake.add_comment mit vorab aufgelösten
// Erwähnungen.
func addCommentMentions(db *store.DB, tx *store.Tx, ticket *pyjson.Object,
	author, text string, known map[string]bool) error {
	return lifecycle.AddCommentWithMentions(db, tx, ticket, author, text,
		wake.Mentions(text, known))
}

// commitHandoverComment entspricht dem Kommentar-Commit im Konflikt- und
// Rot-Pfad von cmd_handover.
func commitHandoverComment(db *store.DB, shell *ticketShell, actor, text string,
	known map[string]bool, rev string) error {
	return db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, shell.id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(shell.id, fresh)
		}
		takeFreshComments(shell.ticket, fresh)
		if err := addCommentMentions(db, tx, shell.ticket, actor, text, known); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, shell.ticket, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{shell.id})
	})
}

// mergeRedText entspricht cli._merge_red_text.
func mergeRedText(ticket *pyjson.Object, base, ref, head, tree string, report pipeline.Result) string {
	assignee := textField(ticket, "assignee")
	if assignee == "" {
		assignee = "zuständig"
	}
	detail := report.Tail
	if detail == "" {
		detail = "keine Ausgabe"
	}
	id := textField(ticket, "id")
	branch := textField(ticket, "branch")
	return "@" + assignee + " Der Merge-Stand von " + branch + " mit " + base +
		" (" + ref + " @ " + short(head) + ", Tree " + short(tree) +
		") ist rot, obwohl der Branch selbst grün ist:\n" + detail + "\n" +
		"Bitte den Branch auf den aktuellen Stand von " + base + " bringen, " +
		"`heddle verify " + id + "` und erneut `heddle handover " + id + "`."
}

// ticketEvent ist ein noch nicht geschriebenes Ereignis. Python sammelt sie
// in `store.deferred_events()` und schreibt sie beim Commit; ein CAS-Konflikt
// verwirft sie dann.
type ticketEvent struct {
	kind   string
	ticket string
	actor  string
	target string
	text   string
	reason string
}

// stageComment entspricht wake.add_comment ohne sofortigen Schreibzugriff:
// Kommentar am Ticket, Autor aus `waiting`, Stillstand weg, Ereignis gepuffert.
func stageComment(ticket *pyjson.Object, author, text string, known map[string]bool,
	events *[]ticketEvent) error {
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	rawComments, _ := ticket.Get("comments")
	comments, ok := rawComments.(pyjson.Array)
	if !ok && rawComments != nil {
		return UserError{Msg: "Ticket-Feld comments ist keine Liste"}
	}
	number := int64(len(comments))
	for _, value := range comments {
		comment, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		if raw, ok := comment.Get("n"); ok {
			if candidate, ok := raw.(int64); ok && candidate > number {
				number = candidate
			}
		}
	}
	number++
	mentions := pyjson.Array{}
	for _, name := range wake.Mentions(text, known) {
		mentions = append(mentions, name)
	}
	comment := pyjson.New().
		Set("n", number).
		Set("at", at).
		Set("author", author).
		Set("text", text).
		Set("mentions", mentions)
	appended := make(pyjson.Array, 0, len(comments)+1)
	appended = append(appended, comments...)
	appended = append(appended, comment)
	ticket.Set("comments", appended)
	waiting := ticketStringArray(ticket, "waiting")
	kept := []string{}
	for _, name := range waiting {
		if strings.ToLower(name) != strings.ToLower(author) {
			kept = append(kept, name)
		}
	}
	ticket.Set("waiting", ticketStringList(kept))
	*ticket = *withoutKey(ticket, "stall")
	id := textField(ticket, "id")
	*events = append(*events, ticketEvent{kind: "comment", ticket: id,
		actor: author, text: text})
	return nil
}

// stageEvent merkt ein Ereignis für den nächsten Commit vor.
func stageEvent(events *[]ticketEvent, kind, ticket, actor, target, text, reason string) {
	*events = append(*events, ticketEvent{kind: kind, ticket: ticket, actor: actor,
		target: target, text: text, reason: reason})
}

// commitTicketEvents entspricht cli._commit samt gepufferten Ereignissen.
func commitTicketEvents(db *store.DB, ticket *pyjson.Object, rev string,
	events *[]ticketEvent) (string, error) {
	var updated string
	id := textField(ticket, "id")
	err := db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(id, fresh)
		}
		takeFreshComments(ticket, fresh)
		for _, event := range *events {
			if err := db.AppendEvent(tx, event.kind, event.ticket, event.actor,
				event.target, event.text, event.reason); err != nil {
				return err
			}
		}
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := lifecycle.FinishIDs(db, tx, []string{id}); err != nil {
			return err
		}
		value, err := revisionAfterSave(db, id)
		if err != nil {
			return err
		}
		updated = value
		return nil
	})
	if err != nil {
		return "", err
	}
	*events = (*events)[:0]
	return updated, nil
}

// revisionAfterSave entspricht dem erneuten store.load nach dem Commit: die
// Vorgabewerte des Ladens sind für die Revision maßgeblich.
func revisionAfterSave(db *store.DB, id string) (string, error) {
	fresh, err := lifecycle.LoadTicket(db, id)
	if err != nil {
		return "", err
	}
	return ticketRevision(fresh)
}
