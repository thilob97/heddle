package acceptance_test

import (
	"fmt"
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

func TestAutopilot_start_falls_back_to_first_team_repo(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := realPath(t, c.DefaultRepo())
	result := c.OKIn(c.Tmp, "autopilot", "start", "--until", "done")
	c.Contains(result.Stdout, "Autopilot gestartet in "+repo)
	c.Contains(result.Stdout, "kein Git-Repository")
	c.Contains(result.Stdout, "Repo aus Team herdr-app")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Equal("autopilot", argumentAfter(runs[0], "--name"))
	c.Equal(repo, argumentAfter(runs[0], "--cwd"))
	state := acc.DecodeAny(c, c.Meta("autopilot"))
	c.Equal("running", acc.Str(state, "state"))
	c.Equal(repo, acc.Str(state, "repo"))
	c.Equal("done", acc.Str(state, "until"))
}

func TestAutopilot_start_repo_option(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := realPath(t, c.DefaultRepo())
	result := c.OKIn(c.Tmp, "autopilot", "start", "--repo", repo, "--until", "08:00")
	c.Contains(result.Stdout, "Autopilot gestartet in "+repo+" (bis 08:00)")
	c.NotContains(result.Stdout, "Repo aus Team")
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Equal(repo, argumentAfter(runs[0], "--cwd"))
	state := acc.DecodeAny(c, c.Meta("autopilot"))
	c.Equal(repo, acc.Str(state, "repo"))
	c.Equal("08:00", acc.Str(state, "until"))
}

func TestAutopilot_start_rejects_repo_without_git(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	empty := c.Path("kein-repo")
	c.WriteFile(empty+"/notiz.txt", "kein git\n")
	result := c.RunIn(c.Tmp, "autopilot", "start", "--repo", empty)
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "ist kein Git-Repository")
	c.Contains(result.Stderr, "--repo PFAD")
	c.Equal("", c.Meta("autopilot"))
}

func TestAutopilot_resume_keeps_stopped_state_and_reports_nothing_running(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	state := `{"state":"stopped","reason":"gestoppt","end":"2026-01-01T08:00","updated_at":1700000000000,"paused_since":"","last_action":"","log":"db","pid":1}`
	c.SetMeta("autopilot", state)
	c.SetMeta("autopilot_pause", "rot")
	before := c.Meta("autopilot")
	result := c.OK("autopilot", "resume")
	c.Contains(result.Stdout, "nicht gestartet")
	c.Contains(result.Stdout, "kein Repo im Status")
	c.Equal(before, c.Meta("autopilot"))
	c.Equal("stopped", acc.Str(acc.DecodeAny(c, c.Meta("autopilot")), "state"))
	c.Equal("", c.Meta("autopilot_pause"))
}

func TestAutopilot_resume_starts_missing_loop(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := realPath(t, c.DefaultRepo())
	state := fmt.Sprintf(
		`{"state":"running","reason":"","end":"","until":"done","repo":%q,`+
			`"updated_at":1700000000000,"paused_since":"","last_action":"","log":"db","pid":1}`,
		repo)
	c.SetMeta("autopilot", state)
	result := c.OK("autopilot", "resume")
	c.Contains(result.Stdout, "neu gestartet in "+repo)
	runs := c.HCCalls("run")
	c.Equal(1, len(runs))
	c.Equal(repo, argumentAfter(runs[0], "--cwd"))
	after := acc.DecodeAny(c, c.Meta("autopilot"))
	c.Equal("running", acc.Str(after, "state"))
	c.Equal(repo, acc.Str(after, "repo"))
}

func TestAutopilot_resume_marks_dead_running_state_stopped(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	state := `{"state":"running","reason":"","end":"","updated_at":1700000000000,"paused_since":"","last_action":"","log":"db","pid":1}`
	c.SetMeta("autopilot", state)
	result := c.OK("autopilot", "resume")
	c.Contains(result.Stdout, "nicht gestartet")
	c.Contains(result.Stdout, "kein Repo im Status")
	after := acc.DecodeAny(c, c.Meta("autopilot"))
	c.Equal("stopped", acc.Str(after, "state"))
	c.Contains(acc.Str(after, "reason"), "nicht gestartet")
	// Ohne Repo darf kein Terminal gestartet werden.
	c.Equal(0, len(c.HCCalls("run")))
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
