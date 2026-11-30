// `attach`: ein Bild als Anhang an ein Ticket hängen. Bytes in die Datenbank,
// Cache-Datei unter `$HEDDLE_HOME`, optional den Body verlinken.
package lifecycle

import (
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

// Attach hängt ein Bild als Anhang an ein Ticket: Bytes in die Datenbank,
// Cache-Datei unter `$HEDDLE_HOME`, optional den Body verlinken.
func Attach(db *store.DB, rawID, source, actor string, noEdit bool) (string, error) {
	if foreignTilde(source) {
		return "", failf("Pfad mit ~Name lässt sich nicht auflösen: %s", source)
	}
	source = expandUser(source)
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return "", failf("Datei gibt es nicht: %s", source)
	}
	handle, err := os.Open(source)
	if err != nil {
		return "", failf("Datei ist nicht lesbar: %s", source)
	}
	handle.Close()

	ticket, err := loadTicket(db, rawID)
	if err != nil {
		return "", err
	}
	tid, err := ticketText(ticket, "id")
	if err != nil {
		return "", err
	}
	wanted, err := attachmentName(source)
	if err != nil {
		return "", err
	}
	var reference string
	err = db.Locked(func(tx *store.Tx) error {
		name, path, err := attachmentAdd(db, tx, tid, source, wanted, true)
		if err != nil {
			return err
		}
		fresh, err := loadTicket(db, tid)
		if err != nil {
			return err
		}
		reference = "![" + name + "](" + path + ")"
		if err := db.AppendEvent(tx, "edited", tid, actor, "", "Anhang "+name, ""); err != nil {
			return err
		}
		if !noEdit {
			body, err := stringOf(field(fresh, "body"))
			if err != nil {
				return err
			}
			body = trimRightText(body)
			if !strings.Contains(body, reference) {
				if body != "" {
					body = body + "\n\n" + reference + "\n"
				} else {
					body = reference + "\n"
				}
				fresh.Set("body", body)
			}
		}
		if err := save(db, tx, fresh, true); err != nil {
			return err
		}
		return finish(db, tx, []string{tid})
	})
	if err != nil {
		return "", err
	}
	return reference, nil
}
