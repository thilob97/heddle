package subagents

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
)

// readOmpTree liest die Subagenten einer omp-Session. Die Datei
// <session>.jsonl ist der Hauptstrang; <session>/ enthält je Subagent eine
// Datei <Name>.jsonl, verschachtelt in <Name>/<Name>.<Kind>.jsonl.
func readOmpTree(sessionPath string, now int64) []*Node {
	root := strings.TrimSuffix(sessionPath, ".jsonl")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	raw := []rawNode{}
	walkOmp(root, root, "", now, &raw)
	return finish(assemble(raw), now)
}

// rawNode merkt sich den Elternpfad für den Zusammenbau.
type rawNode struct {
	node   *Node
	parent string
}

// walkOmp sammelt alle Subagenten-Dateien eines Ordners.
func walkOmp(root, directory, dirRel string, now int64, out *[]rawNode) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	sort.Slice(entries, func(left, right int) bool {
		return entries[left].Name() < entries[right].Name()
	})
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			if name == "local" || name == "blobs" {
				continue
			}
			next := filepath.Join(directory, name)
			nextRel := name
			if dirRel != "" {
				nextRel = filepath.Join(dirRel, name)
			}
			walkOmp(root, next, nextRel, now, out)
			continue
		}
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		base := strings.TrimSuffix(name, ".jsonl")
		short := base
		// In Unterordnern trägt der Dateiname den vollen Pfad mit Punkten
		// (Wave2/Wave2.CommentsCli.jsonl); angezeigt wird der letzte Teil.
		if dirRel != "" {
			if position := strings.LastIndex(base, "."); position >= 0 {
				short = base[position+1:]
			}
		}
		id := short
		if dirRel != "" {
			id = filepath.Join(dirRel, short)
		}
		path := filepath.Join(directory, name)
		if oldFinished(path, now) {
			continue
		}
		if node := buildOmpNode(path, id, short, now); node != nil {
			*out = append(*out, rawNode{node: node, parent: dirRel})
		}
	}
}

// assemble hängt Knoten an den nächsten vorhandenen Elternteil.
func assemble(raw []rawNode) []*Node {
	byID := make(map[string]*Node, len(raw))
	for _, item := range raw {
		byID[item.node.ID] = item.node
	}
	roots := []*Node{}
	for _, item := range raw {
		parent := item.parent
		attached := false
		for parent != "" && parent != "." {
			if target, ok := byID[parent]; ok && target != item.node {
				target.Children = append(target.Children, item.node)
				attached = true
				break
			}
			parent = filepath.Dir(parent)
			if parent == "." {
				parent = ""
			}
		}
		if !attached {
			roots = append(roots, item.node)
		}
	}
	return roots
}

// oldFinished meldet erledigte Subagenten, die ohnehin aus der Ansicht
// fallen (24 Stunden). Der Blick auf die Änderungszeiten spart das Lesen
// hunderter alter Protokolle.
func oldFinished(path string, now int64) bool {
	if now <= 0 {
		return false
	}
	mdPath := strings.TrimSuffix(path, ".jsonl") + ".md"
	info, err := os.Stat(mdPath)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return info.ModTime().UnixMilli() < now-KeepFinishedMS
}

// buildOmpNode liest eine Subagenten-Datei; Dateien ohne Session-Kopf
// (etwa changes.jsonl) fallen weg.
func buildOmpNode(path, id, name string, now int64) *Node {
	head := headObjects(path, 4)
	var session *jsonv.Object
	for _, object := range head {
		if textOf(object, "type") != "session" {
			continue
		}
		if intOf(object, "id") != 0 || textOf(object, "id") != "" || textOf(object, "timestamp") != "" {
			session = object
			break
		}
	}
	if session == nil {
		return nil
	}
	modified, ok := modifiedMillis(path)
	if !ok {
		return nil
	}
	started, found := clock.ISOUTCMillis(textOf(session, "timestamp"))
	if !found {
		started = modified
	}
	node := &Node{
		ID:        filepath.ToSlash(id),
		Name:      name,
		StartedAt: started,
		UpdatedAt: modified,
	}
	mdPath := strings.TrimSuffix(path, ".jsonl") + ".md"
	if mdInfo, err := os.Stat(mdPath); err == nil && mdInfo.Mode().IsRegular() {
		ended := mdInfo.ModTime().UnixMilli()
		if ended > node.UpdatedAt {
			node.UpdatedAt = ended
		}
		node.EndedAt = &ended
		node.Status = StatusDone
		if tailHasError(tailObjects(path, 8*1024)) {
			node.Status = StatusFailed
		}
		node.Summary = markdownSummary(mdPath)
		return node
	}
	if now-modified <= RunningWindowMS {
		node.Status = StatusRunning
	} else {
		node.Status = StatusUnknown
	}
	return node
}

