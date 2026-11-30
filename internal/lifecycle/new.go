// `new`: Ticket aus einem Satz anlegen. Der Entwurfspfad ohne Wecken
// (`--no-wake`, ohne `--issue`) läuft hier; GitHub-Issue und der
// @orchestrator-Kommentar samt Weckung laufen über denselben Aufruf.
package lifecycle

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// templateNameRE prüft Vorlagennamen: Buchstabe, dann Buchstaben, Ziffern,
// _ und -.
var templateNameRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// maxChildren begrenzt die Unter-Tickets eines Tickets.
const maxChildren = 3

// NewInput sind die Optionen von `new`.
type NewInput struct {
	Sentence string
	Repo     *string
	Parent   *string
	Template *string
	From     string
	// Issue ist die GitHub-Issue-Nummer aus `--issue`.
	Issue *int64
}

// New legt ein Ticket ohne Wecken an.
func New(db *store.DB, in NewInput) (string, error) {
	return NewWith(db, in, nil)
}

// NewWith legt ein Ticket samt `@orchestrator`-Kommentar und Weckung an:
// `after` läuft in derselben Transaktion nach dem created-Ereignis und vor
// dem zweiten Speichern. Ohne `after` ist es der Entwurfspfad.
func NewWith(db *store.DB, in NewInput, after func(*store.Tx, *jsonv.Object) error) (string, error) {
	sentence := squeezeSpaces(in.Sentence)
	template := ""
	if in.Template != nil {
		template = strings.TrimSpace(*in.Template)
	}
	if sentence == "" && in.Issue == nil {
		return "", failf("Der Satz für das Ticket ist leer; Satz angeben oder --issue N")
	}
	author := in.From
	if author == "" {
		author = "mensch"
	}
	data, err := loadRoster(db, false)
	if err != nil {
		return "", err
	}

	var tid string
	err = db.Locked(func(tx *store.Tx) error {
		parent, repo, err := newTarget(db, in)
		if err != nil {
			return err
		}
		if data != nil {
			if _, err := teamForTicket(data, repo); err != nil {
				return err
			}
		}
		title := truncateRunes(sentence, 80)
		body := "## Auftrag\n" + sentence
		createdText := sentence
		var issueObject *jsonv.Object
		if in.Issue != nil {
			if err := gitflow.RequireGithubIssues(repo); err != nil {
				return err
			}
			number := strconv.FormatInt(*in.Issue, 10)
			found, err := gitflow.GhIssueView(repo, number)
			if err != nil {
				return err
			}
			foundState, _ := found.Get("state")
			state := trimText(valueText(foundState))
			if strings.ToUpper(state) != "OPEN" {
				shown := state
				if shown == "" {
					shown = "—"
				}
				return failf("Issue #%s ist geschlossen (Status %s); Tickets entstehen nur aus offenen Issues",
					number, shown)
			}
			issueNumber := *in.Issue
			if value, ok := found.Get("number"); ok {
				if parsed, ok := integerValue(value); ok {
					issueNumber = parsed
				}
			}
			foundURL, _ := found.Get("url")
			foundTitle, _ := found.Get("title")
			foundBody, _ := found.Get("body")
			url := valueText(foundURL)
			issueTitle := valueText(foundTitle)
			issueBody := trimText(valueText(foundBody))
			parts := []string{}
			if issueBody != "" {
				parts = append(parts, issueBody)
			}
			if trimText(url) != "" {
				parts = append(parts, "Issue: "+trimText(url))
			}
			body = strings.Join(parts, "\n\n")
			title = issueTitle
			issueObject = jsonv.New().
				Set("number", issueNumber).
				Set("url", url).
				Set("title", issueTitle)
			if createdText == "" {
				createdText = fmt.Sprintf("#%d %s", issueNumber, issueTitle)
			}
		}
		if template != "" {
			text, err := templateShow(db, template)
			if err != nil {
				return err
			}
			body = strings.ReplaceAll(text, "{satz}", sentence)
		}
		next, err := db.NextTicketID(tx)
		if err != nil {
			return err
		}
		tid = next
		ticket, err := blankTicket(tid, title, body, repo, author)
		if err != nil {
			return err
		}
		if issueObject != nil {
			ticket.Set("issue", issueObject)
		}
		if parent != nil {
			parentID, _ := parent.Get("id")
			ticket.Set("parent", parentID)
		}
		// Zweimal speichern: der zweite Aufruf frischt `updated_at` auf.
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		if createdText == "" {
			createdText = sentence
		}
		if err := db.AppendEvent(tx, "created", tid, author, "", createdText, ""); err != nil {
			return err
		}
		if after != nil {
			if err := after(tx, ticket); err != nil {
				return err
			}
		}
		if err := save(db, tx, ticket, true); err != nil {
			return err
		}
		return finish(db, tx, []string{tid})
	})
	if err != nil {
		return "", err
	}
	return tid, nil
}

