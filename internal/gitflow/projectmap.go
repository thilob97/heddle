// Die Projektkarte `.fabric/map.md`: deterministisch aus Git und Dateisystem
// (fablib/projectmap.py). Keine Zeitstempel, kein absoluter Pfad.
package gitflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/repowrite"
)

const (
	mapFile   = "map.md"
	mapPath   = ".fabric/map.md"
	mapTitle  = "# Projektkarte"
	mapEmpty  = "- keine gefunden"
	mapVerify = ".fabric/verify.sh"
)

var mapMarkers = []string{"mod.json", "package.json", "pyproject.toml", "__init__.py"}

// MapResult entspricht dem Dict aus projectmap.build.
type MapResult struct {
	Path      string
	Changed   bool
	Committed bool
}

// tracked entspricht projectmap._tracked: (Modus, Pfad), ohne die Karte selbst.
func tracked(top string) [][2]string {
	stdout, _, code, err := Git([]string{"ls-files", "-z", "-s"}, top)
	if err != nil || code != 0 {
		return nil
	}
	rows := [][2]string{}
	for _, entry := range strings.Split(stdout, "\x00") {
		if entry == "" {
			continue
		}
		meta, name, found := strings.Cut(entry, "\t")
		if !found || name == "" || name == mapPath {
			continue
		}
		mode := strings.SplitN(meta, " ", 2)[0]
		rows = append(rows, [2]string{mode, name})
	}
	sort.SliceStable(rows, func(left, right int) bool {
		return rows[left][1] < rows[right][1]
	})
	return rows
}

// structureLines entspricht projectmap._structure.
func structureLines(rows [][2]string) []string {
	counts := map[string]int{}
	dirs := map[string]bool{}
	rootFiles := []string{}
	for _, row := range rows {
		parts := strings.Split(row[1], "/")
		if len(parts) == 1 {
			rootFiles = append(rootFiles, row[1])
			continue
		}
		parent := strings.Join(parts[:len(parts)-1], "/")
		counts[parent]++
		for depth := 1; depth < len(parts); depth++ {
			dirs[strings.Join(parts[:depth], "/")] = true
		}
	}
	lines := []string{}
	for _, name := range rootFiles {
		lines = append(lines, "- `"+name+"`")
	}
	byParent := map[string][]string{}
	for folder := range dirs {
		parent := ""
		if index := strings.LastIndex(folder, "/"); index >= 0 {
			parent = folder[:index]
		}
		byParent[parent] = append(byParent[parent], folder)
	}
	var walk func(parent string, indent int)
	walk = func(parent string, indent int) {
		children := append([]string(nil), byParent[parent]...)
		sort.Strings(children)
		for _, folder := range children {
			count := counts[folder]
			label := "Dateien"
			if count == 1 {
				label = "Datei"
			}
			lines = append(lines, strings.Repeat("  ", indent)+"- `"+folder+"/` — "+
				strconv.Itoa(count)+" "+label)
			if indent < 1 {
				walk(folder, indent+1)
			}
		}
	}
	walk("", 0)
	if len(lines) == 0 {
		return []string{mapEmpty}
	}
	return lines
}

