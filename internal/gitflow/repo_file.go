// Repo-Dateien, die Git-Abläufe der CLI schreiben: bestätigte Lehren und
// Entscheidungen in `.fabric`, dazu die Projektkarte.
package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/repowrite"
)

// Lehren und Entscheidungen wie fablib/repos.py.
const (
	lessonsFile   = "lessons.md"
	decisionsFile = "decisions.md"
)

// readText entspricht repos._read: fehlende Datei ergibt "", jeder andere
// Lesefehler einen FabError.
func readText(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, failf("%s ist nicht lesbar: %s", path, errText(err))
	}
	return string(data), true, nil
}

// errText entspricht der Python-Form eines OS-Fehlers (`[Errno 13] …`). Für
// die hier erreichbaren Fälle genügt der Systemtext.
func errText(err error) string {
	return err.Error()
}

// insideRoot entspricht `os.path.commonpath([root, ziel]) == root`.
func insideRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// fabricTarget entspricht dem Sicherheitscheck aus append_lesson/append_decision.
func fabricTarget(raw, name string) (string, string, error) {
	top, err := repowrite.Root(raw)
	if err != nil {
		return "", "", err
	}
	folder, err := repowrite.FabricFolder(top)
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(folder, name)
	if !insideRoot(resolvePath(top), resolvePath(target)) {
		return "", "", failf("%s zeigt nach %s außerhalb von %s; .fabric-Dateien bleiben im Repo",
			target, resolvePath(target), resolvePath(top))
	}
	return top, target, nil
}

// AppendLesson entspricht repos.append_lesson.
func AppendLesson(raw, sentence, reason string) (string, error) {
	top, target, err := fabricTarget(raw, lessonsFile)
	if err != nil {
		return "", err
	}
	text, _, err := readText(target)
	if err != nil {
		return "", err
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "- " + sentence + "\n"
	if err := repowrite.AtomicWriteFile(target, text, 0o644); err != nil {
		return "", err
	}
	commitReason := reason
	if commitReason == "" {
		commitReason = "Lehre bestätigt"
	}
	repowrite.CommitPaths(top, []string{target}, "chore(fabric): "+commitReason)
	return target, nil
}

// AppendDecision entspricht repos.append_decision.
func AppendDecision(raw, ticketID, sentence, reason string, day *string) (string, error) {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return "", failf("Der Entscheidungssatz darf nicht leer sein")
	}
	if strings.ContainsAny(sentence, "\n\r") {
		return "", failf("Der Entscheidungssatz muss eine Zeile bleiben")
	}
	reason = strings.TrimSpace(reason)
	if strings.ContainsAny(reason, "\n\r") {
		return "", failf("Die Begründung muss eine Zeile bleiben")
	}
	stamp := ""
	if day != nil {
		stamp = strings.TrimSpace(*day)
	} else {
		stamp = time.Now().Format("2006-01-02")
	}
	if stamp == "" || strings.ContainsAny(stamp, "\n\r") {
		return "", failf("Das Datum muss eine Zeile bleiben")
	}
	top, target, err := fabricTarget(raw, decisionsFile)
	if err != nil {
		return "", err
	}
	text, _, err := readText(target)
	if err != nil {
		return "", err
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "- " + stamp + " · " + ticketID + ": " + sentence
	if reason != "" {
		text += " · Begründung: " + reason
	}
	text += "\n"
	if err := repowrite.AtomicWriteFile(target, text, 0o644); err != nil {
		return "", err
	}
	repowrite.CommitPaths(top, []string{target},
		"chore(fabric): Entscheidung aus "+ticketID+" bestätigt")
	return target, nil
}
