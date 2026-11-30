package acceptance_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

const previewSkipReason = "Vorschau braucht ps/lsof und Unix-Prozessgruppen (killpg, setsid)"

// previewRoot liefert den Vorschauordner eines Tickets.
func previewRoot(c *acc.Case, tid string) string {
	return filepath.Join(c.Tmp, "preview", tid)
}

// previewJSON liest ein JSON-Objekt aus einer Datei.
func previewJSON(c *acc.Case, path string) map[string]any {
	c.T.Helper()
	value, ok := acc.DecodeAny(c, c.ReadFile(path)).(map[string]any)
	if !ok {
		c.T.Fatalf("%s enthält kein JSON-Objekt", path)
	}
	return value
}

// previewTicket legt Repo, Worktree-Daten und Roster für eine Vorschau an.
func previewTicket(t *testing.T, c *acc.Case) (repo, tid, worktree string) {
	t.Helper()
	root := filepath.Join(c.Tmp, "preview")
	c.SetEnv("HEDDLE_PREVIEW_ROOT", root)
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	c.WriteFile(filepath.Join(worktree, "mods", "demo", "main.js"), "export default {}\n")
	c.WriteFile(filepath.Join(worktree, "mods", "demo", "mod.json"), "{}\n")
	c.WriteFile(filepath.Join(worktree, "settings.json"), `{"a": 1}`+"\n")
	c.WriteFile(filepath.Join(worktree, "keys.json"), `{"k": "v"}`+"\n")
	c.WriteFile(filepath.Join(worktree, "layouts", "fabric.json"), `{"l": 1}`+"\n")
	home := filepath.Join(previewRoot(c, tid), "home")
	c.OwnRepo(home)
	c.WriteFile(filepath.Join(worktree, "fabric", "roster.json"), c.ReadFile(c.RosterPath))
	t.Cleanup(func() { _ = c.Run("preview", "stop", tid) })
	return repo, tid, worktree
}

// previewStart startet die Vorschau mit dem schlafenden herdr-Stub.
func previewStart(c *acc.Case, tid string, extra ...string) acc.Result {
	args := append([]string{"preview", "start", tid}, extra...)
	return c.OKEnv(map[string]string{"HERDR_APP_SLEEP": "1"}, args...)
}

// previewTickets liest die geseedeten Ticket-Lesemodelle der Vorschau-Ablage.
func previewTickets(t *testing.T, heddleHome string) []map[string]any {
	t.Helper()
	db, err := store.OpenHome(heddleHome)
	if err != nil {
		t.Fatalf("Vorschau-Ablage: %v", err)
	}
	defer db.Close()
	rows, err := db.SQL.Query("SELECT key,value FROM read_models WHERE key LIKE 'ticket:%'")
	if err != nil {
		t.Fatalf("Lesemodelle: %v", err)
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatal(err)
		}
		out = append(out, acc.DecodeText(t, value).(map[string]any))
	}
	return out
}

// previewCallExists meldet, ob eine Aufrufliste exakt einem args-Vektor gleicht.
func previewCallExists(calls [][]string, wanted ...string) bool {
	for _, call := range calls {
		if len(call) != len(wanted) {
			continue
		}
		match := true
		for index := range wanted {
			if call[index] != wanted[index] {
				match = false
			}
		}
		if match {
			return true
		}
	}
	return false
}

// previewProcessRunning prüft, ob ein Prozess noch lebt; Zombies zählen nicht.
func previewProcessRunning(pid int) bool {
	return portProcessAlive(pid)
}

func TestPreview_start_kopiert_worktree_und_seedet_eigene_daten(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip(previewSkipReason)
	}
	c := acc.NewCase(t)
	_, tid, _ := previewTicket(t, c)
	canary := filepath.Join(c.FakeHome, ".config", "herdr-app", "settings.json")
	c.WriteFile(canary, `{"canary": true}`+"\n")
	canaryBefore := c.ReadFile(canary)
	c.OK("index")
	ticketBefore := c.Ticket(tid)
	indexBefore := c.Index()

	result := previewStart(c, tid)
	c.Contains(result.Stdout, "Vorschau läuft")

	home := filepath.Join(previewRoot(c, tid), "home")
	c.Equal("export default {}\n", c.ReadFile(filepath.Join(home, "mods", "demo", "main.js")))
	c.Equal(`{"a": 1}`+"\n", c.ReadFile(filepath.Join(home, "settings.json")))
	c.Equal(`{"k": "v"}`+"\n", c.ReadFile(filepath.Join(home, "keys.json")))
	c.Equal(`{"l": 1}`+"\n", c.ReadFile(filepath.Join(home, "layouts", "fabric.json")))

	heddleHome := filepath.Join(home, "data", "fabric")
	c.True(acc.Exists(heddleHome), "Ablageordner fehlt")
	c.True(acc.Exists(filepath.Join(heddleHome, "heddle.db")), "heddle.db fehlt")
	seeded := previewTickets(t, heddleHome)
	c.True(len(seeded) > 0, "keine Tickets geseedet")
	c.Contains(acc.Str(seeded[0], "title"), "Vorschau")

	c.Equal(canaryBefore, c.ReadFile(canary))
	c.Equal(ticketBefore, c.Ticket(tid))
	c.Equal(indexBefore, c.Index())
	c.True(previewCallExists(c.HerdrCalls(""), "status"), "herdr status fehlt")
}

