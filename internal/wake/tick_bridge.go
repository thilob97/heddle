// Brücke für den Tick: die Weckregeln, dazu die Schwellen der Ping-Pong-Bremse
// und die Teams in expandierter Form.
package wake

import (
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// StartFailed ist das Weckergebnis eines fehlgeschlagenen Starts.
const StartFailed = startFailedText

// PingWindowMS ist das Zeitfenster der Ping-Pong-Bremse.
const PingWindowMS = pingWindow

// PingLimit ist die Zahl zugestellter Weckungen, ab der gebremst wird.
const PingLimit = pingLimit

// Once behandelt eine Aktion ohne Ereignis, Kommentar oder Retry.
// `result` ist der Wecktext (leer heißt: keine Weckung), `line` die
// Terminalzeile, `address` das erreichte Terminal.
func Once(db *store.DB, tx *store.Tx, ticket *jsonv.Object, name, author, text string,
	data *roster.Data) (result, line string, address *string, reason string, err error) {
	sendText := text
	result, line, address, reason, err = one(db, tx, ticket, name, author, text,
		data, Options{}, &sendText)
	return result, line, address, reason, err
}

// CountWakes zählt die zugestellten Weckungen eines Tickets an ein Ziel seit
// `since`.
func CountWakes(tx *store.Tx, ticket, target string, since int64) (int, error) {
	return countWakes(tx, ticket, target, since, delivered)
}

// Message baut den Wecktext für eine Erwähnung in einem Ticket.
func Message(ticket *jsonv.Object, author, name, text string) (string, error) {
	return message(ticket, author, name, text)
}

// Teams liefert alle Teams in expandierter Form; ohne Roster bleibt die Liste
// leer.
func Teams(data *roster.Data) ([]Team, error) {
	if data == nil {
		return nil, nil
	}
	return teams(data)
}
