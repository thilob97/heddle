package acceptance_test

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/tests/acceptance"
)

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

func TestStore_index_ist_atomar_und_lesbar(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Atomar")
	payload := c.Index()
	c.Equal(tid, acceptance.Str(acceptance.Objs(payload, "tickets")[0], "id"))
	c.False(acceptance.Exists(filepath.Join(c.Home, "index.json")), "index.json existiert")
	c.False(acceptance.Exists(filepath.Join(c.Home, "index.json.tmp")), "index.json.tmp existiert")
}
