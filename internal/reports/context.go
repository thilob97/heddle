// Prompt-Kontext aus Projekt-Steckbrief, Entscheidungen, Wissensordner,
// Projektkarte und Team-Brief.
package reports

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/roster"
)

const (
	defaultContextLimit = 6000
	projectTitle        = "Projekt-Steckbrief"
	decisionTitle       = "Entscheidungen"
	wissenTitle         = "Wissensordner"
	mapTitle            = "Projektkarte"
	briefTitle          = "Team-Brief"
	hint                = "[…] gekürzt, vollständig in {source}"
	shortHint           = "[…] gekürzt"
	decisionLimit       = 5
	decisionReserve     = 4
)

// minLimit ist die Länge des kürzesten vollständigen Hinweises.
var minLimit = utf8.RuneCountInString(shortHint)

// runeLen zählt die Zeichen (Runen) eines Textes.
func runeLen(text string) int { return utf8.RuneCountInString(text) }

// trimSpace entfernt Leerraum an beiden Enden.
func trimSpace(text string) string {
	return strings.TrimFunc(text, unicode.IsSpace)
}

// Limit liefert das Kontextlimit für die Ausgabe von `context --json`.
func Limit(data *roster.Data) int { return contextLimit(data) }

// contextLimit liefert das Kontextlimit; ohne Roster gilt der Standard.
func contextLimit(data *roster.Data) int {
	if data == nil {
		return defaultContextLimit
	}
	expansion, err := data.Expansion()
	if err != nil {
		return defaultContextLimit
	}
	return expansion.ContextLimit
}