// readClaudeTree liest die Subagenten einer Claude-Session. Zuerst zählen
// <session>/subagents/agent-*.jsonl; sonst werden isSidechain-Zeilen des
// Hauptstrangs gruppiert.
func readClaudeTree(sessionPath string, now int64) []*Node {
	directory := strings.TrimSuffix(sessionPath, ".jsonl")
	subdir := filepath.Join(directory, "subagents")
	entries, err := os.ReadDir(subdir)
	if err == nil {
		nodes := []*Node{}
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") ||
				!strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			path := filepath.Join(subdir, entry.Name())
			if node := buildClaudeNode(path, now); node != nil {
				nodes = append(nodes, node)
			}
		}
		if len(nodes) > 0 {
			return finish(nodes, now)
		}
	}
	return finish(sidechainNodes(sessionPath, now), now)
}

// buildClaudeNode liest eine Claude-Subagentendatei.
func buildClaudeNode(path string, now int64) *Node {
	modified, ok := modifiedMillis(path)
	if !ok {
		return nil
	}
	head := headObjects(path, 6)
	tail := tailObjects(path, 32*1024)
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	name := base
	for _, object := range head {
		for _, key := range []string{"name", "agentName", "agent_name", "slug"} {
			if value := textOf(object, key); value != "" {
				name = value
				break
			}
		}
		if name != base {
			break
		}
	}
	started := firstTimestamp(head)
	if started == 0 {
		started = modified
	}
	node := &Node{
		ID:        "subagents/" + base,
		Name:      name,
		StartedAt: started,
		UpdatedAt: modified,
	}
	status, ended, summary := claudeResult(tail)
	node.Status = status
	if status == StatusDone || status == StatusFailed {
		if ended == 0 {
			ended = modified
		}
		node.EndedAt = &ended
	} else if now-modified <= RunningWindowMS {
		node.Status = StatusRunning
	}
	if summary != "" {
		node.Summary = summaryText(summary)
	} else {
		node.Summary = assistantSummary(tail)
	}
	return node
}

// claudeResult liest das Ergebnis eines Claude-Subagenten aus dem Schwanz.
func claudeResult(objects []*jsonv.Object) (string, int64, string) {
	for position := len(objects) - 1; position >= 0; position-- {
		object := objects[position]
		switch textOf(object, "type") {
		case "result":
			status := StatusDone
			subtype := strings.ToLower(textOf(object, "subtype"))
			if boolOf(object, "is_error") || strings.Contains(subtype, "error") ||
				strings.Contains(subtype, "fail") {
				status = StatusFailed
			}
			ended, _ := clock.ISOUTCMillis(textOf(object, "timestamp"))
			return status, ended, textOf(object, "result")
		case "error":
			ended, _ := clock.ISOUTCMillis(textOf(object, "timestamp"))
			return StatusFailed, ended, ""
		}
	}
	return StatusUnknown, 0, ""
}