// newTarget löst Eltern-Ticket und Repo aus den Optionen auf.
func newTarget(db *store.DB, in NewInput) (*jsonv.Object, string, error) {
	if in.Parent != nil && *in.Parent != "" {
		parent, err := loadTicket(db, *in.Parent)
		if err != nil {
			return nil, "", err
		}
		parentID, err := ticketText(parent, "id")
		if err != nil {
			return nil, "", err
		}
		if isTruthy(field(parent, "parent")) {
			return nil, "", failf("%s ist selbst ein Unter-Ticket; Unter-Tickets gehen nur eine Ebene tief", parentID)
		}
		parentRepo := field(parent, "repo")
		if !isTruthy(parentRepo) {
			return nil, "", failf("%s hat kein Repo; Unter-Tickets erben das Repo des Eltern-Tickets", parentID)
		}
		repo, err := absRepo(ticketTextOf(parentRepo))
		if err != nil {
			return nil, "", err
		}
		if in.Repo != nil && *in.Repo != "" {
			requested, err := absRepo(*in.Repo)
			if err != nil {
				return nil, "", err
			}
			if requested != repo {
				return nil, "", failf("%s: Unter-Tickets erben das Repo des Eltern-Tickets (%s); --repo weglassen",
					parentID, repo)
			}
		}
		children, err := openChildren(db, parentID)
		if err != nil {
			return nil, "", err
		}
		if len(children) >= maxChildren {
			names := make([]string, 0, len(children))
			for _, child := range children {
				id, err := ticketText(child, "id")
				if err != nil {
					return nil, "", err
				}
				names = append(names, id)
			}
			return nil, "", failf("%s: höchstens %d offene Unter-Tickets; offen: %s",
				parentID, maxChildren, strings.Join(names, ", "))
		}
		return parent, repo, nil
	}
	repo := ""
	if in.Repo != nil && *in.Repo != "" {
		resolved, err := absRepo(*in.Repo)
		if err != nil {
			return nil, "", err
		}
		repo = resolved
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, "", fmt.Errorf("Arbeitsordner lässt sich nicht lesen: %w", err)
		}
		repo = mainToplevel(cwd)
	}
	if repo == "" {
		return nil, "", failf("Repo fehlt: --repo PFAD angeben oder in einem Git-Checkout ausführen")
	}
	return nil, repo, nil
}

// openChildren liefert die offenen Unter-Tickets eines Tickets.
func openChildren(db *store.DB, parentID string) ([]*jsonv.Object, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	var out []*jsonv.Object
	for _, row := range rows {
		ticket, err := ticketFromRow(row)
		if err != nil {
			return nil, err
		}
		value, _ := ticket.Get("parent")
		if text, ok := value.(string); !ok || text != parentID {
			continue
		}
		status, _ := ticket.Get("status")
		if text, _ := status.(string); text == "done" || text == "dropped" {
			continue
		}
		out = append(out, ticket)
	}
	return out, nil
}

