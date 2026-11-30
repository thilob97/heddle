// Workflow-Definitionen: Datei lesen, prüfen, speichern, ersetzen und
// entfernen. Die Prüfung liefert eine normalisierte Kopie und bricht mit
// `Error` ab.
package flows

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Knoten- und Auslöserarten.
var (
	nodeTypes    = []string{"trigger", "agent", "action", "condition", "approval", "end"}
	triggerTypes = []string{"manual", "cron", "ticket_done", "github_issue", "main_red"}
	actionTypes  = []string{"shell", "heddle", "notify"}
)

func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// readFile liest eine Workflow-Datei als JSON-Objekt.
func readFile(path string) (*jsonv.Object, error) {
	expanded := expandUser(path)
	data, err := os.ReadFile(expanded)
	if err != nil {
		return nil, failf("Workflow-Datei %s nicht lesbar: %v", path, err)
	}
	parsed, err := jsonv.Parse(data)
	if err != nil {
		return nil, failf("Workflow-Datei %s ist kein gültiges JSON: %s", path, err.Error())
	}
	if object, ok := parsed.(*jsonv.Object); ok {
		return object, nil
	}
	return nil, failf("Workflow-Definition ist kein JSON-Objekt")
}

func expandUser(path string) string {
	if path == "~" || len(path) > 1 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// Validate liefert eine geprüfte, normalisierte Kopie der Definition.
func Validate(definition *jsonv.Object) (*jsonv.Object, error) {
	if definition == nil {
		return nil, failf("Workflow-Definition ist kein JSON-Objekt")
	}
	nameValue, _ := definition.Get("name")
	name := strings.TrimSpace(textOr(nameValue))
	if name == "" {
		return nil, failf("Workflow braucht einen Namen")
	}
	rawNodes, _ := definition.Get("nodes")
	rawEdges, _ := definition.Get("edges")
	nodeItems, nodesOK := rawNodes.(jsonv.Array)
	if !nodesOK || len(nodeItems) == 0 {
		return nil, failf("%s: Knoten fehlen", name)
	}
	edgeItems, edgesOK := rawEdges.(jsonv.Array)
	if !edgesOK {
		return nil, failf("%s: Kanten fehlen", name)
	}

	nodes := jsonv.Array{}
	byID := map[string]bool{}
	for _, raw := range nodeItems {
		object, ok := raw.(*jsonv.Object)
		if !ok {
			return nil, failf("%s: Knoten ist kein JSON-Objekt", name)
		}
		idValue, _ := object.Get("id")
		nodeID := strings.TrimSpace(textOr(idValue))
		if nodeID == "" {
			return nil, failf("%s: Knoten ohne ID", name)
		}
		if byID[nodeID] {
			return nil, failf("%s: Knoten %s doppelt", name, nodeID)
		}
		kindValue, _ := object.Get("type")
		kind := strings.TrimSpace(textOr(kindValue))
		if !contains(nodeTypes, kind) {
			return nil, failf("%s: Knoten %s hat unbekannten Typ %s",
				name, nodeID, orDash(kind))
		}
		node := cloneObject(object)
		node.Set("id", nodeID)
		node.Set("type", kind)
		switch kind {
		case "trigger":
			triggerValue, _ := node.Get("trigger")
			trigger := strings.TrimSpace(textOr(triggerValue))
			if !contains(triggerTypes, trigger) {
				return nil, failf("%s: Knoten %s hat unbekannten Auslöser %s",
					name, nodeID, orDash(trigger))
			}
			node.Set("trigger", trigger)
			if trigger == "cron" {
				everyValue, _ := node.Get("every_minutes")
				every := int64(0)
				if isTruthy(everyValue) {
					if parsed, ok := intValue(everyValue); ok {
						every = parsed
					}
				}
				if every <= 0 {
					return nil, failf("%s: cron-Auslöser %s braucht every_minutes > 0",
						name, nodeID)
				}
				node.Set("every_minutes", every)
			}
		case "action":
			actionValue, _ := node.Get("action")
			action := strings.TrimSpace(textOr(actionValue))
			if !contains(actionTypes, action) {
				return nil, failf("%s: Knoten %s hat unbekannte Aktion %s",
					name, nodeID, orDash(action))
			}
			node.Set("action", action)
			if action == "shell" || action == "heddle" {
				commandValue, _ := node.Get("command")
				if strings.TrimSpace(textOr(commandValue)) == "" {
					return nil, failf("%s: Aktion %s braucht einen Befehl", name, nodeID)
				}
			}
		case "condition":
			exprValue, _ := node.Get("expr")
			if strings.TrimSpace(textOr(exprValue)) == "" {
				return nil, failf("%s: Bedingung %s braucht einen Ausdruck", name, nodeID)
			}
		}
		byID[nodeID] = true
		nodes = append(nodes, node)
	}

	hasTrigger := false
	hasEnd := false
	for _, value := range nodes {
		kind, _ := value.(*jsonv.Object).Get("type")
		switch kind {
		case "trigger":
			hasTrigger = true
		case "end":
			hasEnd = true
		}
	}
	if !hasTrigger {
		return nil, failf("%s: Auslöser fehlt", name)
	}
	if !hasEnd {
		return nil, failf("%s: Ende fehlt", name)
	}

	edges := jsonv.Array{}
	for _, raw := range edgeItems {
		object, ok := raw.(*jsonv.Object)
		if !ok {
			return nil, failf("%s: Kante ist kein JSON-Objekt", name)
		}
		sourceValue, _ := object.Get("from")
		targetValue, _ := object.Get("to")
		source := strings.TrimSpace(textOr(sourceValue))
		target := strings.TrimSpace(textOr(targetValue))
		if !byID[source] {
			return nil, failf("%s: Kante von unbekanntem Knoten %s", name, orDash(source))
		}
		if !byID[target] {
			return nil, failf("%s: Kante auf unbekannten Knoten %s", name, orDash(target))
		}
		edge := cloneObject(object)
		edge.Set("from", source)
		edge.Set("to", target)
		if value, ok := edge.Get("max_loops"); ok && value != nil {
			limit, parsed := intValue(value)
			if !parsed {
				return nil, failf(
					"%s: Kante %s → %s hat kein gültiges Schleifenlimit",
					name, source, target)
			}
			if limit <= 0 {
				return nil, failf("%s: Kante %s → %s braucht max_loops > 0",
					name, source, target)
			}
			edge.Set("max_loops", limit)
		}
		edges = append(edges, edge)
	}

	for _, cycle := range cycles(edges) {
		limited := false
		for _, index := range cycle {
			edge := edges[index].(*jsonv.Object)
			if value, ok := edge.Get("max_loops"); ok && isTruthy(value) {
				limited = true
			}
		}
		if limited {
			continue
		}
		parts := make([]string, 0, len(cycle)+1)
		for _, index := range cycle {
			edge := edges[index].(*jsonv.Object)
			source, _ := edge.Get("from")
			parts = append(parts, textOr(source))
		}
		last := edges[cycle[len(cycle)-1]].(*jsonv.Object)
		target, _ := last.Get("to")
		parts = append(parts, textOr(target))
		return nil, failf("%s: Zyklus ohne Schleifenlimit: %s", name, strings.Join(parts, " → "))
	}

	limitsValue, hasLimits := definition.Get("limits")
	cleanedLimits := jsonv.New()
	if hasLimits && limitsValue != nil {
		limits := objectOf(limitsValue)
		if limits == nil {
			return nil, failf("%s: limits ist kein JSON-Objekt", name)
		}
		for _, key := range []string{"max_cost", "max_minutes"} {
			value, ok := limits.Get(key)
			if !ok || value == nil || value == "" {
				continue
			}
			number, parsed := floatValue(value)
			if !parsed {
				return nil, failf("%s: limits.%s ist keine Zahl", name, key)
			}
			if number < 0 {
				return nil, failf("%s: limits.%s darf nicht negativ sein", name, key)
			}
			cleanedLimits.Set(key, number)
		}
	}
	result := cloneObject(definition)
	result.Set("name", name)
	result.Set("nodes", nodes)
	result.Set("edges", edges)
	result.Set("limits", cleanedLimits)
	return result, nil
}

// orDash liefert den Text oder einen Gedankenstrich.
func orDash(text string) string {
	if text == "" {
		return "—"
	}
	return text
}

// cycles liefert einfache Zyklen als Kantenindizes.
func cycles(edges jsonv.Array) [][]int {
	adjacency := map[string][]int{}
	var order []string
	for index, value := range edges {
		edge := value.(*jsonv.Object)
		source, _ := edge.Get("from")
		key := textOr(source)
		if _, seen := adjacency[key]; !seen {
			order = append(order, key)
		}
		adjacency[key] = append(adjacency[key], index)
	}
	var found [][]int
	seen := map[string]bool{}
	var walk func(start, node string, pathNodes map[string]bool, pathEdges []int)
	walk = func(start, node string, pathNodes map[string]bool, pathEdges []int) {
		for _, index := range adjacency[node] {
			edge := edges[index].(*jsonv.Object)
			targetValue, _ := edge.Get("to")
			next := textOr(targetValue)
			if next == start {
				key := cycleKey(append(append([]int{}, pathEdges...), index))
				if !seen[key] {
					seen[key] = true
					found = append(found, append(append([]int{}, pathEdges...), index))
				}
				continue
			}
			if !pathNodes[next] {
				pathNodes[next] = true
				walk(start, next, pathNodes, append(append([]int{}, pathEdges...), index))
				delete(pathNodes, next)
			}
		}
	}
	for _, node := range order {
		walk(node, node, map[string]bool{node: true}, nil)
	}
	return found
}

// cycleKey entspricht `tuple(sorted(path_edges + [index]))`.
func cycleKey(indexes []int) string {
	sorted := append([]int{}, indexes...)
	sort.Ints(sorted)
	parts := make([]string, len(sorted))
	for index, value := range sorted {
		parts[index] = strconvItoa(value)
	}
	return strings.Join(parts, ",")
}

func strconvItoa(value int) string {
	return formatText(int64(value))
}

// Definitions liefert alle gespeicherten Workflow-Definitionen.
func Definitions(db *store.DB) ([]*jsonv.Object, error) {
	return db.FlowDefinitions()
}

// Get liefert die Workflow-Definition mit dem Namen.
func Get(db *store.DB, name string) (*jsonv.Object, error) {
	cleaned := strings.TrimSpace(textOr(name))
	definition, found, err := db.FlowDefinitionLoad(cleaned)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, failf("Workflow „%s“ gibt es nicht", name)
	}
	return definition, nil
}