// sidechainNodes gruppiert isSidechain-Zeilen des Hauptstrangs nach Agent-ID.
func sidechainNodes(sessionPath string, now int64) []*Node {
	handle, err := os.Open(sessionPath)
	if err != nil {
		return nil
	}
	defer handle.Close()
	type group struct {
		key       string
		name      string
		started   int64
		updated   int64
		status    string
		ended     int64
		assistant string
	}
	groups := map[string]*group{}
	order := []string{}
	scanner := bufio.NewScanner(handle)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !hasSidechain(line) {
			continue
		}
		parsed, err := jsonv.Parse(line)
		if err != nil {
			continue
		}
		object, ok := parsed.(*jsonv.Object)
		if !ok || !boolOf(object, "isSidechain") && !boolOf(object, "is_sidechain") {
			continue
		}
		key := ""
		for _, candidate := range []string{"agentId", "agent_id", "agentID", "taskId", "task_id"} {
			if value := textOf(object, candidate); value != "" {
				key = value
				break
			}
		}
		if key == "" {
			key = "sidechain"
		}
		entry, seen := groups[key]
		if !seen {
			entry = &group{key: key, name: key}
			if key == "sidechain" {
				entry.name = "Task"
			}
			groups[key] = entry
			order = append(order, key)
		}
		stamp, _ := clock.ISOUTCMillis(textOf(object, "timestamp"))
		if entry.started == 0 && stamp != 0 {
			entry.started = stamp
		}
		if stamp > entry.updated {
			entry.updated = stamp
		}
		switch textOf(object, "type") {
		case "result":
			entry.status = StatusDone
			if boolOf(object, "is_error") || strings.Contains(strings.ToLower(textOf(object, "subtype")), "error") {
				entry.status = StatusFailed
			}
			entry.ended = stamp
			if summary := textOf(object, "result"); summary != "" {
				entry.assistant = summary
			}
		case "assistant":
			if text := messageText(objectOf(object, "message")); text != "" {
				entry.assistant = text
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil
	}
	modified, _ := modifiedMillis(sessionPath)
	nodes := make([]*Node, 0, len(groups))
	for _, key := range order {
		entry := groups[key]
		updated := entry.updated
		if updated == 0 {
			updated = modified
		}
		node := &Node{
			ID:        "sidechain/" + entry.key,
			Name:      entry.name,
			StartedAt: entry.started,
			UpdatedAt: updated,
		}
		switch entry.status {
		case StatusDone, StatusFailed:
			node.Status = entry.status
			ended := entry.ended
			if ended == 0 {
				ended = updated
			}
			node.EndedAt = &ended
		default:
			if now-updated <= RunningWindowMS {
				node.Status = StatusRunning
			} else {
				node.Status = StatusUnknown
			}
		}
		if entry.assistant != "" {
			node.Summary = summaryText(entry.assistant)
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// hasSidechain prüft billig, ob eine Zeile überhaupt Sidechain-Merkmale hat.
func hasSidechain(line []byte) bool {
	return bytes.Contains(line, []byte("isSidechain")) ||
		bytes.Contains(line, []byte("is_sidechain"))
}

// finish sortiert, verwirft alte erledigte Knoten und begrenzt die Zahl.
func finish(nodes []*Node, now int64) []*Node {
	nodes = pruneOld(nodes, now)
	sortNodes(nodes)
	budget := MaxNodes
	return capNodes(nodes, &budget)
}

// pruneOld entfernt erledigte Knoten, die älter als 24 Stunden sind.
func pruneOld(nodes []*Node, now int64) []*Node {
	out := nodes[:0]
	cutoff := now - KeepFinishedMS
	for _, node := range nodes {
		if node.Status == StatusDone || node.Status == StatusFailed {
			ended := node.UpdatedAt
			if node.EndedAt != nil {
				ended = *node.EndedAt
			}
			if now > 0 && ended < cutoff {
				continue
			}
		}
		node.Children = pruneOld(node.Children, now)
		out = append(out, node)
	}
	return out
}

// sortNodes ordnet laufende zuerst, dann die neuesten.
func sortNodes(nodes []*Node) {
	for _, node := range nodes {
		sortNodes(node.Children)
	}
	sort.SliceStable(nodes, func(left, right int) bool {
		a, b := nodes[left], nodes[right]
		aRunning := a.Status == StatusRunning
		bRunning := b.Status == StatusRunning
		if aRunning != bRunning {
			return aRunning
		}
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return a.Name < b.Name
	})
}

// capNodes nimmt Knoten in Reihenfolge auf, bis das Budget erschöpft ist.
func capNodes(nodes []*Node, budget *int) []*Node {
	out := make([]*Node, 0, len(nodes))
	for _, node := range nodes {
		if *budget <= 0 {
			break
		}
		*budget--
		node.Children = capNodes(node.Children, budget)
		out = append(out, node)
	}
	return out
}

// tailHasError erkennt einen ausdrücklichen Fehler- oder Abbruchvermerk.
func tailHasError(objects []*jsonv.Object) bool {
	for _, object := range objects {
		kind := textOf(object, "type")
		if kind == "error" || kind == "session_error" {
			return true
		}
		if kind != "custom" || (textOf(object, "customType") != "session_exit" &&
			textOf(object, "custom_type") != "session_exit") {
			continue
		}
		data := objectOf(object, "data")
		if data == nil {
			continue
		}
		if isErrorWord(textOf(data, "reason")) || isErrorWord(textOf(data, "kind")) {
			return true
		}
	}
	return false
}

// isErrorWord erkennt ausdrückliche Abbruchgründe.
func isErrorWord(word string) bool {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "error", "abort", "aborted", "failure", "failed", "crash", "exception",
		"fatal", "signal", "sigterm", "sighup", "killed":
		return true
	}
	return false
}

// markdownSummary liefert die erste nicht leere Zeile des Ergebnisses.
func markdownSummary(path string) *string {
	handle, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer handle.Close()
	reader := bufio.NewReaderSize(handle, 64*1024)
	for {
		line, err := reader.ReadString('\n')
		text := strings.TrimSpace(line)
		if text != "" {
			return summaryText(text)
		}
		if err != nil {
			return nil
		}
	}
}

// summaryText kürzt eine Zusammenfassung auf eine Zeile und 120 Zeichen.
func summaryText(text string) *string {
	text = strings.TrimSpace(text)
	if position := strings.IndexAny(text, "\r\n"); position >= 0 {
		text = strings.TrimSpace(text[:position])
	}
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) > SummaryLimit {
		runes := []rune(text)
		text = strings.TrimSpace(string(runes[:SummaryLimit-1])) + "…"
	}
	return &text
}

// assistantSummary nimmt den letzten Assistententext als Zusammenfassung.
func assistantSummary(objects []*jsonv.Object) *string {
	for position := len(objects) - 1; position >= 0; position-- {
		object := objects[position]
		if textOf(object, "type") != "assistant" {
			continue
		}
		if text := messageText(objectOf(object, "message")); text != "" {
			return summaryText(text)
		}
	}
	return nil
}

// messageText liest den Text einer Claude-Nachricht.
func messageText(message *jsonv.Object) string {
	if message == nil {
		return ""
	}
	value, ok := message.Get("content")
	if !ok {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case jsonv.Array:
		parts := []string{}
		for _, item := range typed {
			block, ok := item.(*jsonv.Object)
			if !ok || textOf(block, "type") != "text" {
				continue
			}
			if text := textOf(block, "text"); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// boolOf liest einen Wahrheitswert.
func boolOf(object *jsonv.Object, key string) bool {
	value, ok := object.Get(key)
	if !ok {
		return false
	}
	flag, ok := value.(bool)
	return ok && flag
}

// ------------------------------------------------------------------ Lesen

// headObjects liest die ersten Zeilen einer Datei als JSON-Objekte. Der
// Kopf (title, session) ist klein; ein festes Fenster genügt.
func headObjects(path string, count int) []*jsonv.Object {
	data, ok := readWindow(path, 0, 16*1024)
	if !ok {
		return nil
	}
	out := []*jsonv.Object{}
	for _, line := range strings.Split(string(data), "\n") {
		if len(out) >= count {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parsed, err := jsonv.Parse([]byte(line))
		if err != nil {
			continue
		}
		if object, ok := parsed.(*jsonv.Object); ok {
			out = append(out, object)
		}
	}
	return out
}

// tailObjects liest die letzten Zeilen aus einem begrenzten Fenster.
func tailObjects(path string, limit int64) []*jsonv.Object {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	size := info.Size()
	offset := int64(0)
	if size > limit {
		offset = size - limit
	}
	data, ok := readWindow(path, offset, size-offset)
	if !ok {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	if offset > 0 && len(lines) > 0 {
		lines = lines[1:] // erste Zeile ist angeschnitten
	}
	out := []*jsonv.Object{}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parsed, err := jsonv.Parse([]byte(line))
		if err != nil {
			continue
		}
		if object, ok := parsed.(*jsonv.Object); ok {
			out = append(out, object)
		}
	}
	return out
}

// readWindow liest ein begrenztes Fenster einer Datei.
func readWindow(path string, offset, size int64) ([]byte, bool) {
	handle, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer handle.Close()
	if offset > 0 {
		if _, err := handle.Seek(offset, 0); err != nil {
			return nil, false
		}
	}
	data := make([]byte, size)
	read, err := handle.Read(data)
	if err != nil && read == 0 {
		return nil, false
	}
	return data[:read], true
}

// firstTimestamp liest den ersten Zeitstempel einer Objektliste.
func firstTimestamp(objects []*jsonv.Object) int64 {
	for _, object := range objects {
		if stamp, ok := clock.ISOUTCMillis(textOf(object, "timestamp")); ok {
			return stamp
		}
	}
	return 0
}

// modifiedMillis liefert die Änderungszeit einer Datei.
func modifiedMillis(path string) (int64, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0, false
	}
	return info.ModTime().UnixMilli(), true
}
