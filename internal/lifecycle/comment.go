// `comment`: einen Kommentar anhängen. Nur ohne Erwähnung (`@name`) läuft
// der Befehl hier; Erwähnungen wecken über AddCommentWithMentions.
package lifecycle

import (
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Comment hängt einen Kommentar ohne Erwähnung an.
func Comment(db *store.DB, rawID, actor, text string) (string, error) {
	if trimText(text) == "" {
		return "", failf("Der Kommentar ist leer")
	}
	// Der Roster wird vor der Sperre geladen; Fehler bleiben seine.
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

// addComment hängt einen Kommentar ohne Erwähnungen an: Nummer vergeben,
// Autor aus `waiting` entfernen, Stillstand löschen, comment-Ereignis
// schreiben.
func addComment(db *store.DB, tx *store.Tx, ticket *jsonv.Object, author, text string) (*jsonv.Object, error) {
	return addCommentMentions(db, tx, ticket, author, text, nil)
}

// addCommentMentions hängt einen Kommentar an und übernimmt die aufgelösten
// Erwähnungen; leeres `mentions` heißt keine.
func addCommentMentions(db *store.DB, tx *store.Tx, ticket *jsonv.Object, author, text string, mentions []string) (*jsonv.Object, error) {
	at, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	rawComments, _ := ticket.Get("comments")
	comments := arrayOf(rawComments)
	if comments == nil && isTruthy(rawComments) {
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
	mentionValues := make(jsonv.Array, 0, len(mentions))
	for _, name := range mentions {
		mentionValues = append(mentionValues, name)
	}
	comment := jsonv.New().
		Set("n", number).
		Set("at", at).
		Set("author", author).
		Set("text", text).
		Set("mentions", mentionValues)
	appended := make(jsonv.Array, 0, len(comments)+1)
	appended = append(appended, comments...)
	appended = append(appended, comment)
	ticket.Set("comments", appended)

	rawWaiting, _ := ticket.Get("waiting")
	waiting := arrayOf(rawWaiting)
	if waiting == nil && isTruthy(rawWaiting) {
		return nil, failf("Ticket-Feld waiting ist keine Liste")
	}
	kept := make(jsonv.Array, 0, len(waiting))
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

// HasMention meldet, ob der Text eine Erwähnung enthält; ein
// Nicht-ASCII-Zeichen nach dem @ zählt ebenfalls als eine.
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

// mentionPrefix meldet, ob ein Zeichen vor dem @ eine Erwähnung ausschließt:
// Buchstabe, Ziffer oder eines von . _ % + -.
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

// asciiLetter meldet, ob das Zeichen ein ASCII-Buchstabe ist.
func asciiLetter(runeValue rune) bool {
	return runeValue >= 'a' && runeValue <= 'z' || runeValue >= 'A' && runeValue <= 'Z'
}

// trimText entfernt Leerraum an beiden Rändern.
func trimText(text string) string {
	return strings.TrimSpace(text)
}

// trimRightText entfernt Leerraum am rechten Rand.
func trimRightText(text string) string {
	return strings.TrimRightFunc(text, unicode.IsSpace)
}
