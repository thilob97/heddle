// `comment`: einen Kommentar anhängen. Nur ohne Erwähnung (`@name`) läuft
// der Befehl hier; jede Erwähnung kann jemanden wecken und gehört der
// Python-CLI.
package lifecycle

import (
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// Comment entspricht cli.cmd_comment auf dem Pfad ohne Erwähnung.
func Comment(db *store.DB, rawID, actor, text string) (string, error) {
	if pyStrip(text) == "" {
		return "", failf("Der Kommentar ist leer")
	}
	// Python lädt den Roster vor der Sperre; Fehler bleiben seine.
	if _, err := loadRoster(db, true); err != nil {
		return "", err
	}
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		ticket, err = addComment(db, tx, ticket, actor, text)
		if err != nil {
			return err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return "", nil
}

// addComment entspricht wake.add_comment ohne Erwähnungen: Nummer, Autor
// aus `waiting`, Stillstand weg, comment-Ereignis.
func addComment(db *store.DB, tx *store.Tx, ticket *pyjson.Object, author, text string) (*pyjson.Object, error) {
	return addCommentMentions(db, tx, ticket, author, text, nil)
}

// addCommentMentions entspricht wake.add_comment samt den aufgelösten
// Erwähnungen; `mentions` leer heißt keine.
func addCommentMentions(db *store.DB, tx *store.Tx, ticket *pyjson.Object, author, text string, mentions []string) (*pyjson.Object, error) {
	at, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	rawComments, _ := ticket.Get("comments")
	comments := arrayOf(rawComments)
	if comments == nil && truthy(rawComments) {
		return nil, failf("Ticket-Feld comments ist keine Liste")
	}
	number := int64(len(comments)) + 1
	for _, value := range comments {
		comment := objectOf(value)
		if comment == nil {
			continue
		}
		stored, _ := comment.Get("n")
		if candidate, ok := stored.(int64); ok && candidate > number {
			number = candidate
		}
	}
	mentionValues := make(pyjson.Array, 0, len(mentions))
	for _, name := range mentions {
		mentionValues = append(mentionValues, name)
	}
	comment := pyjson.New().
		Set("n", number).
		Set("at", at).
		Set("author", author).
		Set("text", text).
		Set("mentions", mentionValues)
	appended := make(pyjson.Array, 0, len(comments)+1)
	appended = append(appended, comments...)
	appended = append(appended, comment)
	ticket.Set("comments", appended)

	rawWaiting, _ := ticket.Get("waiting")
	waiting := arrayOf(rawWaiting)
	if waiting == nil && truthy(rawWaiting) {
		return nil, failf("Ticket-Feld waiting ist keine Liste")
	}
	kept := make(pyjson.Array, 0, len(waiting))
	for _, item := range waiting {
		name, ok := item.(string)
		if !ok {
			return nil, failf("Ticket-Feld waiting enthält keinen Namen")
		}
		if strings.ToLower(name) == strings.ToLower(author) {
			continue
		}
		kept = append(kept, item)
	}
	ticket.Set("waiting", kept)
	ticket = withoutKeys(ticket, "stall")

	id, err := ticketText(ticket, "id")
	if err != nil {
		return nil, err
	}
	if err := db.AppendEvent(tx, "comment", id, author, "", text, ""); err != nil {
		return nil, err
	}
	return ticket, nil
}

// HasMention entspricht wake.MENTION_RE.search: gibt es im Text eine
// Erwähnung? Nicht-ASCII im Umfeld einer Erwähnung entscheidet Python.
func HasMention(text string) bool {
	runes := []rune(text)
	for index, runeValue := range runes {
		if runeValue != '@' {
			continue
		}
		if index > 0 && mentionPrefix(runes[index-1]) {
			continue
		}
		if index+1 >= len(runes) {
			continue
		}
		first := runes[index+1]
		if !asciiLetter(first) {
			if first > 0x7f {
				return true
			}
			continue
		}
		return true
	}
	return false
}

// mentionPrefix ist die Zeichenklasse aus dem Lookbehind von MENTION_RE.
func mentionPrefix(runeValue rune) bool {
	if asciiLetter(runeValue) || runeValue >= '0' && runeValue <= '9' {
		return true
	}
	switch runeValue {
	case '.', '_', '%', '+', '-':
		return true
	}
	return false
}

// asciiLetter entspricht [A-Za-z].
func asciiLetter(runeValue rune) bool {
	return runeValue >= 'a' && runeValue <= 'z' || runeValue >= 'A' && runeValue <= 'Z'
}

// pyStrip entspricht str.strip().
func pyStrip(text string) string {
	return strings.TrimFunc(text, pythonSpace)
}

// pyRStrip entspricht str.rstrip().
func pyRStrip(text string) string {
	return strings.TrimRightFunc(text, pythonSpace)
}
