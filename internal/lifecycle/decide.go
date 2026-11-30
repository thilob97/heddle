// `decide` und `lesson`: Vorschläge in der Ablage. Bestätigen schreibt eine
// Repo-Datei samt Commit; Vorschlagen durch den Menschen schreibt in
// derselben Datei und ebenso.
package lifecycle

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

var (
	decisionIDRE = regexp.MustCompile(`^D([0-9]+)$`)
	lessonIDRE   = regexp.MustCompile(`^L([0-9]+)$`)
	ticketIDRE   = regexp.MustCompile(`^T([0-9]+)$`)
	lessonMarker = regexp.MustCompile(`^(?:[-*+]|[0-9]+\.)\s+`)
)

// decideLine ist eine Zeile der Entscheidungsliste ohne --repo.
type decideLine struct {
	number   int
	proposal int
	ticket   *jsonv.Object
	entry    *jsonv.Object
}

// DecideList listet die Entscheidungsvorschläge; mit Repo zeigt sie die
// letzten Einträge der Repo-Datei.
func DecideList(db *store.DB, repo *string) (string, error) {
	if repo != nil {
		return decideListRepo(*repo)
	}
	rows := []decideLine{}
	tickets, err := db.AllTicketData()
	if err != nil {
		return "", err
	}
	for _, row := range tickets {
		ticket, err := ticketFromRow(row)
		if err != nil {
			return "", err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return "", err
		}
		ticketNumber := 0
		if match := ticketIDRE.FindStringSubmatch(id); match != nil {
			ticketNumber, _ = strconv.Atoi(match[1])
		}
		proposals := arrayOf(field(ticket, "decision_proposals"))
		if proposals == nil && isTruthy(field(ticket, "decision_proposals")) {
			return "", failf("Ticket-Feld decision_proposals ist keine Liste")
		}
		for _, value := range proposals {
			proposal := objectOf(value)
			if proposal == nil {
				continue
			}
			proposalID, err := stringOf(field(proposal, "id"))
			if err != nil {
				return "", err
			}
			proposalNumber := 0
			if match := decisionIDRE.FindStringSubmatch(proposalID); match != nil {
				proposalNumber, _ = strconv.Atoi(match[1])
			}
			rows = append(rows, decideLine{
				number: ticketNumber, proposal: proposalNumber,
				ticket: ticket, entry: proposal,
			})
		}
	}
	if len(rows) == 0 {
		return "Keine offenen Entscheidungs-Vorschläge", nil
	}
	sort.SliceStable(rows, func(left, right int) bool {
		if rows[left].number != rows[right].number {
			return rows[left].number < rows[right].number
		}
		return rows[left].proposal < rows[right].proposal
	})
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		ticketID, err := ticketText(row.ticket, "id")
		if err != nil {
			return "", err
		}
		proposalID, err := stringOf(field(row.entry, "id"))
		if err != nil {
			return "", err
		}
		author, err := stringOr(field(row.entry, "by"), "heddle")
		if err != nil {
			return "", err
		}
		text, err := stringOf(field(row.entry, "text"))
		if err != nil {
			return "", err
		}
		line := ticketID + " " + proposalID + " · " + author + " · " + text
		if isTruthy(field(row.entry, "reason")) {
			reason, err := stringOf(field(row.entry, "reason"))
			if err != nil {
				return "", err
			}
			line += " · Begründung: " + reason
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// decideListRepo entspricht dem --repo-Zweig von _decide_list.
func decideListRepo(raw string) (string, error) {
	path := raw
	if path == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("Arbeitsordner lässt sich nicht lesen: %w", err)
		}
		path = cwd
	}
	resolved, err := absRepo(path)
	if err != nil {
		return "", err
	}
	lines, err := repoDecisionLines(resolved)
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "Keine bestätigten Entscheidungen in " + resolved, nil
	}
	var out strings.Builder
	for index, line := range lines {
		if index > 0 {
			out.WriteString("\n")
		}
		out.WriteString("- " + line)
	}
	return out.String(), nil
}

// repoDecisionLines liefert die letzten fünf Entscheidungen der Repo-Datei.
func repoDecisionLines(path string) ([]string, error) {
	target := repoFile(path, "decisions.md")
	if target == "" {
		return nil, nil
	}
	text, err := os.ReadFile(target)
	if err != nil {
		return nil, nil
	}
	lines := lessonLines(string(text))
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return lines, nil
}

