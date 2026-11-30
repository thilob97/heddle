// Bestätigen von Entscheidungen und Lehren: Vorschlag entfernen, Repo-Datei
// schreiben, committen.
package lifecycle

import (
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/store"
)

// DecideConfirm übernimmt einen Entscheidungsvorschlag in die Repo-Datei und
// schreibt das decision-Ereignis.
func DecideConfirm(db *store.DB, rawID, proposalRef, actor string) (string, error) {
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		proposal, err := findProposal(ticket, "decision_proposals", proposalRef,
			"Entscheidungen-Vorschlag")
		if err != nil {
			return err
		}
		text, err := stringOf(field(proposal, "text"))
		if err != nil {
			return err
		}
		repo, err := stringOf(field(ticket, "repo"))
		if err != nil {
			return err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if repo == "" {
			return failf("%s hat kein Repo; eine Entscheidung gehört in einen Checkout", id)
		}
		if err := removeProposal(ticket, "decision_proposals", proposal); err != nil {
			return err
		}
		reason, err := stringOf(field(proposal, "reason"))
		if err != nil {
			return err
		}
		target, err := gitflow.AppendDecision(repo, id, text, reason, nil)
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "decision", id, actor, "", "bestätigt: "+text, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = rawID + ": Entscheidung bestätigt in " + target + ": " + text
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// LessonConfirm übernimmt einen Lehrenvorschlag in die Repo-Datei und
// schreibt das lesson-Ereignis.
func LessonConfirm(db *store.DB, rawID, proposalRef, actor string) (string, error) {
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		proposal, err := findProposal(ticket, "lesson_proposals", proposalRef,
			"Lehren-Vorschlag")
		if err != nil {
			return err
		}
		sentence, err := stringOf(field(proposal, "text"))
		if err != nil {
			return err
		}
		repo, err := stringOf(field(ticket, "repo"))
		if err != nil {
			return err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if repo == "" {
			return failf("%s hat kein Repo; eine Lehre gehört in einen Checkout", id)
		}
		if err := removeProposal(ticket, "lesson_proposals", proposal); err != nil {
			return err
		}
		target, err := gitflow.AppendLesson(repo, sentence, "Lehre aus "+id+" bestätigt")
		if err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "lesson", id, actor, "", "bestätigt: "+sentence, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = rawID + ": Lehre bestätigt in " + target + ": " + sentence
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}
