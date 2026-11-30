// Repo-Dateien und bekannte Repos: `.fabric/verify.sh`, `lessons.md`,
// `project.md`, `decisions.md`, `map.md` und der Wissensordner.
package reports

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

const (
	verifyFile  = "verify.sh"
	lessonsFile = "lessons.md"
	projectFile = "project.md"
	decisionStr = "decisions.md"
	mapFile     = "map.md"
	knowledge   = "knowledge"
)

// ProjectTemplate ist die Vorlage für den Projekt-Steckbrief.
const ProjectTemplate = `# Projekt-Steckbrief

## Zweck
Wofür ist das Projekt da, in zwei bis drei Sätzen.

## Nutzer
Wer benutzt es und wofür.

## Architektur
Die wichtigsten Bausteine und ihr Zusammenspiel, kurz.

## Wichtige Befehle
Bauen, testen, prüfen.

## Konventionen
Stil und Abläufe; verweist auf AGENTS.md, statt sie zu doppeln.

## Tabus
Was niemand anfassen oder ändern darf.

## Links
Issues, Doku, Vorschauen.
`

// expandUser ersetzt `~` und `~/…` durch das Benutzerverzeichnis.
func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// absPath liefert den absoluten, normalisierten Pfad ohne aufgelöste
// Symlinks.
func absPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return absolute
}

// realPath löst Symlinks auf und liefert sonst den absoluten Pfad.
func realPath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return absPath(path)
	}
	if !filepath.IsAbs(resolved) {
		return absPath(resolved)
	}
	return resolved
}

// GitCheckout liefert die Git-Wurzel und bildet einen verlinkten Worktree
// auf den Haupt-Checkout ab. ok ist falsch, wenn der Pfad in keinem Repo
// liegt.
func GitCheckout(path string) (string, bool) {
	top := Toplevel(path)
	if top == "" {
		return "", false
	}
	top = realPath(top)
	stdout, stderr, code, err := git([]string{"rev-parse", "--git-common-dir"}, top)
	if err != nil || code != 0 {
		return top, true
	}
	_ = stderr
	common := strings.TrimSpace(stdout)
	if common == "" {
		return top, true
	}
	folder := common
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(top, common)
	}
	folder = realPath(folder)
	if filepath.Base(folder) != ".git" {
		// Bare-Repo oder eigener Git-Ordner: kein separater Haupt-Checkout.
		return top, true
	}
	candidate := filepath.Dir(folder)
	if isDir(candidate) && Toplevel(candidate) != "" {
		return realPath(candidate), true
	}
	return top, true
}

// RepoPaths liefert Prüfskript, Lernnotizen und Ordner.
func RepoPaths(top string) (script, lessons, folder string) {
	folder = filepath.Join(top, ".fabric")
	return filepath.Join(folder, verifyFile), filepath.Join(folder, lessonsFile), folder
}

// RepoRoot liefert die geprüfte Git-Wurzel eines Ordners.
func RepoRoot(raw string) (string, error) {
	path := absPath(expandUser(raw))
	if !isDir(path) {
		return "", failf("Ordner gibt es nicht: %s", path)
	}
	top, ok := GitCheckout(path)
	if !ok {
		return "", failf("„%s“ ist keine Git-Wurzel; .fabric/ gehört in den "+
			"Haupt-Checkout eines Repos", path)
	}
	return top, nil
}

// readText liest eine Datei; eine fehlende Datei ist kein Fehler.
func readText(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, failf("%s ist nicht lesbar: %v", path, err)
	}
	return string(data), true, nil
}

// RepoFile liefert Wurzel und Datei eines vorhandenen Repos, sonst ok=false.
func RepoFile(raw, name string) (top, file string, ok bool) {
	if raw == "" {
		return "", "", false
	}
	path := absPath(expandUser(raw))
	if !isDir(path) {
		return "", "", false
	}
	checkout, found := GitCheckout(path)
	if !found {
		return "", "", false
	}
	_, _, folder := RepoPaths(checkout)
	return checkout, filepath.Join(folder, name), true
}

// DecisionPath liefert die Entscheidungsdatei des Repos.
func DecisionPath(raw string) (string, string, bool) {
	return RepoFile(raw, decisionStr)
}

