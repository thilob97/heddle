package acceptance_test

import (
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

func pipeRuns(t *testing.T, c *acceptance.Case, ticket string) []map[string]any {
	t.Helper()
	args := []string{"runs", "--json"}
	if ticket != "" {
		args = append(args, "--ticket", ticket)
	}
	return acceptance.DecodeJSON[[]map[string]any](c, c.OK(args...))
}

func pipeRunLoad(t *testing.T, c *acceptance.Case, runID int) map[string]any {
	t.Helper()
	data := acceptance.DecodeJSON[map[string]any](c, c.OK("run", "show", itoa(runID), "--json"))
	return acceptance.Obj(data, "run")
}

func pipeRunFixture(t *testing.T, c *acceptance.Case) (string, string, string, int) {
	t.Helper()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	rows := pipeRuns(t, c, tid)
	if len(rows) != 1 {
		t.Fatalf("Läufe: %d", len(rows))
	}
	return repo, tid, worktree, acceptance.Int(rows[0], "id")
}

func TestPipelineCli_verify_legt_lauf_an_und_nennt_id(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	result := c.OK("verify", tid)
	runs := pipeRuns(t, c, tid)
	c.Equal(1, len(runs))
	c.Equal("verify", acceptance.Str(runs[0], "trigger"))
	c.Equal(tid, acceptance.Str(runs[0], "ticket"))
	c.Equal("pass", acceptance.Str(runs[0], "state"))
	c.Contains(result.Stdout, "Lauf #"+itoa(acceptance.Int(runs[0], "id")))
	c.Equal("pass", acceptance.Str(pipeRunLoad(t, c, acceptance.Int(runs[0], "id")), "state"))
}

func TestPipelineCli_repo_test_legt_lauf_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	c.PassingVerify(repo, true)
	result := c.OK("repo", "test", repo)
	runs := pipeRuns(t, c, "")
	c.Equal(1, len(runs))
	c.Equal("repo-test", acceptance.Str(runs[0], "trigger"))
	c.Equal("pass", acceptance.Str(runs[0], "state"))
	c.Equal(realPath(t, repo), acceptance.Str(runs[0], "repo"))
	c.Contains(result.Stdout, "Lauf #"+itoa(acceptance.Int(runs[0], "id")))
	c.Contains(result.Stdout, "Prüfskript: Exit 0")
}

func TestPipelineCli_runs_listet_und_filtert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	other := c.MakeRepo("other")
	c.PassingVerify(other, true)
	c.OK("repo", "test", other)

	rows := pipeRuns(t, c, "")
	c.Equal(2, len(rows))
	only := pipeRuns(t, c, tid)
	c.Equal([]any{tid}, []any{acceptance.Str(only[0], "ticket")})
	c.Equal(1, len(only))

	text := c.OK("runs").Stdout
	c.Contains(text, "#"+itoa(acceptance.Int(rows[0], "id")))
	c.Contains(text, "verify")
	c.Contains(text, "repo-test")
}

func TestPipelineCli_text_zeigt_schritte_und_getrennte_ausgabe(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, _, _, runID := pipeRunFixture(t, c)
	text := c.OK("run", "show", itoa(runID)).Stdout
	c.Contains(text, "Lauf #"+itoa(runID))
	c.Contains(text, "[1] verify.sh")
	c.Contains(text, "prüfung ok")
	c.Contains(text, "zweite zeile")
}

func TestPipelineCli_json_struktur(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, _, _, runID := pipeRunFixture(t, c)
	data := acceptance.DecodeJSON[map[string]any](c, c.OK("run", "show", "#"+itoa(runID), "--json"))
	c.Equal(2, len(data))
	c.True(storeHasKey(data, "run") && storeHasKey(data, "steps"), "Schlüssel: %v", data)
	c.Equal(runID, acceptance.Int(data, "run", "id"))
	stepNames := []any{}
	for _, step := range acceptance.Objs(data, "steps") {
		stepNames = append(stepNames, acceptance.Str(step, "name"))
	}
	c.Equal([]any{"verify.sh"}, stepNames)
}

func TestPipelineCli_step_filtert_exakt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, _, _, runID := pipeRunFixture(t, c)
	data := acceptance.DecodeJSON[map[string]any](c, c.OK(
		"run", "show", itoa(runID), "--step", "verify.sh", "--json"))
	stepNames := []any{}
	for _, step := range acceptance.Objs(data, "steps") {
		stepNames = append(stepNames, acceptance.Str(step, "name"))
	}
	c.Equal([]any{"verify.sh"}, stepNames)
	missing := c.Run("run", "show", itoa(runID), "--step", "gibt-es-nicht")
	c.NotEqual(0, missing.Code)
	c.Contains(missing.Stderr, "verify.sh")
}

func TestPipelineCli_run_show_unbekannter_lauf_scheitert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.Run("run", "show", "9999")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "9999")
}

func TestPipelineCli_rerun_erzeugt_zweiten_lauf(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	first := acceptance.Int(pipeRuns(t, c, tid)[0], "id")
	result := c.OK("run", "rerun", itoa(first))
	runs := pipeRuns(t, c, tid)
	c.Equal(2, len(runs))
	second := 0
	for _, row := range runs {
		if acceptance.Int(row, "id") != first {
			second = acceptance.Int(row, "id")
		}
	}
	c.Contains(result.Stdout, "#"+itoa(first))
	c.Contains(result.Stdout, "#"+itoa(second))
	c.Contains(result.Stdout, "pass")
	c.Equal("pass", acceptance.Str(pipeRunLoad(t, c, second), "state"))
	c.Equal(0, result.Code)
}

func TestPipelineCli_rerun_unbekannter_lauf_scheitert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.Run("run", "rerun", "9999")
	c.NotEqual(0, result.Code)
}