// repoFile liefert `<Checkout>/.fabric/<name>` oder einen leeren Pfad.
func repoFile(raw, name string) string {
	if raw == "" {
		return ""
	}
	path, err := filepath.Abs(expandUser(raw))
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return ""
	}
	top := checkout(path)
	if top == "" {
		return ""
	}
	return filepath.Join(top, ".fabric", name)
}

// checkout liefert den aufgelösten Haupt-Checkout eines Repos.
func checkout(path string) string {
	top := mainToplevel(path)
	if top == "" {
		return ""
	}
	top, err := filepath.EvalSymlinks(top)
	if err != nil {
		top = filepath.Clean(top)
	}
	return top
}

// lessonLines entfernt Leerzeilen, Überschriften und Aufzählungszeichen.
func lessonLines(text string) []string {
	lines := []string{}
	for _, raw := range strings.Split(text, "\n") {
		line := trimText(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = trimText(lessonMarker.ReplaceAllString(line, ""))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// DecidePropose entspricht dem Vorschlagen einer Entscheidung durch einen
// Agenten; `mensch` schreibt direkt in die Repo-Datei und gehört der CLI.
func DecidePropose(db *store.DB, rawID, actor, value, reason string) (string, error) {
	sentence := trimText(value)
	if sentence == "" || strings.ContainsAny(sentence, "\n\r") {
		return "", failf("Eine Entscheidung ist ein Satz: kein leerer Text und kein Zeilenumbruch")
	}
	trimmedReason := trimText(reason)
	if strings.ContainsAny(reason, "\n\r") {
		return "", failf("Eine Begründung ist ein Satz: kein leerer Text und kein Zeilenumbruch")
	}
	if actor == "mensch" {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return "", err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return "", err
		}
		repo, err := stringOf(field(ticket, "repo"))
		if err != nil {
			return "", err
		}
		if repo == "" {
			return "", failf("%s hat kein Repo; eine Entscheidung gehört in einen Checkout", id)
		}
		target, err := gitflow.AppendDecision(repo, id, sentence, trimmedReason, nil)
		if err != nil {
			return "", err
		}
		if err := AppendStandaloneEvent(db, "decision", id, actor, "",
			"bestätigt: "+sentence, ""); err != nil {
			return "", err
		}
		return rawID + ": Entscheidung bestätigt in " + target + ": " + sentence, nil
	}
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		if !isTruthy(field(ticket, "repo")) {
			id, err := ticketText(ticket, "id")
			if err != nil {
				return err
			}
			return failf("%s hat kein Repo; eine Entscheidung gehört in einen Checkout", id)
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		proposals, nextID, err := proposalList(ticket, "decision_proposals", decisionIDRE, "D")
		if err != nil {
			return err
		}
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		proposals = append(proposals, jsonv.New().
			Set("id", nextID).
			Set("text", sentence).
			Set("reason", trimmedReason).
			Set("at", at).
			Set("by", actor))
		ticket.Set("decision_proposals", proposals)
		if err := db.AppendEvent(tx, "decision", id, actor, "", "vorschlag: "+sentence, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = rawID + ": Entscheidungs-Vorschlag " + nextID + " angelegt: " + sentence
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// DecideReject entspricht dem Verwerfen eines Entscheidungs-Vorschlags.
func DecideReject(db *store.DB, rawID, proposalRef, actor string) (string, error) {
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
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := removeProposal(ticket, "decision_proposals", proposal); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "decision", id, actor, "", "verworfen: "+text, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		shown, err := strValue(field(proposal, "id"))
		if err != nil {
			return err
		}
		line = rawID + ": Entscheidungs-Vorschlag " + shown + " verworfen"
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// LessonPropose entspricht dem Vorschlagen einer Lehre.
func LessonPropose(db *store.DB, rawID, actor, value string) (string, error) {
	sentence := trimText(value)
	if sentence == "" || strings.ContainsAny(sentence, "\n\r") {
		return "", failf("Eine Lehre ist ein Satz: kein leerer Text und kein Zeilenumbruch")
	}
	var line string
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := loadTicket(db, rawID)
		if err != nil {
			return err
		}
		if !isTruthy(field(ticket, "repo")) {
			id, err := ticketText(ticket, "id")
			if err != nil {
				return err
			}
			return failf("%s hat kein Repo; eine Lehre gehört in einen Checkout", id)
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		proposals, nextID, err := proposalList(ticket, "lesson_proposals", lessonIDRE, "L")
		if err != nil {
			return err
		}
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		proposals = append(proposals, jsonv.New().
			Set("id", nextID).
			Set("text", sentence).
			Set("at", at).
			Set("by", actor))
		ticket.Set("lesson_proposals", proposals)
		if err := db.AppendEvent(tx, "lesson", id, actor, "", "vorschlag: "+sentence, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		line = rawID + ": Lehren-Vorschlag " + nextID + " angelegt: " + sentence
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// LessonDiscard entspricht dem Verwerfen eines Lehren-Vorschlags.
func LessonDiscard(db *store.DB, rawID, proposalRef, actor string) (string, error) {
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
		text, err := stringOf(field(proposal, "text"))
		if err != nil {
			return err
		}
		id, err := ticketText(ticket, "id")
		if err != nil {
			return err
		}
		if err := removeProposal(ticket, "lesson_proposals", proposal); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "lesson", id, actor, "", "verworfen: "+text, ""); err != nil {
			return err
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		shown, err := strValue(field(proposal, "id"))
		if err != nil {
			return err
		}
		line = rawID + ": Lehren-Vorschlag " + shown + " verworfen"
		return finish(db, tx, []string{id})
	})
	if err != nil {
		return "", err
	}
	return line, nil
}

// proposalList entspricht dem Anlegen eines Vorschlags: bestehende Liste,
// nächste Nummer und die neue Liste.
func proposalList(ticket *jsonv.Object, key string, pattern *regexp.Regexp, prefix string) (jsonv.Array, string, error) {
	raw := field(ticket, key)
	proposals := jsonv.Array{}
	if raw != nil {
		list := arrayOf(raw)
		if list == nil {
			// Eine Nicht-Liste wird verworfen und durch eine neue ersetzt.
			list = nil
		}
		proposals = append(proposals, list...)
	}
	highest := 0
	for _, value := range proposals {
		proposal := objectOf(value)
		if proposal == nil {
			continue
		}
		id, err := stringOf(field(proposal, "id"))
		if err != nil {
			return nil, "", err
		}
		if match := pattern.FindStringSubmatch(id); match != nil {
			if number, err := strconv.Atoi(match[1]); err == nil && number > highest {
				highest = number
			}
		}
	}
	return proposals, prefix + strconv.Itoa(highest+1), nil
}

// findProposal entspricht _decision_proposal/_lesson_proposal.
func findProposal(ticket *jsonv.Object, key, reference, label string) (*jsonv.Object, error) {
	wanted := strings.ToUpper(trimText(reference))
	proposals := arrayOf(field(ticket, key))
	for _, value := range proposals {
		proposal := objectOf(value)
		if proposal == nil {
			continue
		}
		id, err := stringOf(field(proposal, "id"))
		if err != nil {
			return nil, err
		}
		if strings.ToUpper(id) == wanted {
			return proposal, nil
		}
	}
	id, err := ticketText(ticket, "id")
	if err != nil {
		return nil, err
	}
	shown := reference
	if shown == "" {
		shown = "—"
	}
	return nil, failf("%s: %s %s gibt es nicht", id, label, shown)
}

// removeProposal entspricht dem Herausfiltern eines Vorschlags.
func removeProposal(ticket *jsonv.Object, key string, proposal *jsonv.Object) error {
	wanted, err := stringOf(field(proposal, "id"))
	if err != nil {
		return err
	}
	kept := jsonv.Array{}
	for _, value := range arrayOf(field(ticket, key)) {
		item := objectOf(value)
		if item == nil {
			continue
		}
		id, err := stringOf(field(item, "id"))
		if err != nil {
			return err
		}
		if id == wanted {
			continue
		}
		kept = append(kept, value)
	}
	ticket.Set(key, kept)
	return nil
}

// stringOr liefert den Text eines Werts oder den Vorgabetext.
func stringOr(value any, fallback string) (string, error) {
	if !isTruthy(value) {
		return fallback, nil
	}
	return strValue(value)
}
