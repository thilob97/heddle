package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

const claudeBody = "## Ziel\nEtwas.\n\n## Abnahmekriterien\n- [ ] es läuft\n"

var claudeArgv = []any{"claude", "--model", "opus"}

func claudeRoster(c *acceptance.Case, overrides map[string]any) {
	c.T.Helper()
	data := map[string]any{
		"agents": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": claudeArgv},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
				"prompt": "prompts/ada.md", "argv": []any{"true"}},
		},
	}
	for key, value := range overrides {
		data[key] = value
	}
	c.WriteRoster(data)
}

func claudePrepare(t *testing.T, c *acceptance.Case) string {
	t.Helper()
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	tid := c.NewIn("Claude", "", "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--repo", repo, "--body", claudeBody, "--from", "mensch")
	return tid
}

func claudeConfig(t *testing.T, c *acceptance.Case) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal([]byte(c.ReadFile(c.ClaudeJSON)), &data); err != nil {
		t.Fatalf("claude.json: %v", err)
	}
	return data
}

func TestClaude_worktree_wird_vertraut_und_fremde_felder_bleiben(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.ClaudeJSON, `{
  "numStartups": 7,
  "oauthAccount": {"accessToken": "geheim"},
  "projects": {
    "/andere": {"hasTrustDialogAccepted": false, "lastCost": 3}
  }
}`)
	if err := os.Chmod(c.ClaudeJSON, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	claudeRoster(c, nil)
	tid := claudePrepare(t, c)
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Equal("", result.Stderr)
	worktree := realPath(t, acceptance.Str(c.Ticket(tid), "worktree"))
	data := claudeConfig(t, c)
	c.True(acceptance.Bool(data, "projects", worktree, "hasTrustDialogAccepted"),
		"Worktree wurde nicht vertraut: %v", acceptance.Get(data, "projects"))
	c.Equal(7, acceptance.Int(data, "numStartups"))
	c.Equal("geheim", acceptance.Str(data, "oauthAccount", "accessToken"))
	c.Equal(false, acceptance.Bool(data, "projects", "/andere", "hasTrustDialogAccepted"))
	c.Equal(3, acceptance.Int(data, "projects", "/andere", "lastCost"))
	c.AssertMode(c.ClaudeJSON, 0o600)
}

func TestClaude_orchestrator_ordner_wird_vertraut(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.ClaudeJSON, `{"projects": {}}`)
	if err := os.Chmod(c.ClaudeJSON, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	c.WriteRoster(map[string]any{
		"orchestrator": map[string]any{
			"argv":   claudeArgv,
			"prompt": "prompts/orchestrator.md",
		},
	})
	c.OK("orchestrator", "start")
	folder := realPath(t, filepath.Join(c.FakeHome, ".herdr", "fabric-orchestrator", "herdr-app"))
	c.True(acceptance.Bool(claudeConfig(t, c), "projects", folder, "hasTrustDialogAccepted"),
		"Orchestratorordner wurde nicht vertraut")
}

func TestClaude_kaputtes_json_bleibt_und_warnt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	broken := `{"projects": {`
	c.WriteFile(c.ClaudeJSON, broken)
	if err := os.Chmod(c.ClaudeJSON, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	claudeRoster(c, nil)
	tid := claudePrepare(t, c)
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stderr, "kein gültiges JSON")
	c.Equal(broken, c.ReadFile(c.ClaudeJSON))
	c.AssertMode(c.ClaudeJSON, 0o644)
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestClaude_fehlende_datei_warnt_und_startet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.False(acceptance.Exists(c.ClaudeJSON), "claude.json existiert")
	claudeRoster(c, nil)
	tid := claudePrepare(t, c)
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(result.Stderr, "fehlt")
	c.False(acceptance.Exists(c.ClaudeJSON), "claude.json wurde angelegt")
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestClaude_nicht_claude_agent_fasst_die_datei_nicht_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	broken := `{"projects": {`
	c.WriteFile(c.ClaudeJSON, broken)
	if err := os.Chmod(c.ClaudeJSON, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	tid := claudePrepare(t, c)
	result := c.OK("dispatch", tid, "--from", "mensch")
	c.Equal("", result.Stderr)
	c.Equal(broken, c.ReadFile(c.ClaudeJSON))
	c.AssertMode(c.ClaudeJSON, 0o644)
}
