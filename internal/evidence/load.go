package evidence

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// Load liest HEAD, Arbeitsbaum und die abgeschlossenen `verify`-Läufe eines
// Tickets und wertet seine Kriterien aus. Ohne Kriterien fasst Load weder Git
// noch die Läufe an.
func Load(db *store.DB, ticket *jsonv.Object) (Card, error) {
	criteria := Criteria(ticket)
	if len(criteria) == 0 {
		return Card{}, nil
	}
	if status := text(ticket, "status"); status == "done" || status == "dropped" {
		// Nach Abnahme oder Verwerfen ist der Worktree weg; ausgewertet wird
		// nichts mehr, die festgelegten Kriterien bleiben im Ticket.
		card := Card{Closed: true}
		for _, criterion := range criteria {
			card.Results = append(card.Results, Result{Criterion: criterion, State: Open, Reason: "Ticket ist " + status})
		}
		return card, nil
	}
	in := Input{Criteria: criteria}
	worktree := text(ticket, "worktree")
	if worktree != "" && isDir(worktree) {
		in.Head = reports.Head(worktree)
		in.Dirty = Dirty(worktree)
	} else {
		in.NoWorktree = true
	}
	id := text(ticket, "id")
	rows, err := db.PipelineRunList(&id)
	if err != nil {
		return Card{}, err
	}
	for _, row := range rows {
		if row.Trigger != "verify" || (row.State != "pass" && row.State != "fail") {
			continue
		}
		// Nur Läufe im Worktree des Tickets belegen etwas; die Probe des
		// Merge-Stands bei der Übergabe läuft in einem eigenen Ordner.
		if worktree == "" || !samePath(row.Worktree.String, worktree) {
			continue
		}
		steps, err := db.PipelineSteps(row.ID)
		if err != nil {
			return Card{}, err
		}
		in.Runs = append(in.Runs, Run{
			ID:        row.ID,
			Head:      row.Head.String,
			State:     row.State,
			StartedAt: row.StartedAt.Int64,
			Steps:     steps,
		})
	}
	return Evaluate(in), nil
}

// Dirty meldet uncommittete Änderungen an verfolgten Dateien.
func Dirty(path string) bool {
	command := proc.Command("git", "status", "--porcelain", "--untracked-files=no")
	command.Dir = path
	out, err := command.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