// moduleLines entspricht projectmap._modules.
func moduleLines(rows [][2]string) []string {
	seen := map[string]map[string]bool{}
	for _, row := range rows {
		name := row[1]
		base := name
		if index := strings.LastIndex(name, "/"); index >= 0 {
			base = name[index+1:]
		}
		known := false
		for _, marker := range mapMarkers {
			if marker == base {
				known = true
				break
			}
		}
		if !known {
			continue
		}
		folder := "."
		if index := strings.LastIndex(name, "/"); index >= 0 {
			folder = name[:index]
		}
		if seen[folder] == nil {
			seen[folder] = map[string]bool{}
		}
		seen[folder][base] = true
	}
	if len(seen) == 0 {
		return []string{mapEmpty}
	}
	folders := make([]string, 0, len(seen))
	for folder := range seen {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	lines := []string{}
	for _, folder := range folders {
		present := []string{}
		for _, marker := range mapMarkers {
			if seen[folder][marker] {
				present = append(present, marker)
			}
		}
		label := folder + "/"
		if folder == "." {
			label = "./"
		}
		lines = append(lines, "- `"+label+"` — "+strings.Join(present, ", "))
	}
	return lines
}

// joinPackage entspricht projectmap._join.
func joinPackage(base, value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	if filepath.IsAbs(value) {
		return value, true
	}
	value = strings.TrimPrefix(value, "./")
	joined := value
	if base != "." {
		joined = base + "/" + value
	}
	cleaned := filepath.ToSlash(filepath.Clean(joined))
	return cleaned, true
}

// packageEntries entspricht projectmap._package_entries.
func packageEntries(top, folder string) (string, []string, bool) {
	name := "package.json"
	if folder != "." {
		name = folder + "/package.json"
	}
	data, err := os.ReadFile(filepath.Join(top, filepath.FromSlash(name)))
	if err != nil {
		return "", nil, false
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return "", nil, false
	}
	object, ok := value.(map[string]any)
	if !ok {
		return "", nil, false
	}
	parts := []string{}
	if binary, ok := object["bin"].(string); ok {
		if target, ok := joinPackage(folder, binary); ok {
			parts = append(parts, "bin: "+target)
		}
	} else if binary, ok := object["bin"].(map[string]any); ok {
		keys := make([]string, 0, len(binary))
		for key := range binary {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			text, ok := binary[key].(string)
			if !ok {
				continue
			}
			if target, ok := joinPackage(folder, text); ok {
				parts = append(parts, "bin."+key+": "+target)
			}
		}
	}
	if main, ok := object["main"].(string); ok {
		if target, ok := joinPackage(folder, main); ok {
			parts = append(parts, "main: "+target)
		}
	}
	return name, parts, true
}

// entrypointLines entspricht projectmap._entrypoints.
func entrypointLines(top string, rows [][2]string) []string {
	lines := []string{}
	for _, row := range rows {
		if row[0] == "100755" {
			lines = append(lines, "- `"+row[1]+"` (ausführbar)")
		}
	}
	type entry struct {
		name  string
		parts []string
	}
	packages := []entry{}
	for _, row := range rows {
		name := row[1]
		base := name
		if index := strings.LastIndex(name, "/"); index >= 0 {
			base = name[index+1:]
		}
		if base != "package.json" {
			continue
		}
		folder := "."
		if index := strings.LastIndex(name, "/"); index >= 0 {
			folder = name[:index]
		}
		fileName, parts, ok := packageEntries(top, folder)
		if ok && len(parts) > 0 {
			packages = append(packages, entry{name: fileName, parts: parts})
		}
	}
	sort.SliceStable(packages, func(left, right int) bool {
		return packages[left].name < packages[right].name
	})
	for _, item := range packages {
		lines = append(lines, "- `"+item.name+"` — "+strings.Join(item.parts, ", "))
	}
	if len(lines) == 0 {
		return []string{mapEmpty}
	}
	return lines
}

// commandLines entspricht projectmap._commands.
func commandLines(top string) []string {
	commands := []string{}
	data, err := os.ReadFile(filepath.Join(top, ".fabric", "pipeline.json"))
	if err == nil {
		var value any
		if json.Unmarshal(data, &value) == nil {
			if object, ok := value.(map[string]any); ok {
				if steps, ok := object["steps"].([]any); ok {
					for _, step := range steps {
						item, ok := step.(map[string]any)
						if !ok {
							continue
						}
						run, ok := item["run"].(string)
						if ok && strings.TrimSpace(run) != "" {
							commands = append(commands, strings.TrimSpace(run))
						}
					}
				}
			}
		}
	}
	if len(commands) == 0 && isFile(filepath.Join(top, ".fabric", "verify.sh")) {
		commands = append(commands, "sh .fabric/verify.sh")
	}
	lines := []string{}
	for _, command := range commands {
		lines = append(lines, "- `"+command+"`")
	}
	if len(lines) == 0 {
		return []string{mapEmpty}
	}
	return lines
}

// Render erzeugt den deterministischen Karteninhalt.
func Render(top string) string {
	rows := tracked(top)
	blocks := []string{
		mapTitle,
		"## Struktur\n\n" + strings.Join(structureLines(rows), "\n"),
		"## Module\n\n" + strings.Join(moduleLines(rows), "\n"),
		"## Einstiegspunkte\n\n" + strings.Join(entrypointLines(top, rows), "\n"),
		"## Testbefehle\n\n" + strings.Join(commandLines(top), "\n"),
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// BuildMap entspricht projectmap.build: nur bei Änderung schreiben und
// committen. Das config-Ereignis schreibt der Aufrufer.
func BuildMap(raw string) (MapResult, error) {
	top, err := repowrite.Root(raw)
	if err != nil {
		return MapResult{}, err
	}
	folder, err := repowrite.FabricFolder(top)
	if err != nil {
		return MapResult{}, err
	}
	target := filepath.Join(folder, mapFile)
	text := Render(top)
	current, _, readErr := readText(target)
	if readErr != nil {
		return MapResult{}, readErr
	}
	if current == text {
		return MapResult{Path: target, Changed: false, Committed: false}, nil
	}
	if err := repowrite.AtomicWriteFile(target, text, 0o644); err != nil {
		return MapResult{}, err
	}
	committed := repowrite.CommitPaths(top, []string{target},
		"chore(fabric): Projektkarte erneuert")
	return MapResult{Path: target, Changed: true, Committed: committed}, nil
}
