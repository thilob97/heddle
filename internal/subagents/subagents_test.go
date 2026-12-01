package subagents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/jsonv"
)

// now ist die feste Prüfzeit der Tests (2027-01-15T12:00:00Z).
const now = int64(1800000000000)

// iso formatiert eine Zeit relativ zu now.
func iso(offset time.Duration) string {
	return time.UnixMilli(now).Add(offset).UTC().Format("2006-01-02T15:04:05.000Z")
}

// writeLines schreibt JSON-Zeilen.
func writeLines(t *testing.T, path string, lines ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(data)
		out.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(out.String()), 0o666); err != nil {
		t.Fatal(err)
	}
}

// writeText schreibt eine Textdatei.
func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// touch setzt die Änderungszeit einer Datei.
func touch(t *testing.T, path string, moment time.Time) {
	t.Helper()
	if err := os.Chtimes(path, moment, moment); err != nil {
		t.Fatal(err)
	}
}

// sessionHeader ist der Kopf einer omp-Session.
func sessionHeader(parent string) map[string]any {
	return map[string]any{
		"type": "session", "version": 3, "id": "01a2-test",
		"timestamp": iso(-2 * time.Hour), "cwd": "/tmp/wt", "parentSession": parent,
	}
}

// titleLine ist die erste Zeile einer omp-Session.
func titleLine() map[string]any {
	return map[string]any{"type": "title", "v": 1, "title": "", "updatedAt": iso(-2 * time.Hour)}
}

// exitLine baut den Abschlussvermerk einer omp-Session.
func exitLine(reason, kind string) map[string]any {
	return map[string]any{
		"type": "custom", "customType": "session_exit",
		"data":      map[string]any{"reason": reason, "kind": kind},
		"timestamp": iso(-time.Minute),
	}
}

// findNode sucht einen Knoten im Baum.
func findNode(nodes []*Node, id string) *Node {
	for _, node := range nodes {
		if node.ID == id {
			return node
		}
		if found := findNode(node.Children, id); found != nil {
			return found
		}
	}
	return nil
}

