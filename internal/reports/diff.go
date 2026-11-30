// Änderungen eines Tickets gegenüber der Basis und die Nachweise aus
// Anhängen und Handover-Ereignissen.
package reports

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// osStat liefert Informationen zur Datei oder einen Fehler.
func osStat(path string) (os.FileInfo, error) { return os.Stat(path) }

var (
	urlText    = regexp.MustCompile(`(?i)https?://\S+`)
	proofToken = regexp.MustCompile(`(?i)[A-Za-z0-9_.@+\-]+(?:/[A-Za-z0-9_.@+\-]+)*/[A-Za-z0-9_.@+\-]+\.[A-Za-z0-9]+|[A-Za-z0-9_.@+\-]+\.[A-Za-z0-9]{2,10}\b`)
)

var attachmentSuffixes = []string{".png", ".jpg", ".jpeg", ".gif", ".webp"}

// isImage prüft, ob die Dateiendung auf ein Bild verweist.
func isImage(path string) bool {
	suffix := strings.ToLower(filepath.Ext(path))
	for _, candidate := range attachmentSuffixes {
		if suffix == candidate {
			return true
		}
	}
	return false
}

// DiffResult ist der Aufbau von `diff` ohne `--file`.
type DiffResult struct {
	ID        string
	Base      string
	Branch    string
	Head      string
	MergeBase string
	Files     []Numstat
	Commits   []Commit
	Proofs    jsonv.Array
}

// DiffTicket sammelt Änderungen und Nachweise eines Tickets.
func DiffTicket(db *store.DB, ticket *jsonv.Object) (*DiffResult, error) {
	id := fieldText(field(ticket, "id"))
	repo := fieldText(field(ticket, "repo"))
	base := fieldText(field(ticket, "base"))
	branch := fieldText(field(ticket, "branch"))
	if !isTruthy(field(ticket, "repo")) || !isTruthy(field(ticket, "base")) ||
		!isTruthy(field(ticket, "branch")) {
		return nil, failf("%s: Repo, Basis oder Branch fehlt; heddle dispatch legt sie an", id)
	}
	sha, err := ResolveHead(repo, branch, fieldText(field(ticket, "worktree")))
	if err != nil {
		return nil, err
	}
	files, err := DiffNumstat(repo, base, branch)
	if err != nil {
		return nil, err
	}
	commits, err := DiffCommits(repo, base, branch)
	if err != nil {
		return nil, err
	}
	mergeBase, err := MergeBase(repo, base, branch)
	if err != nil {
		return nil, err
	}
	proofs, err := ticketProofs(db, ticket)
	if err != nil {
		return nil, err
	}
	return &DiffResult{
		ID:        id,
		Base:      base,
		Branch:    branch,
		Head:      sha,
		MergeBase: mergeBase,
		Files:     files,
		Commits:   commits,
		Proofs:    proofs,
	}, nil
}

// DiffFileText liefert den Diff einer einzelnen Datei des Tickets.
func DiffFileText(ticket *jsonv.Object, path string) (string, error) {
	repo := fieldText(field(ticket, "repo"))
	base := fieldText(field(ticket, "base"))
	branch := fieldText(field(ticket, "branch"))
	id := fieldText(field(ticket, "id"))
	if !isTruthy(field(ticket, "repo")) || !isTruthy(field(ticket, "base")) ||
		!isTruthy(field(ticket, "branch")) {
		return "", failf("%s: Repo, Basis oder Branch fehlt; heddle dispatch legt sie an", id)
	}
	if _, err := ResolveHead(repo, branch, fieldText(field(ticket, "worktree"))); err != nil {
		return "", err
	}
	return DiffText(repo, base, branch, path)
}