// Save prüft, speichert, setzt die Marke und schreibt das Ereignis;
// Lesemodelle baut es nicht neu.
func Save(db *store.DB, definition *jsonv.Object, actor string) (*jsonv.Object, error) {
	cleaned, err := Validate(definition)
	if err != nil {
		return nil, err
	}
	nameValue, _ := cleaned.Get("name")
	name := textOr(nameValue)
	nodesValue, _ := cleaned.Get("nodes")
	edgesValue, _ := cleaned.Get("edges")
	nodeCount := len(arrayOf(nodesValue))
	edgeCount := len(arrayOf(edgesValue))
	err = db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: nowMS(), actor: actor}
		marker, err := maxDoneNumber(db)
		if err != nil {
			return err
		}
		if err := db.FlowDefinitionSave(tx, name, cleaned); err != nil {
			return err
		}
		if err := db.MetaSetTx(tx, doneMarkerKey(name), strconvInt(marker)); err != nil {
			return err
		}
		if err := s.event("flow", "", actor, name, "Workflow gespeichert",
			strconvItoa(nodeCount)+" Knoten, "+strconvItoa(edgeCount)+" Kanten"); err != nil {
			return err
		}
		return s.finishModels()
	})
	if err != nil {
		return nil, err
	}
	return cleaned, nil
}

