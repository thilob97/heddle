package acceptance_test

import (
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

func TestAutopilot_start_twice_aborts_with_message(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetLive(map[string]string{"autopilot": "t9"})
	repo := c.DefaultRepo()
	result := c.RunIn(repo, "autopilot", "start", "--until", "08:00")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Autopilot läuft schon")
	c.Equal("", c.Meta("autopilot"))
}

func TestAutopilot_resume_keeps_stopped_state_and_reports_nothing_paused(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	state := `{"state":"stopped","reason":"gestoppt","end":"2026-01-01T08:00","updated_at":1700000000000,"paused_since":"","last_action":"","log":"db","pid":1}`
	c.SetMeta("autopilot", state)
	c.SetMeta("autopilot_pause", "rot")
	before := c.Meta("autopilot")
	result := c.OK("autopilot", "resume")
	c.Contains(result.Stdout, "nichts pausiert")
	c.Equal(before, c.Meta("autopilot"))
	c.Equal("stopped", acc.Str(acc.DecodeAny(c, c.Meta("autopilot")), "state"))
	c.Equal("", c.Meta("autopilot_pause"))
}

func TestAutopilot_status_json_is_exactly_the_file(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	state := `{"state":"running","reason":"","end":"2026-01-01T08:00","updated_at":1700000000000,"paused_since":"","last_action":"","log":"db","pid":1}`
	c.SetMeta("autopilot", state)
	payload := acc.DecodeAny(c, c.OK("autopilot", "status", "--json").Stdout)
	c.Equal(acc.DecodeAny(c, c.Meta("autopilot")), payload)
}

func TestAutopilot_status_text_reports_live_terminal(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	c.SetMeta("autopilot", `{"state":"paused","reason":"rot","end":"2026-01-01T08:00"}`)
	c.SetLive(map[string]string{"autopilot": "t9"})
	result := c.OK("autopilot", "status")
	c.Contains(result.Stdout, "paused")
	c.Contains(result.Stdout, "rot")
	c.Contains(result.Stdout, "läuft")
}

func TestAutopilot_accept_resumes_after_branch_delete_failure(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReviewTicket("Kurzer Titel")
	branch := acc.Str(c.Ticket(tid), "branch")

	c.SetupGh()
	c.InstallGitShim()
	bare := c.SetupOrigin(repo, true)
	env := c.GhEnv(bare, branch, nil)

	firstEnv := map[string]string{}
	for key, value := range env {
		firstEnv[key] = value
	}
	firstEnv["GIT_FAIL_BRANCH_DELETE"] = "1"
	first := c.FailEnv(firstEnv, "accept", tid)
	c.NotEqual(0, first.Code)
	ticket := c.Ticket(tid)
	c.Equal("review", acc.Str(ticket, "status"))
	steps := c.AcceptSteps(tid)
	if _, ok := steps["pr_merged"]; !ok {
		t.Fatalf("pr_merged fehlt in %v", steps)
	}
	c.False(acc.Exists(worktree), "Worktree existiert noch")

	second := c.OKEnv(env, "accept", tid)
	c.Contains(second.Stdout, "angenommen")
	ticket = c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	if _, ok := c.AcceptSteps(tid)["done"]; !ok {
		t.Fatalf("done fehlt in %v", c.AcceptSteps(tid))
	}
	merges := 0
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && call[1] == "merge" {
			merges++
		}
	}
	c.Equal(1, merges)
}
