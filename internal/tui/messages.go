// Nachrichten zwischen Bubble-Tea-Update und den asynchronen Befehlen.
package tui

// pollTickMsg stößt die Revisionsabfrage an.
type pollTickMsg struct{}

// revMsg ist das Ergebnis der Revisionsabfrage.
type revMsg struct {
	rev int64
	err error
}

// indexLoadedMsg ist ein geladener Index.
type indexLoadedMsg struct {
	snapshot Snapshot
	err      error
}

// ticketLoadedMsg ist ein geladenes Ticket-Lesemodell.
type ticketLoadedMsg struct {
	id     string
	ticket *TicketDetail
	err    error
}

// actionDoneMsg ist das Ergebnis einer self-exec-Aktion.
type actionDoneMsg struct {
	action Action
	result Result
}
