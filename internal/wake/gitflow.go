// Exporte der Wecktexte für die Git-Abläufe.
package wake

import "github.com/thilob97/heddle/internal/pyjson"

// ConflictText entspricht wake.conflict_text.
func ConflictText(ticket *pyjson.Object, base string, files []string) (string, error) {
	return conflictText(ticket, base, files)
}

// ConflictWakeText entspricht wake.conflict_wake_text.
func ConflictWakeText(ticket *pyjson.Object, base string, files []string) (string, error) {
	return conflictWakeText(ticket, base, files)
}
