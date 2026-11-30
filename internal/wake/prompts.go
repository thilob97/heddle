// Startprompts und Projektkontext: Preamble, Rollenprompt, Lehren und
// Ticket-Steckbrief.
package wake

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// emptyLessons ist der Text, wenn noch keine Lehren bestätigt sind.
const emptyLessons = "- noch keine bestätigten Lehren"

// lessonLimit ist die Höchstzahl der Lehren in einem Prompt.
const lessonLimit = 8

var placeholderRE = regexp.MustCompile(`\{([a-z_]+)\}`)
var lessonMarkerRE = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+`)

// promptText lädt einen Prompt aus der DB; fehlt er, ist das ein Fehler.
func promptText(db *store.DB, rel string) (string, error) {
	text, found, err := db.PromptGet(rel)
	if err != nil {
		return "", err
	}
	if !found {
		return "", &roster.Error{Msg: "Prompt fehlt: " + rel}
	}
	return text, nil
}

// fill ersetzt `{name}`-Platzhalter durch die übergebenen Werte.
func fill(text string, values map[string]string) string {
	return placeholderRE.ReplaceAllStringFunc(text, func(match string) string {
		name := match[1 : len(match)-1]
		if value, ok := values[name]; ok {
			return value
		}
		return match
	})
}

// lessonLines liest die bestätigten Lehren als einzelne Zeilen.
func lessonLines(text string) []string {
	lines := []string{}
	for _, raw := range splitLines(text) {
		line := trimText(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = trimText(lessonMarkerRE.ReplaceAllString(line, ""))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// lessons liefert die letzten Lehren eines Repos.
func lessons(raw string) []string {
	_, target, ok := reports.RepoFile(raw, "lessons.md")
	if !ok {
		return nil
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil
	}
	lines := lessonLines(string(data))
	if len(lines) > lessonLimit {
		lines = lines[len(lines)-lessonLimit:]
	}
	return lines
}

// lessonsText formatiert die Lehren eines Repos als Aufzählung.
func lessonsText(raw string) string {
	lines := lessons(raw)
	if len(lines) == 0 {
		return emptyLessons
	}
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		parts = append(parts, "- "+line)
	}
	return strings.Join(parts, "\n")
}

// lessonsMany sammelt die Lehren mehrerer Repos, bei Bedarf mit Repo-Namen.
func lessonsMany(paths []string) []string {
	type group struct {
		name  string
		lines []string
	}
	groups := []group{}
	for _, raw := range paths {
		top, _, ok := reports.RepoFile(raw, "lessons.md")
		if !ok {
			continue
		}
		lines := lessons(raw)
		if len(lines) > 0 {
			groups = append(groups, group{name: filepath.Base(top), lines: lines})
		}
	}
	if len(groups) == 0 {
		return nil
	}
	flat := []string{}
	for _, entry := range groups {
		for _, line := range entry.lines {
			if len(groups) > 1 {
				flat = append(flat, "- "+entry.name+": "+line)
			} else {
				flat = append(flat, line)
			}
		}
	}
	if len(flat) > lessonLimit {
		flat = flat[len(flat)-lessonLimit:]
	}
	return flat
}

// contextForEntry baut den Projektkontext eines Teams ohne Zusatzpfade.
func contextForEntry(data *roster.Data, team Team) (string, error) {
	result, err := reports.BuildContext(reports.ContextOptions{
		Roster: data,
		Repos:  team.Repos,
		Brief:  team.Brief,
	})
	if err != nil {
		return "", err
	}
	return result.Text, nil
}

// contextForTicket baut den Projektkontext aus Steckbrief des Ticket-Repos und
// Team-Brief.
func contextForTicket(data *roster.Data, ticket *jsonv.Object) (string, error) {
	repo, err := ticketOptional(ticket, "repo")
	if err != nil {
		return "", err
	}
	brief := ""
	if repo != "" {
		entry, err := data.TeamForRepo(repo)
		if err != nil {
			return "", err
		}
		if entry.IsTruthy() {
			name, err := strOr(entry.Obj.GetOr("name"))
			if err != nil {
				return "", err
			}
			team, err := TeamByName(data, name)
			if err != nil {
				return "", err
			}
			brief = team.Brief
		}
	}
	paths := []string{}
	if repo != "" {
		paths = append(paths, repo)
	}
	result, err := reports.BuildContext(reports.ContextOptions{
		Roster: data,
		Repos:  paths,
		Brief:  brief,
	})
	if err != nil {
		return "", err
	}
	return result.Text, nil
}

// ticketText liefert den Ticket-Text ohne Zusatzdaten.
func ticketText(ticket *jsonv.Object) string {
	var cost *jsonv.Object
	if raw, ok := ticket.Get("cost"); ok {
		cost = objectOf(raw)
	}
	return index.TicketText(ticket, nil, cost, nil, nil)
}

// startPrompt baut den Startprompt für einen Agenten an einem Ticket.
func startPrompt(db *store.DB, data *roster.Data, ticket *jsonv.Object, entry Agent, reviewer *string) (string, error) {
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return "", err
	}
	title, err := ticketTextValue(ticket, "title")
	if err != nil {
		return "", err
	}
	worktree, err := ticketOptional(ticket, "worktree")
	if err != nil {
		return "", err
	}
	branch, err := ticketOptional(ticket, "branch")
	if err != nil {
		return "", err
	}
	base, err := ticketOptional(ticket, "base")
	if err != nil {
		return "", err
	}
	repo, err := ticketOptional(ticket, "repo")
	if err != nil {
		return "", err
	}
	reviewerName := ""
	if reviewer != nil {
		reviewerName = *reviewer
	} else {
		expansion, err := data.Expansion()
		if err != nil {
			return "", err
		}
		reviewerName = expansion.Reviewer
	}
	contextText, err := contextForTicket(data, ticket)
	if err != nil {
		return "", err
	}
	values := map[string]string{
		"id":       id,
		"title":    title,
		"agent":    entry.Name,
		"role":     entry.Role,
		"worktree": worktree,
		"branch":   branch,
		"base":     base,
		"reviewer": reviewerName,
		"lessons":  lessonsText(repo),
		"context":  contextText,
	}
	preamble, err := promptText(db, "prompts/preamble.md")
	if err != nil {
		return "", err
	}
	role, err := promptText(db, entry.Prompt)
	if err != nil {
		return "", err
	}
	return rstripText(fill(preamble, values)) + "\n\n" +
		rstripText(fill(role, values)) + "\n\n## Ticket\n\n" +
		rstripText(ticketText(ticket)) + "\n", nil
}

// orchestratorPrompt baut den Startprompt für einen Team-Orchestrator.
func orchestratorPrompt(db *store.DB, data *roster.Data, team Team) (string, error) {
	lines := lessonsMany(team.Repos)
	text := emptyLessons
	if len(lines) > 0 {
		prepared := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.HasPrefix(line, "- ") {
				prepared = append(prepared, line)
				continue
			}
			prepared = append(prepared, "- "+line)
		}
		text = strings.Join(prepared, "\n")
	}
	contextText, err := contextForEntry(data, team)
	if err != nil {
		return "", err
	}
	prompt, err := promptText(db, team.OrchestratorPrompt)
	if err != nil {
		return "", err
	}
	return fill(prompt, map[string]string{"lessons": text, "context": contextText}), nil
}

// orchestratorDir liefert das Arbeitsverzeichnis eines Team-Orchestrators.
func orchestratorDir(team string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := filepath.Join(home, ".herdr", "fabric-orchestrator")
	if team == "" {
		return base, nil
	}
	return filepath.Join(base, team), nil
}

// intText liest eine Zahl aus Text, begrenzt auf `maximum`, sonst `fallback`.
func intText(value roster.Value, fallback, maximum int) int {
	if value.Kind != jsonv.NumberKind && value.Kind != jsonv.StringKind {
		return fallback
	}
	number, err := strconv.Atoi(strings.TrimSpace(value.Text))
	if err != nil {
		return fallback
	}
	if number < 0 {
		number = 0
	}
	if number > maximum {
		number = maximum
	}
	return number
}
