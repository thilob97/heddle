package acceptance_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// vqTicket legt in einem Repo ein verteiltes Ticket mit Prüfschritt an.
func vqTicket(t *testing.T, c *acc.Case, repo, title string, seconds int) (tid, worktree string) {
	t.Helper()
	tid = c.NewIn(title, repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n", "--from", "mensch")
	c.OK("dispatch", tid, "--from", "mensch")
	worktree = acc.Str(c.Ticket(tid), "worktree")
	if worktree == "" {
		t.Fatalf("Ticket %s hat keinen Worktree", tid)
	}
	steps := `{"steps": [{"name": "langsam", "run": "sleep ` + itoa(seconds) + `"}]}`
	c.WriteFile(filepath.Join(worktree, ".fabric", "pipeline.json"), steps)
	return tid, worktree
}

// vqRuns liest die Läufe eines Tickets über die CLI.
func vqRuns(c *acc.Case, tid string) []map[string]any {
	c.T.Helper()
	return acc.DecodeJSON[[]map[string]any](c, c.OK("runs", "--ticket", tid, "--json"))
}

// vqState liefert den Zustand des letzten Laufs oder "".
func vqState(c *acc.Case, tid string) string {
	c.T.Helper()
	rows := vqRuns(c, tid)
	if len(rows) == 0 {
		return ""
	}
	return acc.Str(rows[len(rows)-1], "state")
}

// vqWaitFor wartet auf einen Zustand des letzten Laufs.
func vqWaitFor(c *acc.Case, tid, state string, timeout time.Duration) bool {
	return c.WaitFor(func() bool { return vqState(c, tid) == state }, timeout)
}

func TestVerifyQueue_wartender_lauf_ist_queued_und_in_fab_runs(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Orakel-Läufer nutzt setsid/killpg (Unix-Prozessgruppen)")
	}
	c := acc.NewCase(t)
	c.WriteRoster(map[string]any{"max_verify": 1})
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	slowTid, _ := vqTicket(t, c, repo, "Langsam", 3)
	waitTid, _ := vqTicket(t, c, repo, "Wartend", 1)

	slow := c.Start("verify", slowTid)
	defer func() {
		slow.Kill()
		_ = slow.Wait(t)
	}()
	c.True(vqWaitFor(c, slowTid, "running", 30*time.Second), "Lauf startete nicht")

	waiting := c.Start("verify", waitTid)
	defer waiting.Kill()
	c.True(vqWaitFor(c, waitTid, "queued", 30*time.Second), "Lauf wartet nicht")

	data := vqRuns(c, waitTid)
	c.Equal([]string{"queued"}, []string{acc.Str(data[len(data)-1], "state")})
	text := c.OK("runs", "--ticket", waitTid).Stdout
	c.Contains(text, "Warteschlange")
	c.NotContains(text, "queued")

	c.True(c.WaitFor(func() bool {
		return strings.Contains(waiting.Errors(), "Warteschlange")
	}, 30*time.Second), "Läufer meldete die Warteschlange nicht")

	result := waiting.Wait(t)
	c.Equal(0, result.Code)
	c.Contains(result.Stdout, "pass")
	c.Contains(result.Stderr, "Warteschlange")
	c.Equal(1, strings.Count(result.Stderr, "Warteschlange"))
	c.True(acc.Exists(filepath.Join(c.Home, "verify-slots", "slot-0.lock")), "Slot 0 fehlt")
}

func TestVerifyQueue_store_sperre_bleibt_waehrend_des_wartens_frei(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Orakel-Läufer nutzt setsid/killpg (Unix-Prozessgruppen)")
	}
	c := acc.NewCase(t)
	c.WriteRoster(map[string]any{"max_verify": 1})
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	slowTid, _ := vqTicket(t, c, repo, "Langsam", 2)
	waitTid, _ := vqTicket(t, c, repo, "Wartend", 1)

	slow := c.Start("verify", slowTid)
	defer func() {
		slow.Kill()
		_ = slow.Wait(t)
	}()
	c.True(vqWaitFor(c, slowTid, "running", 30*time.Second), "Lauf startete nicht")
	waiting := c.Start("verify", waitTid)
	defer waiting.Kill()
	c.True(vqWaitFor(c, waitTid, "queued", 30*time.Second), "Lauf wartet nicht")

	free := false
	c.True(c.WaitFor(func() bool {
		result := c.RunEnv(map[string]string{"HEDDLE_LOCK_TIMEOUT": "0"}, "list")
		free = result.Code == 0
		return free
	}, 30*time.Second), "Store-Sperre blieb belegt, während der Lauf wartet")
	c.Equal("queued", vqState(c, waitTid))
	c.True(free, "Store-Sperre ist belegt")
}

func TestVerifyQueue_roster_max_verify_einstellbar(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.OK("settings", "set", "max_verify", "3", "--from", "mensch")
	c.Contains(result.Stdout, "max_verify: — → 3")
	payload := acc.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal(3, acc.Int(payload, "max_verify"))

	before := c.ReadFile(c.RosterPath)
	for _, value := range []string{"0", "17", "x"} {
		bad := c.Fail("settings", "set", "max_verify", value, "--from", "mensch")
		c.Contains(bad.Stderr, "max_verify")
		c.Equal(before, c.ReadFile(c.RosterPath))
	}
}