// blankTicket baut ein leeres Ticket in fester Feldreihenfolge.
func blankTicket(tid, title, body, repo, createdBy string) (*jsonv.Object, error) {
	at, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	return jsonv.New().
		Set("id", tid).
		Set("title", title).
		Set("status", "draft").
		Set("body", body).
		Set("parent", nil).
		Set("repo", nullableText(repo)).
		Set("base", nil).
		Set("branch", nil).
		Set("worktree", nil).
		Set("assignee", nil).
		Set("blocked_by", jsonv.Array{}).
		Set("waiting", jsonv.Array{}).
		Set("created_at", at).
		Set("updated_at", at).
		Set("created_by", createdBy).
		Set("comments", jsonv.Array{}).
		Set("sessions", jsonv.Array{}).
		Set("checks", nil).
		Set("verdict", nil).
		Set("issue", nil).
		Set("max_cost", nil), nil
}

// nullableText bildet einen leeren Text als nil ab.
func nullableText(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// ticketFromRow baut das Ticket-Objekt aus einer Ablagezeile.
func ticketFromRow(row *store.TicketData) (*jsonv.Object, error) {
	return index.Ticket(row)
}

// truncateRunes kürzt Text auf höchstens `limit` Zeichen.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// absRepo löst einen Repo-Pfad absolut auf und prüft, dass er ein Ordner ist.
func absRepo(path string) (string, error) {
	if foreignTilde(path) {
		return "", failf("Pfad mit ~Name lässt sich nicht auflösen: %s", path)
	}
	folder, err := filepath.Abs(expandUser(path))
	if err != nil {
		return "", fmt.Errorf("Repo-Pfad lässt sich nicht auflösen: %w", err)
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return "", failf("Repo-Pfad gibt es nicht: %s", folder)
	}
	if top := reports.Toplevel(folder); top != "" {
		return top, nil
	}
	return folder, nil
}

// mainToplevel liefert den Haupt-Checkout eines verlinkten Worktrees, sonst
// die Git-Wurzel.
func mainToplevel(path string) string {
	top := reports.Toplevel(path)
	if top == "" {
		return ""
	}
	common, code := gitRun([]string{"rev-parse", "--path-format=absolute", "--git-common-dir"}, top)
	if code != 0 {
		return top
	}
	common = strings.TrimSpace(common)
	if common == "" {
		return top
	}
	main := common
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	if info, err := os.Stat(main); err == nil && info.IsDir() && reports.Toplevel(main) != "" {
		return main
	}
	return top
}

// gitRun führt einen lesenden Git-Aufruf aus und liefert Ausgabe und
// Exit-Code.
func gitRun(args []string, cwd string) (string, int) {
	command := proc.Command("git", args...)
	command.Dir = cwd
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else {
			code = -1
		}
	}
	return translateNewlines(stdout.String()), code
}

// translateNewlines vereinheitlicht Zeilenenden auf \n.
func translateNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// ticketText liest eine Kennung als Zeichenkette.
func ticketText(ticket *jsonv.Object, key string) (string, error) {
	return stringOf(field(ticket, key))
}

// ticketTextOf liefert den Text eines Werts oder einen leeren Text.
func ticketTextOf(value any) string {
	text, err := stringOf(value)
	if err != nil {
		return ""
	}
	return text
}

// templateShow liefert den Text einer Vorlage und nennt bei unbekanntem
// Namen die vorhandenen.
func templateShow(db *store.DB, name string) (string, error) {
	value := strings.TrimSpace(name)
	if !templateNameRE.MatchString(value) {
		return "", failf("Ungültiger Vorlagename: „%s“ (erlaubt: Buchstabe, dann Buchstaben, Ziffern, _ und -)", name)
	}
	text, ok, err := db.TemplateGet(value)
	if err != nil {
		return "", err
	}
	if ok {
		return text, nil
	}
	rows, err := db.TemplateNames()
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", failf("Unbekannte Vorlage „%s“; es gibt keine Vorlagen", value)
	}
	order := map[string]int{"bug": 0, "feature": 1, "refactor": 2, "chore": 3}
	sort.SliceStable(rows, func(left, right int) bool {
		leftRank, leftKnown := order[rows[left]]
		rightRank, rightKnown := order[rows[right]]
		if leftKnown != rightKnown {
			return leftKnown
		}
		if leftKnown {
			return leftRank < rightRank
		}
		return rows[left] < rows[right]
	})
	return "", failf("Unbekannte Vorlage „%s“; vorhanden: %s", value, strings.Join(rows, ", "))
}