func TestReadOmpTree_laufend_erledigt_fehlgeschlagen_unbekannt_und_verschachtelt(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "2026-01-01T10-00-00-000Z_abc.jsonl")
	writeText(t, session, `{"type":"session"}`+"\n")
	dir := strings.TrimSuffix(session, ".jsonl")

	// Laufend: kein .md, frisch geändert.
	writeLines(t, filepath.Join(dir, "Alpha.jsonl"), titleLine(), sessionHeader(session))
	touch(t, filepath.Join(dir, "Alpha.jsonl"), time.UnixMilli(now).Add(-time.Minute))

	// Erledigt: .md mit Zusammenfassung, normaler Abschluss.
	writeLines(t, filepath.Join(dir, "Beta.jsonl"), titleLine(), sessionHeader(session), exitLine("dispose", "normal"))
	writeText(t, filepath.Join(dir, "Beta.md"), "\n  **Fertig** mit Beta.\n\nMehr Text.\n")
	touch(t, filepath.Join(dir, "Beta.md"), time.UnixMilli(now).Add(-10*time.Minute))
	touch(t, filepath.Join(dir, "Beta.jsonl"), time.UnixMilli(now).Add(-20*time.Minute))

	// Fehlgeschlagen: .md, aber Abbruch im letzten Satz.
	writeLines(t, filepath.Join(dir, "Gamma.jsonl"), titleLine(), sessionHeader(session), exitLine("error", "error"))
	writeText(t, filepath.Join(dir, "Gamma.md"), "Abbruch\n")
	touch(t, filepath.Join(dir, "Gamma.md"), time.UnixMilli(now).Add(-30*time.Minute))

	// Unbekannt: kein .md, zwei Stunden alt.
	writeLines(t, filepath.Join(dir, "Old.jsonl"), titleLine(), sessionHeader(session))
	touch(t, filepath.Join(dir, "Old.jsonl"), time.UnixMilli(now).Add(-2*time.Hour))

	// Wiederholung: Name-2 zählt als eigener Subagent.
	writeLines(t, filepath.Join(dir, "Retry-2.jsonl"), titleLine(), sessionHeader(session))
	touch(t, filepath.Join(dir, "Retry-2.jsonl"), time.UnixMilli(now).Add(-3*time.Minute))

	// Kein Session-Kopf: Änderungsprotokoll, kein Subagent.
	writeLines(t, filepath.Join(dir, "changes.jsonl"), map[string]any{"type": "change"})

	// Verschachtelt: Delta mit Kind One.
	writeLines(t, filepath.Join(dir, "Delta.jsonl"), titleLine(), sessionHeader(session), exitLine("dispose", "normal"))
	writeText(t, filepath.Join(dir, "Delta.md"), "Delta fertig\n")
	writeLines(t, filepath.Join(dir, "Delta", "Delta.One.jsonl"), titleLine(), sessionHeader(session), exitLine("dispose", "normal"))
	writeText(t, filepath.Join(dir, "Delta", "Delta.One.md"), "One fertig\n")
	for _, path := range []string{
		filepath.Join(dir, "Delta.jsonl"), filepath.Join(dir, "Delta.md"),
		filepath.Join(dir, "Delta", "Delta.One.jsonl"), filepath.Join(dir, "Delta", "Delta.One.md"),
	} {
		touch(t, path, time.UnixMilli(now).Add(-40*time.Minute))
	}

	// Kind ohne eigenen Elternstrang hängt am Wurzelknoten.
	writeLines(t, filepath.Join(dir, "Eps", "Eps.Child.jsonl"), titleLine(), sessionHeader(session))
	touch(t, filepath.Join(dir, "Eps", "Eps.Child.jsonl"), time.UnixMilli(now).Add(-4*time.Minute))

	// local/ und blobs/ bleiben außen vor.
	writeLines(t, filepath.Join(dir, "local", "Hidden.jsonl"), titleLine(), sessionHeader(session))
	writeLines(t, filepath.Join(dir, "blobs", "Blobby.jsonl"), titleLine(), sessionHeader(session))

	nodes := readOmpTree(session, now)
	if findNode(nodes, "changes") != nil || findNode(nodes, "Hidden") != nil || findNode(nodes, "Blobby") != nil {
		t.Fatalf("unerwünschte Knoten: %+v", nodes)
	}

	alpha := findNode(nodes, "Alpha")
	if alpha == nil || alpha.Status != StatusRunning {
		t.Fatalf("Alpha: %+v", alpha)
	}
	beta := findNode(nodes, "Beta")
	if beta == nil || beta.Status != StatusDone {
		t.Fatalf("Beta: %+v", beta)
	}
	if beta.Summary == nil || *beta.Summary != "**Fertig** mit Beta." {
		t.Fatalf("Beta-Zusammenfassung: %v", beta.Summary)
	}
	if beta.EndedAt == nil {
		t.Fatal("Beta ohne ended_at")
	}
	gamma := findNode(nodes, "Gamma")
	if gamma == nil || gamma.Status != StatusFailed {
		t.Fatalf("Gamma: %+v", gamma)
	}
	old := findNode(nodes, "Old")
	if old == nil || old.Status != StatusUnknown || old.EndedAt != nil {
		t.Fatalf("Old: %+v", old)
	}
	if retry := findNode(nodes, "Retry-2"); retry == nil || retry.Status != StatusRunning {
		t.Fatalf("Retry-2: %+v", retry)
	}
	delta := findNode(nodes, "Delta")
	if delta == nil || len(delta.Children) != 1 {
		t.Fatalf("Delta: %+v", delta)
	}
	one := findNode(nodes, "Delta/One")
	if one == nil || one.Name != "One" || one.Status != StatusDone {
		t.Fatalf("Delta/One: %+v", one)
	}
	child := findNode(nodes, "Eps/Child")
	if child == nil || len(child.Children) != 0 {
		t.Fatalf("Eps/Child: %+v", child)
	}

	// Laufende zuerst, dann die neuesten.
	for position := 1; position < len(nodes); position++ {
		left, right := nodes[position-1], nodes[position]
		if left.Status != StatusRunning && right.Status == StatusRunning {
			t.Fatalf("laufend nicht zuerst: %s vor %s", left.Name, right.Name)
		}
		if left.Status == right.Status && left.UpdatedAt < right.UpdatedAt {
			t.Fatalf("Reihenfolge nicht neueste zuerst: %s vor %s", left.Name, right.Name)
		}
	}
}