// compose verbindet die nicht-leeren Abschnitte mit ihrer Überschrift.
func compose(sections [][2]string) string {
	var parts []string
	for _, section := range sections {
		text := trimSpace(section[1])
		if text != "" {
			parts = append(parts, "## "+section[0]+"\n\n"+text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// clip kürzt Text auf maximum Zeichen und ergänzt bei Bedarf einen Hinweis.
func clip(text string, maximum int, source string) (string, bool) {
	if maximum == 0 {
		return "", false
	}
	if runeLen(text) <= maximum {
		return text, false
	}
	marker := "\n\n" + shortHint
	if source != "" {
		marker = "\n\n" + strings.Replace(hint, "{source}", source, 1)
	}
	if runeLen(marker) > maximum {
		marker = shortHint
	}
	room := maximum - runeLen(marker)
	if room < 1 {
		return marker, true
	}
	return trimSpaceRight(prefixRunes(text, room)) + marker, true
}

// trimSpaceRight entfernt Leerraum am Ende.
func trimSpaceRight(text string) string {
	return strings.TrimRightFunc(text, unicode.IsSpace)
}

// prefixRunes entspricht text[:limit] in Zeichen.
func prefixRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}

// fitBlock passt einen Text in den freien Platz ein und kürzt ihn sonst.
func fitBlock(text string, room int, source string) (string, bool) {
	if text == "" {
		return "", false
	}
	if runeLen(text) <= room {
		return text, false
	}
	if room < minLimit {
		return "", true
	}
	return clip(text, room, source)
}

// minimumBlock liefert die ersten Abschnitte samt Kürzungshinweis.
func minimumBlock(text, source string, prefixParts int) string {
	parts := strings.Split(text, "\n\n")
	if prefixParts < len(parts) {
		parts = parts[:prefixParts]
	}
	marker := shortHint
	if source != "" {
		marker = strings.Replace(hint, "{source}", source, 1)
	}
	return strings.Join(parts, "\n\n") + "\n\n" + marker
}

// reserveBlock berechnet den Platzbedarf des Mindestblocks.
func reserveBlock(text, source string, prefixParts int) int {
	minimum := runeLen(minimumBlock(text, source, prefixParts))
	if runeLen(text) < minimum {
		return runeLen(text)
	}
	return minimum
}

// repoLabel liefert den Basisnamen des obersten oder des absoluten Pfads.
func repoLabel(top, raw string) string {
	if top != "" {
		return filepath.Base(top)
	}
	return filepath.Base(absPath(expandUser(raw)))
}

// ContextOptions bündelt die Eingaben von context.build_paths.
type ContextOptions struct {
	Roster   *roster.Data
	Repos    []string
	Brief    string
	HasPaths bool
	Report   bool
}

// ContextResult ist das Ergebnis mit `report=True`.
type ContextResult struct {
	Text    string
	Clipped bool
}

// BuildContext baut den Prompt-Kontext aus den übergebenen Pfaden.
func BuildContext(options ContextOptions) (ContextResult, error) {
	maximum := contextLimit(options.Roster)
	paths := options.Repos
	type projectSection struct {
		label string
		path  string
		text  string
	}
	var projects []projectSection
	for _, raw := range paths {
		text := ProjectText(raw)
		if strings.TrimSpace(text) == "" {
			continue
		}
		top, path, ok := ProjectPath(raw)
		if !ok {
			continue
		}
		projects = append(projects, projectSection{label: repoLabel(top, raw), path: path, text: text})
	}
	var sections [][2]string
	var found []string
	for _, project := range projects {
		title := projectTitle
		if len(projects) != 1 {
			title = projectTitle + ": " + project.label
		}
		sections = append(sections, [2]string{title, project.text})
		if project.path != "" {
			found = append(found, project.path)
		}
	}
	projectText := compose(sections)
	briefText := trimSpace(options.Brief)
	briefBlock := ""
	if briefText != "" {
		briefBlock = compose([][2]string{{briefTitle, briefText}})
	}
	decisionLines := DecisionsMany(paths, decisionLimit)
	decisionText := decisionBlock(decisionLines)
	decisionSource := strings.Join(DecisionPaths(paths), ", ")

	type knowledgeSection struct {
		label  string
		folder string
		files  []KnowledgeFile
	}
	var knowledge []knowledgeSection
	for _, raw := range paths {
		top, folder, ok := KnowledgePath(raw)
		if !ok {
			continue
		}
		files, err := KnowledgeFiles(raw)
		if err != nil {
			return ContextResult{}, err
		}
		if len(files) == 0 {
			continue
		}
		knowledge = append(knowledge, knowledgeSection{
			label: repoLabel(top, raw), folder: folder, files: files})
	}
	var knowledgeSections [][2]string
	var knowledgeFound []string
	for _, entry := range knowledge {
		title := wissenTitle
		if len(knowledge) != 1 {
			title = wissenTitle + ": " + entry.label
		}
		names := make([]string, 0, len(entry.files))
		for _, file := range entry.files {
			names = append(names, "- "+file.Name)
		}
		knowledgeSections = append(knowledgeSections,
			[2]string{title, strings.Join([]string{entry.folder, strings.Join(names, "\n")}, "\n\n")})
		knowledgeFound = append(knowledgeFound, entry.folder)
	}
	knowledgeText := compose(knowledgeSections)
	knowledgeSource := strings.Join(knowledgeFound, ", ")

	type mapSection struct {
		label  string
		target string
	}
	var maps []mapSection
	for _, raw := range paths {
		top, target, ok := MapPath(raw)
		if !ok || !isFile(target) {
			continue
		}
		target = realPath(target)
		maps = append(maps, mapSection{label: repoLabel(top, raw), target: target})
	}
	var mapSections [][2]string
	var mapFound []string
	for _, entry := range maps {
		title := mapTitle
		if len(maps) != 1 {
			title = mapTitle + ": " + entry.label
		}
		mapSections = append(mapSections, [2]string{title, entry.target})
		mapFound = append(mapFound, entry.target)
	}
	mapText := compose(mapSections)
	mapSource := strings.Join(mapFound, ", ")
	briefSource := ""
	if briefBlock != "" {
		briefSource = fallbackSource(options.Roster)
	}
	projectSource := strings.Join(found, ", ")

	if maximum == 0 {
		return ContextResult{}, nil
	}
	clipped := false
	blocks := []string{}
	for _, part := range []string{projectText, decisionText, knowledgeText, mapText, briefBlock} {
		if part != "" {
			blocks = append(blocks, part)
		}
	}
	if runeLen(strings.Join(blocks, "\n\n")) > maximum {
		budget := maximum / decisionReserve
		if minLimit > budget {
			budget = minLimit
		}
		withoutProject := maximum - runeLen(projectText)
		if projectText != "" {
			withoutProject -= 2
		}
		if withoutProject > budget {
			budget = withoutProject
		}
		if len(decisionLines) > 0 {
			var decisionClipped bool
			decisionText, decisionClipped = clipDecisions(decisionLines, budget, decisionSource)
			clipped = clipped || decisionClipped
		}
	}
	room := maximum - runeLen(decisionText)
	if decisionText != "" {
		room -= 2
	}
	if room < 0 {
		room = 0
	}
	if knowledgeText != "" || mapText != "" {
		needK, needM, needB := 0, 0, 0
		if knowledgeText != "" {
			needK = reserveBlock(knowledgeText, knowledgeSource, 2)
		}
		if mapText != "" {
			needM = reserveBlock(mapText, mapSource, 2)
		}
		if briefBlock != "" {
			needB = reserveBlock(briefBlock, briefSource, 1)
		}
		projectRoom := room
		if needK != 0 {
			projectRoom -= needK + 2
		}
		if needM != 0 {
			projectRoom -= needM + 2
		}
		if needB != 0 {
			projectRoom -= needB + 2
		}
		if projectRoom < 0 {
			projectRoom = 0
		}
		if projectText != "" {
			var projectClipped bool
			projectText, projectClipped = fitBlock(projectText, projectRoom, projectSource)
			clipped = clipped || projectClipped
		}
		remaining := room - runeLen(projectText)
		if projectText != "" {
			remaining -= 2
		}
		if remaining < 0 {
			remaining = 0
		}
		knowledgeRoom := remaining
		if needM != 0 {
			knowledgeRoom -= needM + 2
		}
		if needB != 0 {
			knowledgeRoom -= needB + 2
		}
		if knowledgeRoom < 0 {
			knowledgeRoom = 0
		}
		var knowledgeClipped bool
		knowledgeText, knowledgeClipped = fitBlock(knowledgeText, knowledgeRoom, knowledgeSource)
		clipped = clipped || knowledgeClipped
		remaining = remaining - runeLen(knowledgeText)
		if knowledgeText != "" {
			remaining -= 2
		}
		if remaining < 0 {
			remaining = 0
		}
		mapRoom := remaining
		if needB != 0 {
			mapRoom -= needB + 2
		}
		if mapRoom < 0 {
			mapRoom = 0
		}
		var mapClipped bool
		mapText, mapClipped = fitBlock(mapText, mapRoom, mapSource)
		clipped = clipped || mapClipped
		remaining = remaining - runeLen(mapText)
		if mapText != "" {
			remaining -= 2
		}
		if remaining < 0 {
			remaining = 0
		}
		if briefBlock != "" {
			var briefClipped bool
			briefBlock, briefClipped = fitBlock(briefBlock, remaining, briefSource)
			clipped = clipped || briefClipped
		}
	} else if projectText != "" && runeLen(projectText) > room {
		// Der Brief entfällt in diesem Zweig vollständig; sein Pfad gehört
		// deshalb in den Hinweis des gekürzten Steckbriefs.
		if briefBlock != "" && fallbackSource(options.Roster) != "" {
			projectSource = strings.Join(append(append([]string{}, found...),
				fallbackSource(options.Roster)), ", ")
		}
		var projectClipped bool
		projectText, projectClipped = fitBlock(projectText, room, projectSource)
		clipped = clipped || projectClipped
		// Ohne Platz für den Steckbrief entfällt auch der Brief.
		briefBlock = ""
	} else if projectText != "" {
		rest := room - runeLen(projectText)
		if briefBlock != "" {
			rest -= 2
			if rest < 0 {
				rest = 0
			}
			var briefClipped bool
			briefBlock, briefClipped = fitBlock(briefBlock, rest, briefSource)
			clipped = clipped || briefClipped
		}
	} else if briefBlock != "" {
		var briefClipped bool
		briefBlock, briefClipped = fitBlock(briefBlock, room, briefSource)
		clipped = clipped || briefClipped
	}
	var parts []string
	for _, part := range []string{projectText, decisionText, knowledgeText, mapText, briefBlock} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return ContextResult{Text: strings.Join(parts, "\n\n"), Clipped: clipped}, nil
}

// fallbackSource liefert die Quellangabe für Roster-Daten.
func fallbackSource(data *roster.Data) string {
	if data == nil {
		return ""
	}
	return "heddle.db/config.roster"
}

// decisionBlock formatiert die Entscheidungen als Aufzählung.
func decisionBlock(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	marked := make([]string, 0, len(lines))
	for _, line := range lines {
		marked = append(marked, "- "+line)
	}
	return compose([][2]string{{decisionTitle, strings.Join(marked, "\n")}})
}

// clipDecisions kürzt die Entscheidungsliste auf das Zeichenlimit.
func clipDecisions(lines []string, maximum int, source string) (string, bool) {
	text := decisionBlock(lines)
	if runeLen(text) <= maximum {
		return text, false
	}
	marker := "\n\n" + shortHint
	if source != "" {
		marker = "\n\n" + strings.Replace(hint, "{source}", source, 1)
	}
	if runeLen(marker) > maximum {
		marker = shortHint
	}
	header := "## " + decisionTitle + "\n\n"
	room := maximum - runeLen(header) - runeLen(marker)
	if room < 1 {
		return marker, true
	}
	var kept []string
	used := 0
	for index := len(lines) - 1; index >= 0; index-- {
		piece := "- " + lines[index]
		need := runeLen(piece)
		if len(kept) > 0 {
			need++
		}
		if used+need > room {
			break
		}
		kept = append(kept, piece)
		used += need
	}
	if len(kept) == 0 {
		kept = []string{prefixRunes("- "+lines[len(lines)-1], room)}
	}
	reversed := make([]string, 0, len(kept))
	for index := len(kept) - 1; index >= 0; index-- {
		reversed = append(reversed, kept[index])
	}
	return header + strings.Join(reversed, "\n") + marker, true
}