// ticketProofs führt Anhangs- und Handover-Nachweise ohne Doppelte zusammen.
func ticketProofs(db *store.DB, ticket *jsonv.Object) (jsonv.Array, error) {
	attachments, err := attachmentProofs(db, ticket)
	if err != nil {
		return nil, err
	}
	handovers, err := handoverProofs(db, ticket)
	if err != nil {
		return nil, err
	}
	merged := jsonv.Array{}
	seen := map[string]bool{}
	for _, proof := range append(attachments, handovers...) {
		object, ok := proof.(*jsonv.Object)
		if !ok {
			continue
		}
		key := absPath(fieldText(field(object, "path")))
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, object)
	}
	return merged, nil
}

// attachmentProofs liefert die Nachweise der Ticket-Anhänge.
func attachmentProofs(db *store.DB, ticket *jsonv.Object) (jsonv.Array, error) {
	id := fieldText(field(ticket, "id"))
	models, err := db.AttachmentModels(id)
	if err != nil {
		return nil, err
	}
	rows := jsonv.Array{}
	for _, model := range models {
		name := model.Name
		if name == "" {
			name = "Anhang"
		}
		resolved := db.AttachmentCacheAbs(id, model.Position, name)
		exists := model.HasData || isFile(resolved)
		path := model.Path
		if exists {
			path = resolved
		}
		rows = append(rows, jsonv.New().
			Set("name", name).
			Set("path", path).
			Set("kind", "attachment").
			Set("image", true).
			Set("exists", exists))
	}
	return rows, nil
}

// handoverProofs liefert die im Handover genannten Dateien als Nachweise.
func handoverProofs(db *store.DB, ticket *jsonv.Object) (jsonv.Array, error) {
	id := fieldText(field(ticket, "id"))
	home, err := store.Home()
	if err != nil {
		return nil, err
	}
	roots := []string{
		fieldText(field(ticket, "worktree")),
		fieldText(field(ticket, "repo")),
		filepath.Dir(home),
		home,
	}
	events, err := db.EventRows()
	if err != nil {
		return nil, err
	}
	rows := jsonv.Array{}
	seen := map[string]bool{}
	for _, event := range events {
		if eventText(event.Kind) != "handover" || eventText(event.Ticket) != id {
			continue
		}
		text := urlText.ReplaceAllString(eventText(event.Text), " ")
		for _, path := range proofToken.FindAllString(text, -1) {
			resolved := resolveCandidate(roots, path)
			shown := path
			if resolved != "" {
				shown = resolved
			}
			key := shown
			if resolved != "" {
				key = absPath(shown)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, jsonv.New().
				Set("name", filepath.Base(path)).
				Set("path", shown).
				Set("kind", "handover").
				Set("image", isImage(path)).
				Set("exists", resolved != ""))
		}
	}
	return rows, nil
}

// resolveCandidate sucht den Pfad relativ zu den bekannten Wurzeln.
func resolveCandidate(roots []string, path string) string {
	for _, root := range roots {
		if root == "" {
			continue
		}
		candidate := absPath(filepath.Join(root, path))
		if _, err := osStat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// DiffPayload baut das JSON-Objekt von `diff --json`.
func (result *DiffResult) DiffPayload() *jsonv.Object {
	files := jsonv.Array{}
	for _, file := range result.Files {
		files = append(files, jsonv.New().
			Set("path", file.Path).
			Set("added", file.Added).
			Set("deleted", file.Deleted).
			Set("binary", file.Binary))
	}
	commits := jsonv.Array{}
	for _, commit := range result.Commits {
		commits = append(commits, jsonv.New().
			Set("hash", commit.Hash).
			Set("short", commit.Short).
			Set("subject", commit.Subject).
			Set("author", commit.Author).
			Set("at", commit.At))
	}
	return jsonv.New().
		Set("id", result.ID).
		Set("base", result.Base).
		Set("branch", result.Branch).
		Set("head", result.Head).
		Set("merge_base", result.MergeBase).
		Set("files", files).
		Set("commits", commits).
		Set("proofs", result.Proofs)
}
