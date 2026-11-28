// `edit`, `status` und `assign`: reine Ablageänderungen an einem Ticket.
package lifecycle

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// EditInput sind die änderbaren Felder von `edit`; nil heißt „nicht gesetzt“.
type EditInput struct {
	Title   *string
	Body    *string
	Repo    *string
	Base    *string
	MaxCost *string
	Actor   string
}

// Edit entspricht cli.cmd_edit.
func Edit(db *store.DB, rawID string, in EditInput) (string, error) {
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		changed := []string{}
		if in.Title != nil {
			ticket.Set("title", *in.Title)
			changed = append(changed, "Titel")
		}
		if in.Body != nil {
			ticket.Set("body", *in.Body)
			changed = append(changed, "Body")
		}
		if in.Repo != nil {
			repo, err := absRepo(*in.Repo)
			if err != nil {
				return err
			}
			ticket.Set("repo", repo)
			changed = append(changed, "Repo")
		}
		if in.Base != nil {
			if *in.Base == "" {
				ticket.Set("base", nil)
			} else {
				ticket.Set("base", *in.Base)
			}
			changed = append(changed, "Basis")
		}
		if in.MaxCost != nil {
			limit, err := maxCost(*in.MaxCost)
			if err != nil {
				return err
			}
			ticket.Set("max_cost", limit)
			changed = append(changed, "Kostenlimit")
		}
		if len(changed) == 0 {
			return failf("Nichts zu ändern: nutze --title, --body, --body-file, --repo, " +
				"--base oder --max-cost")
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "edited", id, in.Actor, "", strings.Join(changed, ", "), ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = id + ": geändert (" + strings.Join(changed, ", ") + ")"
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// maxCost entspricht cli._max_cost.
func maxCost(raw string) (any, error) {
	text := strings.ReplaceAll(strings.TrimSpace(raw), ",", ".")
	if text == "" {
		return nil, nil
	}
	lower := strings.ToLower(text)
	// Hexadezimale Gleitkommazahlen nimmt Go an, Python nicht.
	if strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "-0x") ||
		strings.HasPrefix(lower, "+0x") {
		return nil, failf("Ungültiges Kostenlimit: %s", pyjson.Repr(raw))
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		// Pythons float() kennt Zeichen außerhalb von ASCII und Vorzeichen
		// vor nan; solche Formen entscheidet die Python-CLI.
		if !isASCII(text) || strings.Contains(lower, "nan") {
			return nil, store.ErrDelegate
		}
		return nil, failf("Ungültiges Kostenlimit: %s", pyjson.Repr(raw))
	}
	// ErrRange liefert wie Python unendlich bzw. null; die Bereichsprüfung
	// unten entscheidet.
	if !(value >= 0) || math.IsInf(value, 1) {
		return nil, failf("Kostenlimit muss eine Zahl ab 0 sein: %s", pyjson.Repr(raw))
	}
	return value, nil
}

// isASCII meldet, ob der Text nur ASCII-Zeichen enthält.
func isASCII(text string) bool {
	for _, runeValue := range text {
		if runeValue > 0x7f {
			return false
		}
	}
	return true
}

// Status entspricht cli.cmd_status.
func Status(db *store.DB, rawID, status, actor string) (string, error) {
	allowed := false
	for _, name := range store.Statuses {
		if name == status {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", failf("Unbekannter Status %s; erlaubt: %s", status, strings.Join(store.Statuses, ", "))
	}
	if status == "done" {
		return "", failf("%s: „done“ gibt es nur über fab accept", rawID)
	}
	if status == "dropped" {
		return "", failf("%s: „dropped“ gibt es nur über fab drop %s mit einem Grund", rawID, rawID)
	}
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		old, err := ticketText(ticket, "status")
		if err != nil {
			return err
		}
		ticket.Set("status", status)
		if old != status {
			ticket = withoutKeys(ticket, "stall")
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "status", id, actor, "", old+" → "+status, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = id + ": " + old + " → " + status
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// Assign entspricht cli.cmd_assign.
func Assign(db *store.DB, rawID, name, actor string) (string, error) {
	data, err := loadRoster(db, true)
	if err != nil {
		return "", err
	}
	var line string
	err = db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		repo, err := stringOf(field(ticket, "repo"))
		if err != nil {
			return err
		}
		team, err := teamForTicket(data, repo)
		if err != nil {
			return err
		}
		if err := agentInTeam(data, team, name); err != nil {
			return err
		}
		ticket.Set("assignee", name)
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "assigned", id, actor, name, name, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = id + ": zuständig ist " + name
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// withoutKeys entspricht `ticket.pop(key)`: eine Kopie ohne diese Felder,
// deren Reihenfolge sonst bleibt.
func withoutKeys(ticket *pyjson.Object, keys ...string) *pyjson.Object {
	drop := map[string]bool{}
	for _, key := range keys {
		drop[key] = true
	}
	out := pyjson.New()
	for _, key := range ticket.Keys() {
		if drop[key] {
			continue
		}
		value, _ := ticket.Get(key)
		out.Set(key, value)
	}
	return out
}