// ProjectPath liefert die Projektdatei des Repos.
func ProjectPath(raw string) (string, string, bool) {
	return RepoFile(raw, projectFile)
}

// KnowledgePath liefert den Wissensordner des Repos.
func KnowledgePath(raw string) (string, string, bool) {
	return RepoFile(raw, knowledge)
}

// MapPath liefert die Projektkarte des Repos.
func MapPath(raw string) (string, string, bool) {
	return RepoFile(raw, mapFile)
}

// lessonLines liefert die Zeilen ohne Leerzeilen, Überschriften
// und Aufzählungszeichen.
func lessonLines(text string) []string {
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = stripLessonMarker(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// stripLessonMarker entfernt ein führendes Aufzählungszeichen.
func stripLessonMarker(line string) string {
	if line == "" {
		return line
	}
	if line[0] == '-' || line[0] == '*' || line[0] == '+' {
		rest := strings.TrimLeft(line[1:], " \t\n\r\f\v")
		if len(rest) < len(line[1:]) {
			return strings.TrimSpace(rest)
		}
		return strings.TrimSpace(line)
	}
	index := 0
	for index < len(line) && line[index] >= '0' && line[index] <= '9' {
		index++
	}
	if index > 0 && index+1 < len(line) && line[index] == '.' {
		rest := strings.TrimLeft(line[index+1:], " \t\n\r\f\v")
		if len(rest) < len(line[index+1:]) {
			return strings.TrimSpace(rest)
		}
	}
	return strings.TrimSpace(line)
}

// Decisions liefert die letzten limit Sätze.
func Decisions(raw string, limit int) []string {
	_, target, ok := DecisionPath(raw)
	if !ok {
		return nil
	}
	text, found, err := readText(target)
	if err != nil || !found {
		return nil
	}
	lines := lessonLines(text)
	if limit > 0 && len(lines) > limit {
		lines = lines[len(lines)-limit:]
	} else if limit <= 0 {
		return nil
	}
	return lines
}

// DecisionPaths liefert die vorhandenen Entscheidungsdateien.
func DecisionPaths(paths []string) []string {
	var found []string
	for _, raw := range paths {
		_, target, ok := DecisionPath(raw)
		if ok && isFile(target) {
			found = append(found, target)
		}
	}
	return found
}

// DecisionsMany sammelt Entscheidungen aus mehreren Repos.
func DecisionsMany(paths []string, limit int) []string {
	type group struct {
		name  string
		lines []string
	}
	var groups []group
	for _, raw := range paths {
		top, _, ok := DecisionPath(raw)
		if !ok {
			continue
		}
		lines := Decisions(raw, limit)
		if len(lines) > 0 {
			groups = append(groups, group{name: filepath.Base(top), lines: lines})
		}
	}
	if len(groups) == 0 {
		return nil
	}
	var flattened []string
	for _, item := range groups {
		for _, line := range item.lines {
			if len(groups) > 1 {
				flattened = append(flattened, item.name+": "+line)
			} else {
				flattened = append(flattened, line)
			}
		}
	}
	if limit > 0 && len(flattened) > limit {
		flattened = flattened[len(flattened)-limit:]
	}
	return flattened
}

// ProjectText liefert den Inhalt der Projektdatei.
func ProjectText(raw string) string {
	_, target, ok := ProjectPath(raw)
	if !ok {
		return ""
	}
	text, found, err := readText(target)
	if err != nil || !found {
		return ""
	}
	return text
}

// KnowledgeFile ist eine Datei im Wissensordner.
type KnowledgeFile struct {
	Name string
	Size int64
	Kind string
}

// knowledgeKind bestimmt die Art einer Datei im Wissensordner.
func knowledgeKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "PDF"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "Bild"
	case ".md", ".markdown", ".txt":
		return "Notiz"
	}
	return "Datei"
}