// AddFile liest eine Workflow-Datei und speichert sie.
func AddFile(db *store.DB, path, actor string) (*jsonv.Object, error) {
	definition, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return Save(db, definition, actor)
}

// Edit lädt eine Workflow-Datei unter dem vorhandenen Namen.
func Edit(db *store.DB, name, path, actor string) (*jsonv.Object, error) {
	value := strings.TrimSpace(textOr(name))
	if _, found, err := db.FlowDefinitionLoad(value); err != nil {
		return nil, err
	} else if !found {
		return nil, failf("Workflow „%s“ gibt es nicht", value)
	}
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	data.Set("name", value)
	return Save(db, data, actor)
}

// Remove löscht die Workflow-Definition und setzt die Marke.
func Remove(db *store.DB, name, actor string) error {
	value := strings.TrimSpace(textOr(name))
	return db.Locked(func(tx *store.Tx) error {
		s := &session{db: db, tx: tx, now: nowMS(), actor: actor}
		deleted, err := db.FlowDefinitionDelete(tx, value)
		if err != nil {
			return err
		}
		if !deleted {
			return failf("Workflow „%s“ gibt es nicht", value)
		}
		if err := s.event("flow", "", actor, value, "Workflow entfernt", ""); err != nil {
			return err
		}
		marker, err := maxDoneNumber(db)
		if err != nil {
			return err
		}
		if err := db.MetaSetTx(tx, doneMarkerKey(value), strconvInt(marker)); err != nil {
			return err
		}
		return s.finishModels()
	})
}

// maxDoneNumber liefert die höchste Nummer erledigter Tickets.
func maxDoneNumber(db *store.DB) (int64, error) {
	tickets, err := db.AllTicketData()
	if err != nil {
		return 0, err
	}
	var maximum int64
	for _, row := range tickets {
		object, err := ticketObject(row)
		if err != nil {
			return 0, err
		}
		status, _ := object.Get("status")
		if textOr(status) != "done" {
			continue
		}
		id, _ := object.Get("id")
		number := ticketNumber(textOr(id))
		if number > maximum {
			maximum = number
		}
	}
	return maximum, nil
}

// doneMarkerKey liefert den Metaschlüssel für die Done-Marke.
func doneMarkerKey(name string) string { return "flow_done:" + name }

// issueMarkerKey liefert den Metaschlüssel für die Issue-Marke.
func issueMarkerKey(name string) string { return "flow_issue:" + name }

// redMarkerKey liefert den Metaschlüssel für die Main-Red-Marke.
func redMarkerKey(name string) string { return "flow_main_red:" + name }

func strconvInt(value int64) string { return formatText(value) }
