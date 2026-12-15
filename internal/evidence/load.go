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
		in.Head = CodeHead(worktree, reports.Head(worktree))
		in.Dirty = Dirty(worktree)
	} else {
		in.NoWorktree = true
	}
	id := text(ticket, "id")
	rows, err := db.PipelineRunList(&id)
	if err != nil {
		return Card{}, err
	}
	codeHeads := map[string]string{}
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
		runHead := row.Head.String
		if !in.NoWorktree && runHead != "" && runHead != in.Head {
			if _, ok := codeHeads[runHead]; !ok {
				codeHeads[runHead] = CodeHead(worktree, runHead)
			}
			runHead = codeHeads[runHead]
		}
		in.Runs = append(in.Runs, Run{
			ID:        row.ID,
			Head:      runHead,
			State:     row.State,
			StartedAt: row.StartedAt.Int64,
			Steps:     steps,
		})
	}
	return Evaluate(in), nil
}

// Dirty meldet uncommittete Änderungen an verfolgten Dateien. Exportierte
// Belege unter .heddle/evidence/ zählen nicht.
func Dirty(path string) bool {
	command := proc.Command("git", "status", "--porcelain", "--untracked-files=no")
	command.Dir = path
	out, err := command.Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		if !IsEvidencePath(strings.TrimSpace(line[3:])) {
			return true
		}
	}
	return false
}

// EvidenceDir ist der Ordner, in den `evidence export --commit` die Belege
// eines Tickets schreibt.
const EvidenceDir = ".heddle/evidence"

// IsEvidencePath meldet, ob ein Repo-Pfad eine exportierte Belegdatei ist.
func IsEvidencePath(path string) bool {
	path = strings.Trim(path, "\"")
	if _, after, ok := strings.Cut(path, " -> "); ok {
		path = after
	}
	return strings.HasPrefix(filepath.ToSlash(path), EvidenceDir+"/")
}

// CodeHead ist der Commit, auf den sich Belege beziehen: HEAD, zurückgegangen
// über Commits mit genau einem Eltern-Commit, die nur Dateien unter
// .heddle/evidence/ ändern. So bleibt ein Beleg gültig, nachdem er selbst
// committet wurde. Dieselbe Regel wendet der GitHub-Check von heddle-evidence
// an.
func CodeHead(path, head string) string {
	current := head
	for i := 0; i < 20 && current != ""; i++ {
		parents := gitLines(path, "rev-list", "--parents", "-n", "1", current)
		if len(parents) != 1 {
			return current
		}
		fields := strings.Fields(parents[0])
		if len(fields) != 2 {
			return current
		}
		files := gitLines(path, "diff-tree", "--no-commit-id", "--name-only", "-r", current)
		if len(files) == 0 {
			return current
		}
		for _, file := range files {
			if !IsEvidencePath(file) {
				return current
			}
		}
		current = fields[1]
	}
	return current
}

func gitLines(path string, args ...string) []string {
	command := proc.Command("git", args...)
	command.Dir = path
	out, err := command.Output()
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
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

// SameCode meldet, ob zwei Commits denselben Code tragen: gleich, oder sie
// unterscheiden sich nur durch Commits, die Belege unter .heddle/evidence/
// ablegen (CodeHead).
func SameCode(path, a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	return CodeHead(path, a) == CodeHead(path, b)
}