func TestReadOmpTree_verwirft_erledigte_aelter_als_24_stunden(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "s.jsonl")
	writeText(t, session, `{"type":"session"}`+"\n")
	dir := strings.TrimSuffix(session, ".jsonl")
	writeLines(t, filepath.Join(dir, "Ancient.jsonl"), titleLine(), sessionHeader(session), exitLine("dispose", "normal"))
	writeText(t, filepath.Join(dir, "Ancient.md"), "Alt\n")
	touch(t, filepath.Join(dir, "Ancient.md"), time.UnixMilli(now).Add(-25*time.Hour))
	nodes := readOmpTree(session, now)
	if len(nodes) != 0 {
		t.Fatalf("alter Knoten blieb: %+v", nodes[0])
	}
}

func TestReadOmpTree_begrenzt_auf_50_knoten(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "s.jsonl")
	writeText(t, session, `{"type":"session"}`+"\n")
	dir := strings.TrimSuffix(session, ".jsonl")
	for index := 0; index < 60; index++ {
		path := filepath.Join(dir, "A"+string(rune('A'+index%26))+string(rune('A'+index/26))+".jsonl")
		writeLines(t, path, titleLine(), sessionHeader(session))
		touch(t, path, time.UnixMilli(now).Add(-time.Duration(index)*time.Minute))
	}
	count := 0
	var walk func([]*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			count++
			walk(node.Children)
		}
	}
	walk(readOmpTree(session, now))
	if count != MaxNodes {
		t.Fatalf("Knoten: %d, erwartet %d", count, MaxNodes)
	}
}

