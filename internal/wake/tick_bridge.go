// Brücke für den Tick: dieselben Weckregeln wie wake.once, dazu die
// Schwellen der Ping-Pong-Bremse und die Teams in expandierter Form.
package wake

import (
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// StartFailed ist das Weckergebnis eines fehlgeschlagenen Starts.
const StartFailed = startFailedText

// PingWindowMS ist das Zeitfenster der Ping-Pong-Bremse.
const PingWindowMS = pingWindow

// PingLimit ist die Zahl zugestellter Weckungen, ab der gebremst wird.
const PingLimit = pingLimit

// Once entspricht wake.once: eine Aktion ohne Ereignis, Kommentar oder Retry.
// `result` ist der Wecktext ("" entspricht Pythons None), `line` die
// Terminalzeile, `address` das erreichte Terminal.
func Once(db *store.DB, tx *store.Tx, ticket *pyjson.Object, name, author, text string,
	data *roster.Data) (result, line string, address *string, reason string, err error) {
	sendText := text
	result, line, address, reason, err = one(db, tx, ticket, name, author, text,
		data, Options{}, &sendText)
	return result, line, address, reason, err
}

// CountWakes entspricht events.count_wakes.
func CountWakes(tx *store.Tx, ticket, target string, since int64) (int, error) {
	return countWakes(tx, ticket, target, since, delivered)
}

// Message entspricht wake.message.
func Message(ticket *pyjson.Object, author, name, text string) (string, error) {
	return message(ticket, author, name, text)
}

// Teams liefert alle Teams in der expandierten Form von team_rows; ohne
// Roster bleibt die Liste leer (teams.first_team(None) ergibt dort nichts).
func Teams(data *roster.Data) ([]Team, error) {
	if data == nil {
		return nil, nil
	}
	return teams(data)
}
