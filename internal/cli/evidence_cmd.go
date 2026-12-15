// `evidence export`: Die Belegkarte eines Tickets als eigenständiges Dokument
// (`heddle.evidence/1`) ausgeben, in eine Datei schreiben oder im Worktree
// committen. Der GitHub-Check von heddle-evidence liest dieses Dokument.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/proc"
)

func init() { register("evidence", cmdEvidence) }

// cmdEvidence verteilt auf export.
func cmdEvidence(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "export":
		return evidenceExport(args[1:], env)
	}
	return errUsage
}

// evidenceExport: `evidence export ID [--format json|markdown] [--out PFAD | --commit]`.
func evidenceExport(args []string, env Env) error {
	p, err := parse(args, spec{
		switches: []string{"--commit"},
		values:   []string{"--format", "--out"},
	})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	format := p.values["--format"]
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "markdown" {
		return errUsage
	}
	_, hasOut := p.values["--out"]
	if p.switches["--commit"] && (hasOut || format != "json") {
		return UserError{"--commit schreibt immer JSON nach " + evidence.EvidenceDir + "/; ohne --out und --format"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return ticketError(err)
	}
	card, err := evidence.Load(db, ticket)
	if err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	meta := evidence.Meta{
		Ticket:      textField(ticket, "id"),
		Status:      textField(ticket, "status"),
		Title:       textField(ticket, "title"),
		Branch:      textField(ticket, "branch"),
		Base:        textField(ticket, "base"),
		Generator:   "heddle " + Version(),
		GeneratedAt: now,
	}
	var out string
	if format == "markdown" {
		out = evidence.Markdown(card, meta)
	} else {
		text, err := jsonv.MarshalString(evidence.Document(card, meta))
		if err != nil {
			return err
		}
		out = text + "\n"
	}
	switch {
	case p.switches["--commit"]:
		return commitEvidence(ticket, card, meta.Ticket, out, env)
	case hasOut:
		path := p.values["--out"]
		if dir := filepath.Dir(path); dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Belege %s geschrieben: %s\n", meta.Ticket, path)
	default:
		fmt.Fprint(env.Stdout, out)
	}
	return nil
}

// commitEvidence schreibt das Dokument nach .heddle/evidence/<ID>.json im
// Worktree des Tickets und committet nur diese Datei. Der Commit verschiebt
// den Code-HEAD nicht (evidence.CodeHead), die Belege bleiben gültig.
func commitEvidence(ticket *jsonv.Object, card evidence.Card, id, out string, env Env) error {
	if card.Closed {
		return UserError{id + " ist abgeschlossen; Belege lassen sich nur vor der Abnahme committen"}
	}
	worktree := textField(ticket, "worktree")
	if worktree == "" || !dirExists(worktree) {
		return UserError{id + " hat keinen Worktree; erst dispatchen"}
	}
	rel := evidence.EvidenceDir + "/" + id + ".json"
	path := filepath.Join(worktree, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && sameEvidence(string(old), out) {
		fmt.Fprintf(env.Stdout, "Belege %s unverändert: %s\n", id, rel)
		return nil
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"add", "--", rel},
		{"commit", "--quiet", "--no-verify", "-m", "heddle: Belege für " + id, "--", rel},
	} {
		command := proc.Command("git", args...)
		command.Dir = worktree
		if text, err := command.CombinedOutput(); err != nil {
			return UserError{fmt.Sprintf("git %s: %s", args[0], strings.TrimSpace(string(text)))}
		}
	}
	fmt.Fprintf(env.Stdout, "Belege %s committet: %s\n", id, rel)
	return nil
}

// sameEvidence vergleicht zwei Dokumente ohne Erstellungszeitpunkt.
func sameEvidence(a, b string) bool {
	strip := func(text string) string {
		value, err := jsonv.Parse([]byte(text))
		if err != nil {
			return text
		}
		object, ok := value.(*jsonv.Object)
		if !ok {
			return text
		}
		object.Delete("generated_at")
		object.Delete("generator")
		out, _ := jsonv.MarshalString(object)
		return out
	}
	return strip(a) == strip(b)
}