func TestReadClaudeTree_dateien_und_sidechains(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "sess.jsonl")
	writeText(t, session, `{"type":"user"}`+"\n")
	sub := filepath.Join(root, "sess", "subagents")

	writeLines(t, filepath.Join(sub, "agent-ok.jsonl"),
		map[string]any{"type": "user", "timestamp": iso(-time.Hour)},
		map[string]any{"type": "result", "subtype": "success", "timestamp": iso(-time.Minute), "result": "Suche fertig\nzweite Zeile"},
	)
	writeLines(t, filepath.Join(sub, "agent-bad.jsonl"),
		map[string]any{"type": "user", "timestamp": iso(-time.Hour)},
		map[string]any{"type": "result", "subtype": "error", "is_error": true, "timestamp": iso(-2 * time.Minute), "result": "kaputt"},
	)
	writeLines(t, filepath.Join(sub, "agent-run.jsonl"),
		map[string]any{"type": "user", "timestamp": iso(-5 * time.Minute)},
		map[string]any{"type": "assistant", "message": map[string]any{"content": "arbeitet"}},
	)
	touch(t, filepath.Join(sub, "agent-run.jsonl"), time.UnixMilli(now).Add(-time.Minute))
	writeLines(t, filepath.Join(sub, "agent-unknown.jsonl"),
		map[string]any{"type": "user", "timestamp": iso(-3 * time.Hour)},
	)
	touch(t, filepath.Join(sub, "agent-unknown.jsonl"), time.UnixMilli(now).Add(-2*time.Hour))

	nodes := readClaudeTree(session, now)
	if len(nodes) != 4 {
		t.Fatalf("Knoten: %d: %+v", len(nodes), nodes)
	}
	ok := findNode(nodes, "subagents/agent-ok")
	if ok == nil || ok.Status != StatusDone || ok.Summary == nil || *ok.Summary != "Suche fertig" {
		t.Fatalf("agent-ok: %+v", ok)
	}
	bad := findNode(nodes, "subagents/agent-bad")
	if bad == nil || bad.Status != StatusFailed {
		t.Fatalf("agent-bad: %+v", bad)
	}
	run := findNode(nodes, "subagents/agent-run")
	if run == nil || run.Status != StatusRunning {
		t.Fatalf("agent-run: %+v", run)
	}
	unknown := findNode(nodes, "subagents/agent-unknown")
	if unknown == nil || unknown.Status != StatusUnknown {
		t.Fatalf("agent-unknown: %+v", unknown)
	}

	// Ohne Unterordner zählen isSidechain-Zeilen des Hauptstrangs.
	writeText(t, session, "")
	side := filepath.Join(root, "side.jsonl")
	writeLines(t, side,
		map[string]any{"type": "user", "message": map[string]any{"content": "Hauptstrang"}},
		map[string]any{"type": "user", "isSidechain": true, "agentId": "a1", "timestamp": iso(-time.Hour), "message": map[string]any{"content": "los"}},
		map[string]any{"type": "assistant", "isSidechain": true, "agentId": "a1", "timestamp": iso(-30 * time.Minute), "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "Teil eins\nTeil zwei"}}}},
		map[string]any{"type": "result", "isSidechain": true, "agentId": "a1", "subtype": "success", "timestamp": iso(-20 * time.Minute), "result": "Fertig"},
		map[string]any{"type": "user", "isSidechain": true, "agentId": "a2", "timestamp": iso(-time.Minute), "message": map[string]any{"content": "läuft"}},
	)
	touch(t, side, time.UnixMilli(now).Add(-30*time.Second))
	sideNodes := readClaudeTree(side, now)
	if len(sideNodes) != 2 {
		t.Fatalf("Sidechain-Knoten: %d: %+v", len(sideNodes), sideNodes)
	}
	first := findNode(sideNodes, "sidechain/a2")
	if first == nil || first.Status != StatusRunning {
		t.Fatalf("a2: %+v", first)
	}
	second := findNode(sideNodes, "sidechain/a1")
	if second == nil || second.Status != StatusDone || second.Summary == nil || *second.Summary != "Fertig" {
		t.Fatalf("a1: %+v", second)
	}
}

func TestSummaryText_kuerzt_auf_120_zeichen(t *testing.T) {
	long := strings.Repeat("x", 200)
	summary := summaryText(long)
	if summary == nil {
		t.Fatal("keine Zusammenfassung")
	}
	if got := len([]rune(*summary)); got != SummaryLimit {
		t.Fatalf("Länge: %d", got)
	}
	if !strings.HasSuffix(*summary, "…") {
		t.Fatalf("Ende: %q", *summary)
	}
	if summaryText("  \n ") != nil {
		t.Fatal("leere Zusammenfassung")
	}
}

func TestTailHasError_erkennt_abbrueche(t *testing.T) {
	parse := func(text string) []*jsonv.Object {
		t.Helper()
		value, err := jsonv.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return []*jsonv.Object{value.(*jsonv.Object)}
	}
	cases := []struct {
		text string
		want bool
	}{
		{`{"type":"custom","customType":"session_exit","data":{"reason":"dispose","kind":"normal"}}`, false},
		{`{"type":"custom","customType":"session_exit","data":{"reason":"error","kind":"error"}}`, true},
		{`{"type":"custom","customType":"session_exit","data":{"reason":"sigterm","kind":"signal"}}`, true},
		{`{"type":"error","message":"kaputt"}`, true},
		{`{"type":"message"}`, false},
	}
	for _, item := range cases {
		if got := tailHasError(parse(item.text)); got != item.want {
			t.Fatalf("%s: %v", item.text, got)
		}
	}
}
