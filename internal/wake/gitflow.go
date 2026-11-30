// Exporte der Wecktexte für die Git-Abläufe.
package wake

import "github.com/thilob97/heddle/internal/jsonv"

// ConflictText liefert den Konflikttext für ein Ticket.
func ConflictText(ticket *jsonv.Object, base string, files []string) (string, error) {
	return conflictText(ticket, base, files)
}

// ConflictWakeText liefert den Wecktext für einen Merge-Konflikt.
func ConflictWakeText(ticket *jsonv.Object, base string, files []string) (string, error) {
	return conflictWakeText(ticket, base, files)
}