// KnowledgeFiles liefert die regulären Dateien nach Name, ohne Verstecktes.
func KnowledgeFiles(raw string) ([]KnowledgeFile, error) {
	_, folder, ok := KnowledgePath(raw)
	if !ok || !isDir(folder) {
		return nil, nil
	}
	names, err := os.ReadDir(folder)
	if err != nil {
		return nil, failf("%s ist nicht lesbar: %v", folder, err)
	}
	rows := []KnowledgeFile{}
	for _, entry := range names {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		info, err := os.Lstat(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		rows = append(rows, KnowledgeFile{
			Name: name,
			Size: info.Size(),
			Kind: knowledgeKind(name),
		})
	}
	sort.Slice(rows, func(left, right int) bool { return rows[left].Name < rows[right].Name })
	return rows, nil
}

// RepoRow ist eine Zeile von `repos`.
type RepoRow struct {
	Path          string
	Branch        string
	OpenTickets   int
	VerifyExists  bool
	LessonsExists bool
	ProjectExists bool
}

// Known liefert Repos aus Tickets, den Team-Repos im Roster und extra;
// jeder Pfad wird nur einmal aufgelöst.
func Known(db *store.DB, extra []string) ([]RepoRow, error) {
	checkouts := map[string]string{}
	checkout := func(raw string) string {
		path := absPath(expandUser(raw))
		if cached, ok := checkouts[path]; ok {
			return cached
		}
		top := ""
		if isDir(path) {
			top, _ = GitCheckout(path)
		}
		checkouts[path] = top
		return top
	}
	ticketsByRoot := map[string][]store.TicketRepo{}
	tickets, err := db.TicketRepos()
	if err != nil {
		return nil, err
	}
	for _, ticket := range tickets {
		if ticket.Repo == "" {
			continue
		}
		top := checkout(ticket.Repo)
		if top == "" {
			continue
		}
		ticketsByRoot[top] = append(ticketsByRoot[top], ticket)
	}
	teamRepos, err := TeamRepos(db)
	if err != nil {
		return nil, err
	}
	allRepos := append(append([]string{}, teamRepos...), extra...)
	for _, raw := range allRepos {
		top := checkout(raw)
		if top == "" {
			continue
		}
		if _, ok := ticketsByRoot[top]; !ok {
			ticketsByRoot[top] = nil
		}
	}
	roots := make([]string, 0, len(ticketsByRoot))
	for root := range ticketsByRoot {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	rows := make([]RepoRow, 0, len(roots))
	for _, top := range roots {
		script, lessons, folder := RepoPaths(top)
		open := 0
		for _, ticket := range ticketsByRoot[top] {
			if ticket.Status != "done" && ticket.Status != "dropped" {
				open++
			}
		}
		rows = append(rows, RepoRow{
			Path:          top,
			Branch:        Branch(top),
			OpenTickets:   open,
			VerifyExists:  isFile(script),
			LessonsExists: isFile(lessons),
			ProjectExists: isFile(filepath.Join(folder, projectFile)),
		})
	}
	return rows, nil
}

// ShowRepo liefert die Repo-Dateien; das Objekt hält die feste
// Schlüsselreihenfolge.
func ShowRepo(raw string) (*jsonv.Object, error) {
	top, err := RepoRoot(raw)
	if err != nil {
		return nil, err
	}
	script, lessons, folder := RepoPaths(top)
	project := filepath.Join(folder, projectFile)
	verify, verifyExists, err := readText(script)
	if err != nil {
		return nil, err
	}
	lessonsText, lessonsExists, err := readText(lessons)
	if err != nil {
		return nil, err
	}
	projectText, projectExists, err := readText(project)
	if err != nil {
		return nil, err
	}
	files, err := KnowledgeFiles(raw)
	if err != nil {
		return nil, err
	}
	fileRows := jsonv.Array{}
	for _, file := range files {
		fileRows = append(fileRows, jsonv.New().
			Set("name", file.Name).
			Set("size", file.Size).
			Set("kind", file.Kind))
	}
	return jsonv.New().
		Set("path", top).
		Set("branch", Branch(top)).
		Set("verify", textEntry(verify, verifyExists)).
		Set("lessons", textEntry(lessonsText, lessonsExists)).
		Set("project", textEntry(projectText, projectExists)).
		Set("project_template", ProjectTemplate).
		Set("knowledge", jsonv.New().
			Set("exists", isDir(filepath.Join(folder, knowledge))).
			Set("files", fileRows)), nil
}

func textEntry(text string, exists bool) *jsonv.Object {
	var value any
	if exists {
		value = text
	}
	return jsonv.New().Set("exists", exists).Set("text", value)
}

// isFile prüft, ob der Pfad auf eine reguläre Datei verweist.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