func TestPreview_shot_haengt_png_ans_ticket(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip(previewSkipReason)
	}
	c := acc.NewCase(t)
	_, tid, _ := previewTicket(t, c)
	previewStart(c, tid)
	result := c.OK("preview", "shot", tid)
	png := previewFirstLine(result.Stdout)
	c.True(filepath.IsAbs(png), "PNG-Pfad ist relativ: %s", png)
	c.True(acc.Exists(png), "PNG fehlt: %s", png)
	c.Equal("\x89PNG\r\n\x1a\nstub", c.ReadFile(png))

	ticket := c.Ticket(tid)
	attachments := acc.Objs(ticket, "attachments")
	c.True(len(attachments) > 0, "Anhänge fehlen")
	found := false
	for _, item := range attachments {
		if strings.HasSuffix(acc.Str(item, "path"), ".png") {
			found = true
		}
	}
	c.True(found, "PNG-Anhang fehlt: %v", attachments)
	c.Contains(acc.Str(ticket, "body"), "![")
	c.Contains(result.Stdout, filepath.Join(c.Home, "cache", "attachments"))
}

func TestPreview_stop_beendet_prozess_und_raeumt_auf(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip(previewSkipReason)
	}
	c := acc.NewCase(t)
	_, tid, _ := previewTicket(t, c)
	previewStart(c, tid)
	root := previewRoot(c, tid)
	state := previewJSON(c, filepath.Join(root, "preview.json"))
	pid := acc.Int(state, "pid")

	result := c.OK("preview", "stop", tid)
	c.Contains(result.Stdout, "Vorschau beendet")
	c.False(acc.Exists(root), "Vorschauordner blieb liegen")
	c.False(previewProcessRunning(pid), "Prozess %d läuft noch", pid)
	c.True(previewCallExists(c.HCCalls("server"), "server", "stop"), "server stop fehlt")
}

func TestPreview_start_seedet_repos_und_kontextseite(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip(previewSkipReason)
	}
	c := acc.NewCase(t)
	_, tid, _ := previewTicket(t, c)
	shared := filepath.Join(previewRoot(c, tid), "home", "shared.json")
	previewStart(c, tid, "--page", "repos")
	seeded := previewJSON(c, shared)
	c.Equal("repos", acc.Str(seeded, "fabric.route", "page"))
	c.True(acc.Get(seeded, "fabric.contextPreview") == nil, "contextPreview gesetzt")

	c.OK("preview", "stop", tid)
	previewStart(c, tid, "--page", "context")
	seeded = previewJSON(c, shared)
	c.Equal("ticket", acc.Str(seeded, "fabric.route", "page"))
	preview := acc.Obj(seeded, "fabric.contextPreview")
	c.Equal("ticket", acc.Str(preview, "kind"))
	c.Equal("T-1", acc.Str(preview, "ref"))
	c.True(acc.Int(preview, "at") > 0, "at fehlt")
}

func TestPreview_page_knowledge_seedet_wissensordner_im_demorepo(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip(previewSkipReason)
	}
	c := acc.NewCase(t)
	_, tid, _ := previewTicket(t, c)
	home := filepath.Join(previewRoot(c, tid), "home")
	previewStart(c, tid, "--page", "knowledge")
	seeded := previewJSON(c, filepath.Join(home, "shared.json"))
	c.Equal("repos", acc.Str(seeded, "fabric.route", "page"))
	c.Equal("wissen", acc.Str(seeded, "fabric.repoTab"))

	heddleHome := filepath.Join(home, "data", "fabric")
	var demo map[string]any
	for _, row := range previewTickets(t, heddleHome) {
		if strings.Contains(acc.Str(row, "title"), "Vorschau") {
			demo = row
		}
	}
	c.True(demo != nil, "Demo-Ticket fehlt")
	c.Equal(realPath(t, home), realPath(t, acc.Str(demo, "repo")))
	folder := filepath.Join(home, ".fabric", "knowledge")
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("Wissensordner: %v", err)
	}
	files := []string{}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			files = append(files, entry.Name())
		}
	}
	c.True(len(files) >= 2, "zu wenige Wissensdateien: %v", files)
}

// JSON-Hilfen, die sonst nur der Harness bietet.
func previewFirstLine(text string) string {
	for index := range len(text) {
		if text[index] == '\n' {
			return text[:index]
		}
	}
	return text
}
