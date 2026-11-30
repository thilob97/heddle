// Wecktexte und der Merge-Konflikt-Pfad.
package wake

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/proc"
)

// message baut den Wecktext für eine Erwähnung in einem Ticket.
func message(ticket *jsonv.Object, author, name, text string) (string, error) {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return "", err
	}
	title, err := ticketTextValue(ticket, "title")
	if err != nil {
		return "", err
	}
	return "Ticket " + id + " „" + title + "“: @" + author + " hat dich erwähnt: „" +
		prefixRunes(collapseSpaces(text), 300) + "“. Lies `heddle show " + id +
		"`, arbeite an diesem Ticket weiter und antworte im Ticket mit `heddle comment " +
		id + " --from " + name + " \"…\"`.", nil
}

// ticketTextValue liest ein Pflichtfeld als Text.
func ticketTextValue(ticket *jsonv.Object, key string) (string, error) {
	value, ok := ticket.Get(key)
	if !ok {
		return "", errors.New("Feld fehlt: " + key)
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New("Feld ist kein Text: " + key)
	}
	return text, nil
}

// ticketOptional liest ein optionales Textfeld; fehlt es, ist es leer.
func ticketOptional(ticket *jsonv.Object, key string) (string, error) {
	value, _ := ticket.Get(key)
	return stringOf(value)
}

// shortReason fasst Text einzeilig zusammen, höchstens `limit` Zeichen; leer
// bleibt leer.
func shortReason(text string, limit int) string {
	if text == "" {
		return ""
	}
	return prefixRunes(collapseSpaces(text), limit)
}

// conflictText beschreibt einen Merge-Konflikt als Kommentar für das Ticket.
func conflictText(ticket *jsonv.Object, base string, files []string) (string, error) {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return "", err
	}
	assignee, err := ticketOptional(ticket, "assignee")
	if err != nil {
		return "", err
	}
	if assignee == "" {
		assignee = "zuständig"
	}
	branch, err := ticketOptional(ticket, "branch")
	if err != nil {
		return "", err
	}
	lines := []string{"@" + assignee + " Merge-Konflikt mit " + base +
		" beim Mergen von " + branch + ":"}
	for _, name := range files {
		lines = append(lines, "- "+name)
	}
	lines = append(lines, "Bitte `"+base+"` in den Ticket-Branch einmergen, die "+
		"Konflikte auflösen, dann `heddle verify "+id+"` und erneut "+
		"`heddle handover "+id+"`.")
	return strings.Join(lines, "\n"), nil
}

// conflictWakeText beschreibt einen Merge-Konflikt als Wecktext.
func conflictWakeText(ticket *jsonv.Object, base string, files []string) (string, error) {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return "", err
	}
	title, err := ticketTextValue(ticket, "title")
	if err != nil {
		return "", err
	}
	branch, err := ticketOptional(ticket, "branch")
	if err != nil {
		return "", err
	}
	return "Ticket " + id + " „" + title + "“: Merge-Konflikt mit " + base +
		" beim Mergen von " + branch + ". Betroffene Dateien: " +
		strings.Join(files, ", ") + ". Bitte `" + base +
		"` in den Ticket-Branch einmergen, die Konflikte auflösen, dann `heddle verify " +
		id + "` und erneut `heddle handover " + id + "`.", nil
}

// ticketConflict liefert Basis und Konfliktdateien, wenn der Ticket-Branch mit
// der Basis kollidiert; sonst ok=false.
func ticketConflict(ticket *jsonv.Object) (string, []string, bool) {
	base, err := ticketOptional(ticket, "base")
	if err != nil || base == "" {
		return "", nil, false
	}
	branch, err := ticketOptional(ticket, "branch")
	if err != nil || branch == "" {
		return "", nil, false
	}
	repo, err := ticketOptional(ticket, "repo")
	if err != nil || repo == "" {
		return "", nil, false
	}
	files, err := mergeConflicts(repo, base, branch)
	if err != nil || len(files) == 0 {
		return "", nil, false
	}
	return base, files, true
}

// mergeConflicts liefert die Konfliktdateien beim Mergen von branch in base,
// ohne Worktree oder Refs zu ändern.
func mergeConflicts(repo, base, branch string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var stdout, stderr bytes.Buffer
	command := proc.CommandContext(ctx, "git",
		"merge-tree", "--write-tree", base, branch)
	command.Dir = repo
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		lines := splitLines(stdout.String())
		if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
			return nil, errors.New("Merge-Prüfung lieferte keinen Tree: " + gitDetail(stderr.String(), stdout.String()))
		}
		return []string{}, nil
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return nil, err
	}
	paths := []string{}
	for _, line := range splitLines(stdout.String()) {
		meta, path, found := strings.Cut(line, "\t")
		if !found || path == "" {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 || (fields[2] != "1" && fields[2] != "2" && fields[2] != "3") {
			continue
		}
		if !containsName(paths, path) {
			paths = append(paths, path)
		}
	}
	if len(paths) > 0 {
		return paths, nil
	}
	return nil, errors.New("Merge-Prüfung ist fehlgeschlagen: " + gitDetail(stderr.String(), stdout.String()))
}

// gitDetail liefert stderr oder stdout als gekürzten Fehlertext.
func gitDetail(stderr, stdout string) string {
	source := stderr
	if source == "" {
		source = stdout
	}
	text := trimText(source)
	if text == "" {
		return "unbekannter Fehler"
	}
	return text
}

// splitLines zerlegt Text an den üblichen Zeilengrenzen.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := []string{}
	current := strings.Builder{}
	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		runeValue := runes[index]
		if runeValue == '\r' {
			if index+1 < len(runes) && runes[index+1] == '\n' {
				index++
			}
			lines = append(lines, current.String())
			current.Reset()
			continue
		}
		if runeValue == '\n' || runeValue == '\v' || runeValue == '\f' ||
			runeValue == 0x1c || runeValue == 0x1d || runeValue == 0x1e ||
			runeValue == 0x85 || runeValue == 0x2028 || runeValue == 0x2029 {
			lines = append(lines, current.String())
			current.Reset()
			continue
		}
		current.WriteRune(runeValue)
	}
	if current.Len() > 0 {
		lines = append(lines, current.String())
	}
	return lines
}

// rstripText entfernt nachfolgenden Leerraum für Prompt-Bausteine.
func rstripText(text string) string {
	return strings.TrimRightFunc(text, unicode.IsSpace)
}
