package acceptance_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/tests/acceptance"
)

func storeDropDB(t *testing.T, c *acceptance.Case) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := filepath.Join(c.Home, "heddle.db"+suffix)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatalf("DB entfernen %s: %v", path, err)
		}
	}
}

func storeNewestLegacyFiles(t *testing.T, c *acceptance.Case) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(c.Home, "legacy"))
	if err != nil {
		t.Fatalf("legacy lesen: %v", err)
	}
	names := []string{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "files-") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("kein legacy/files-* nach der Migration")
	}
	return filepath.Join(c.Home, "legacy", names[len(names)-1])
}

func storeHasKey(data map[string]any, key string) bool {
	_, ok := data[key]
	return ok
}

func TestStore_ids_laufen_auch_parallel_fort(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.DefaultRepo()
	first := c.Start("new", "Parallel", "--repo", repo)
	second := c.Start("new", "Parallel", "--repo", repo)
	results := []string{}
	for _, proc := range []*acceptance.Proc{first, second} {
		result := proc.Wait(t)
		if result.Code != 0 {
			t.Fatalf("new: Exit %d\n%s", result.Code, result.Stderr)
		}
		results = append(results, strings.TrimSpace(result.Stdout))
	}
	sort.Strings(results)
	c.Equal([]string{"T-1", "T-2"}, results)

	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	for _, tid := range []string{"T-1", "T-2"} {
		var value string
		err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", "ticket:"+tid).Scan(&value)
		c.True(err == nil, "Lesemodell für %s fehlt (%v)", tid, err)
	}
	c.Equal("T-3", c.New("Drittes"))
}

func TestStore_unbekannte_felder_bleiben_erhalten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Felder")
	c.PatchTicket(tid, map[string]any{
		"eigen": map[string]any{"x": []any{1, 2}},
		"notiz": "bleibt",
	})
	c.OK("status", tid, "doing", "--from", "mensch")
	c.OK("comment", tid, "--from", "zap", "hallo", "--no-wake")
	fresh := c.Ticket(tid)
	c.Equal(2, len(acceptance.List(fresh, "eigen", "x")))
	c.Equal(1, acceptance.Int(fresh, "eigen", "x", 0))
	c.Equal(2, acceptance.Int(fresh, "eigen", "x", 1))
	c.Equal("bleibt", acceptance.Str(fresh, "notiz"))
	c.Equal("doing", acceptance.Str(fresh, "status"))
	c.Equal(2, len(acceptance.Objs(fresh, "comments")))
}

func TestStore_fehlende_felder_werden_ergaenzt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	storeDropDB(t, c)
	c.WriteFile(filepath.Join(c.Home, "tickets", "T-1.json"),
		"{\"id\": \"T-1\", \"title\": \"Alt\"}")
	result := c.OK("show", "T-1", "--json")
	ticket := acceptance.DecodeAny(c, result.Stdout).(map[string]any)
	for _, field := range []string{
		"id", "title", "status", "body", "repo", "base", "branch", "worktree",
		"assignee", "blocked_by", "waiting", "created_at", "updated_at",
		"created_by", "comments", "sessions", "checks", "verdict",
	} {
		c.True(storeHasKey(ticket, field), "Feld %s fehlt", field)
	}
	c.Equal("draft", acceptance.Str(ticket, "status"))
	c.Equal(0, len(acceptance.List(ticket, "blocked_by")))
	if value, ok := ticket["checks"]; !ok || value != nil {
		t.Fatalf("checks = %#v, erwartet nil", value)
	}
	legacy := storeNewestLegacyFiles(t, c)
	c.True(acceptance.Exists(filepath.Join(legacy, "tickets", "T-1.json")),
		"Ticketdatei fehlt unter %s", legacy)

	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	rows, err := db.SQL.Query("SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		t.Fatalf("Tabellen: %v", err)
	}
	defer rows.Close()
	tables := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("Tabelle: %v", err)
		}
		tables = append(tables, name)
	}
	c.True(contains(tables, "tickets"), "tickets fehlt in %v", tables)
}

func TestStore_index_ist_atomar_und_lesbar(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Atomar")
	payload := c.Index()
	c.Equal(tid, acceptance.Str(acceptance.Objs(payload, "tickets")[0], "id"))
	c.False(acceptance.Exists(filepath.Join(c.Home, "index.json")), "index.json existiert")
	c.False(acceptance.Exists(filepath.Join(c.Home, "index.json.tmp")), "index.json.tmp existiert")
}
