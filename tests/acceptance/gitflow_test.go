package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

// gitflowReviewTicket entspricht der lokalen review_ticket-Fixture.
func gitflowReviewTicket(c *acc.Case) (string, string, string) {
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.OK("handover", tid, "--from", "zap", "Fertig")
	return repo, tid, worktree
}

func gitflowMergeWorktrees(c *acc.Case, tid string) []string {
	matches, _ := filepath.Glob(filepath.Join(c.TmpDir, "heddle-merge-"+tid+"-*"))
	return matches
}

func gitflowSends(c *acc.Case) [][]string { return c.HCCalls("send") }

func gitflowSendAddresses(c *acc.Case) []string {
	out := []string{}
	for _, row := range gitflowSends(c) {
		if len(row) > 1 {
			out = append(out, row[1])
		}
	}
	return out
}

func gitflowLastEventKind(c *acc.Case) string {
	events := c.Events()
	return events[len(events)-1].Kind
}

func TestGitflow_verify_schreibt_checks_auf_head(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	head := c.GitOut(worktree, "rev-parse", "HEAD")
	result := c.OK("verify", tid)
	c.Contains(result.Stdout, "checks pass")
	c.Contains(result.Stdout, "prüfung ok")
	checks := acc.Obj(c.Ticket(tid), "checks")
	c.Equal("pass", acc.Str(checks, "state"))
	c.Equal(head, acc.Str(checks, "head"))
	c.Contains(acc.Str(checks, "tail"), "prüfung ok")
	c.Contains(acc.Str(checks, "tail"), "zweite zeile")
	c.Equal("verify", gitflowLastEventKind(c))
}

func TestGitflow_verify_ohne_skript(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	result := c.Fail("verify", tid)
	c.Contains(result.Stderr, filepath.Join(worktree, ".fabric", "verify.sh"))
	if value := acc.Get(c.Ticket(tid), "checks"); value != nil {
		t.Fatalf("checks sollten leer sein: %v", value)
	}
}

func TestGitflow_verify_meldet_fehlschlag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.WriteFile(filepath.Join(worktree, ".fabric", "verify.sh"), "#!/bin/sh\necho 'test rot'\nexit 3\n")
	result := c.Run("verify", tid)
	c.Equal(1, result.Code)
	checks := acc.Obj(c.Ticket(tid), "checks")
	c.Equal("fail", acc.Str(checks, "state"))
	c.Contains(acc.Str(checks, "tail"), "test rot")
}

func TestGitflow_verify_schreibt_den_aufrufer_als_akteur(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid, "--from", "ada")
	rows := eventsOfKind(c.Events(), "verify")
	c.Equal("ada", rows[len(rows)-1].Actor)
	c.OK("verify", tid)
	rows = eventsOfKind(c.Events(), "verify")
	c.Equal("zap", rows[len(rows)-1].Actor)
}

func TestGitflow_verdict_pass_weckt_den_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	head := c.GitOut(worktree, "rev-parse", "HEAD")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("verdict", tid, "pass", "--from", "ada", "Alles geprüft")
	ticket := c.Ticket(tid)
	c.Equal("pass", acc.Str(ticket, "verdict", "state"))
	c.Equal(head, acc.Str(ticket, "verdict", "head"))
	sends := gitflowSends(c)
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
	c.Contains(sends[0][2], "Urteil pass auf HEAD "+head[:7])
	c.Contains(sends[0][2], "heddle handover "+tid+" --from zap")
	wakes := c.WakeEvents(tid)
	c.Equal("geweckt", wakes[len(wakes)-1].Text)
}

func TestGitflow_urteil_weckt_nicht_wenn_pruefer_zustaendiger_ist(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.OK("assign", tid, "ada", "--from", "mensch")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("verdict", tid, "fail", "--from", "ada", "doch nicht")
	c.Equal([]string{"t900"}, gitflowSendAddresses(c))
	c.Contains(gitflowSends(c)[0][2], "heddle lesson propose")
	wakes := c.WakeSince(mark, tid)
	c.Equal(1, len(wakes))
	c.Equal("orchestrator", wakes[0].Target)
	c.True(wakes[len(wakes)-1].Text == "gestartet" || wakes[len(wakes)-1].Text == "geweckt",
		"Wecktext: %q", wakes[len(wakes)-1].Text)
}

func TestGitflow_verdict_fail_weckt_den_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	head := c.GitOut(worktree, "rev-parse", "HEAD")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("verdict", tid, "fail", "--from", "ada", "Bitte Tests ergänzen")
	ticket := c.Ticket(tid)
	c.Equal("fail", acc.Str(ticket, "verdict", "state"))
	c.Equal("ada", acc.Str(ticket, "verdict", "by"))
	c.Equal(head, acc.Str(ticket, "verdict", "head"))
	c.Equal("doing", acc.Str(ticket, "status"))
	comments := acc.Objs(ticket, "comments")
	c.Equal("ada", acc.Str(comments[len(comments)-1], "author"))
	c.Contains(acc.Str(comments[len(comments)-1], "text"), "Bitte Tests ergänzen")
	sends := gitflowSends(c)
	c.Equal([]string{"t7", "t900"}, gitflowSendAddresses(c))
	c.Contains(sends[0][2], "Urteil fail")
	c.Contains(sends[1][2], "heddle lesson propose")
	wakes := c.WakeEvents(tid)
	c.Equal("orchestrator", wakes[len(wakes)-1].Target)
	c.True(wakes[len(wakes)-1].Text == "gestartet" || wakes[len(wakes)-1].Text == "geweckt",
		"Wecktext: %q", wakes[len(wakes)-1].Text)
}

func TestGitflow_verdict_fail_raeumt_mensch_aus_waiting(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := gitflowReviewTicket(c)
	c.True(contains(acc.Strs(c.Ticket(tid), "waiting"), "mensch"), "mensch fehlt in waiting")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("verdict", tid, "fail", "--from", "ada", "Doku fehlt.")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	rows := acc.Objs(acc.DecodeAny(c, c.OK("inbox", "--json").Stdout))
	for _, row := range rows {
		if acc.Str(row, "ticket") == tid {
			t.Fatalf("unerwarteter Inbox-Eintrag: %v", row)
		}
	}
	sends := gitflowSends(c)
	c.Equal([]string{"t7", "t900"}, gitflowSendAddresses(c))
	c.Equal("t7", sends[0][1])
}

func TestGitflow_handover_gate_zaehlt_nur_aktuellen_head(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.CommitIn(worktree, "nachher.txt", "inhalt\n")
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "Checks gelten für HEAD")
	c.Equal("doing", acc.Str(c.Ticket(tid), "status"))
	c.OK("verify", tid)
	result = c.OK("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stdout, "review")
	ticket := c.Ticket(tid)
	c.Equal("review", acc.Str(ticket, "status"))
	c.True(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch fehlt in waiting")
	comments := acc.Objs(ticket, "comments")
	c.Equal("zap", acc.Str(comments[len(comments)-1], "author"))
	c.Equal("handover", gitflowLastEventKind(c))
}

func TestGitflow_handover_gate_zaehlt_urteil_nicht_bei_neuem_head(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.CommitIn(worktree, "nachher.txt", "inhalt\n")
	c.OK("verify", tid)
	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "Urteil gilt für HEAD")
	c.NotContains(result.Stderr, "Checks")
	c.Equal("doing", acc.Str(c.Ticket(tid), "status"))
}

func TestGitflow_handover_ohne_urteil(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "kein Urteil")
}

func TestGitflow_handover_mit_rotem_urteil(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "fail", "--from", "ada", "nicht gut")
	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "Urteil steht auf fail")
}

// gitflowLaneTicket legt ein verteiltes Ticket samt Prüfskript in einer
// eigenen Fixture an; T76_GATE hält den Merge-Lauf an.
func gitflowLaneTicket(lane *acc.Case, gate string) string {
	repo := lane.MakeRepo("repo")
	lane.OwnRepo(repo)
	tid := lane.NewIn("Kurzer Titel", repo, "")
	lane.OK("assign", tid, "zap", "--from", "mensch")
	lane.OK("edit", tid, "--repo", repo, "--from", "mensch")
	lane.OK("edit", tid, "--body",
		"## Ziel\nEtwas tun.\n\n## Abnahmekriterien\n- [ ] es läuft\n\n## Grenzen\nkeine",
		"--from", "mensch")
	lane.OK("dispatch", tid, "--from", "mensch")
	worktree := acc.Str(acc.DecodeAny(lane, lane.OK("show", tid, "--json").Stdout), "worktree")
	lane.CommitIn(worktree, "aenderung.txt", "wert\n")
	lane.WriteFile(filepath.Join(worktree, ".fabric", "verify.sh"), strings.Join([]string{
		"#!/bin/sh",
		"if [ -n \"${T76_GATE:-}\" ]; then",
		"    touch \"" + filepath.Join(gate, "started") + "\"",
		"    while [ ! -f \"" + filepath.Join(gate, "go") + "\" ]; do",
		"        sleep 0.05",
		"    done",
		"fi",
		"",
	}, "\n"))
	lane.GitOut(worktree, "add", ".fabric/verify.sh")
	lane.GitOut(worktree, "commit", "-qm", "Prüfskript")
	lane.OK("verify", tid)
	lane.OK("verdict", tid, "pass", "--from", "ada", "gut")
	return tid
}

func TestGitflow_merge_stand_lauf_erscheint_beim_ticket(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	rows, err := db.PipelineRunList(&tid)
	if err != nil {
		t.Fatalf("Läufe: %v", err)
	}
	mergeRows := []store.Run{}
	for _, row := range rows {
		if strings.Contains(filepath.Base(row.Worktree.String), "heddle-merge-") {
			mergeRows = append(mergeRows, row)
		}
	}
	c.Equal(1, len(mergeRows))
	run := mergeRows[0]
	c.Equal(tid, run.Ticket.String)
	c.Equal(realPath(t, repo), realPath(t, run.Repo.String))
	c.Equal("pass", run.State)
	listed := c.OK("runs", "--ticket", tid)
	c.Contains(listed.Stdout, "#"+itoa(int(run.ID)))
}

func TestGitflow_parallele_handover_isolieren_ihr_merge_verzeichnis(t *testing.T) {
	t.Parallel()
	lanes := []*acc.Case{acc.NewCase(t), acc.NewCase(t)}
	gates := make([]string, 0, len(lanes))
	for _, lane := range lanes {
		gate := lane.Path("gate")
		if err := os.MkdirAll(gate, 0o777); err != nil {
			t.Fatalf("Gate: %v", err)
		}
		gates = append(gates, gate)
	}
	tid := ""
	for index, lane := range lanes {
		tid = gitflowLaneTicket(lane, gates[index])
	}
	c := lanes[0]
	c.Equal("T-1", tid)

	procs := make([]*acc.Proc, 0, len(lanes))
	results := make([]acc.Result, 0, len(lanes))
	for index, lane := range lanes {
		procs = append(procs, lane.StartEnv(map[string]string{"T76_GATE": gates[index]},
			"handover", tid, "--from", "zap", "fertig"))
	}
	started := []string{}
	for _, gate := range gates {
		started = append(started, filepath.Join(gate, "started"))
	}
	c.True(c.WaitFor(func() bool {
		for _, path := range started {
			if !acc.Exists(path) {
				return false
			}
		}
		return true
	}, 30*time.Second), "Merge-Läufe überlappten nicht: %v", started)
	for _, lane := range lanes {
		matches := gitflowMergeWorktrees(lane, tid)
		lane.Equal(1, len(matches))
	}
	for _, gate := range gates {
		c.WriteFile(filepath.Join(gate, "go"), "")
	}
	for _, proc := range procs {
		results = append(results, proc.Wait(t))
	}
	for _, result := range results {
		c.Equal(0, result.Code)
	}
	for _, lane := range lanes {
		lane.Equal(0, len(gitflowMergeWorktrees(lane, tid)))
		lane.Equal("review", acc.Str(lane.Ticket(tid), "status"))
	}
}

func TestGitflow_handover_verweigert_roten_merge_stand(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.WriteFile(filepath.Join(worktree, ".fabric", "verify.sh"), "#!/bin/sh\ntest ! -f main-rot.txt\n")
	c.GitOut(worktree, "add", ".fabric/verify.sh")
	c.GitOut(worktree, "commit", "-qm", "Prüfskript")
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.WriteFile(filepath.Join(repo, "main-rot.txt"), "rot\n")
	c.GitOut(repo, "add", "main-rot.txt")
	c.GitOut(repo, "commit", "-qm", "main macht den Merge rot")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()

	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "Merge-Stand mit main ist rot")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge sollte fehlen: %v", ticket["merge"])
	}
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	c.Equal(0, len(gitflowMergeWorktrees(c, tid)))
}

func TestGitflow_handover_raeumt_merge_worktree_bei_abbruch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, false)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")

	result := c.Fail("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stderr, "Merge-Stand mit main konnte nicht geprüft werden")
	if _, ok := c.Ticket(tid)["merge"]; ok {
		t.Fatalf("merge sollte fehlen")
	}
	c.Equal(0, len(gitflowMergeWorktrees(c, tid)))
}

func TestGitflow_accept_verweigert_neuen_merge_tree_und_weckt_prueferin(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := c.SharedReviewTicket()
	oldTree := acc.Str(acc.Obj(c.Ticket(tid), "merge"), "tree")
	c.MainChangesSharedFile(repo)
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()

	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "Merge-Stand")
	c.Contains(result.Stderr, "nicht abgenommen")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	if value := acc.Get(ticket, "verdict"); value != nil {
		t.Fatalf("Urteil sollte fehlen: %v", value)
	}
	c.NotEqual(oldTree, acc.Str(ticket, "merge", "tree"))
	c.Equal("pass", acc.Str(ticket, "merge", "state"))
	wakes := c.WakeSince(mark, tid)
	c.Equal(1, len(wakes))
	c.Equal("ada", wakes[0].Target)
	c.Equal([]string{"t1"}, gitflowSendAddresses(c))
	c.Equal(0, len(gitflowMergeWorktrees(c, tid)))
	again := c.Fail("handover", tid, "--from", "zap", "nochmal")
	c.Contains(again.Stderr, "kein Urteil")
}

func TestGitflow_fremde_main_aenderung_behaelt_das_urteil(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	verdict := acc.Get(c.Ticket(tid), "verdict")
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "fremd\n")
	c.GitOut(repo, "add", "fremd.txt")
	c.GitOut(repo, "commit", "-qm", "main läuft weiter")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.ClearLog()
	mark := c.Mark()

	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "Urteil bleibt gültig")
	ticket := c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	c.Equal(verdict, acc.Get(ticket, "verdict"))
	c.Equal(0, len(c.WakeSince(mark, tid)))
	c.True(acc.Exists(filepath.Join(repo, "aenderung.txt")), "aenderung.txt fehlt")
	c.True(acc.Exists(filepath.Join(repo, "fremd.txt")), "fremd.txt fehlt")
	found := false
	for _, comment := range acc.Objs(ticket, "comments") {
		text := acc.Str(comment, "text")
		if strings.Contains(text, "fremd.txt") && strings.Contains(text, "Urteil bleibt") {
			found = true
		}
	}
	c.True(found, "Kommentar mit fremd.txt und Urteil bleibt fehlt")
}

func TestGitflow_accept_weckt_bei_rotem_neuen_merge_stand_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.WriteFile(filepath.Join(worktree, ".fabric", "verify.sh"), "#!/bin/sh\ntest ! -f main-rot.txt\n")
	c.GitOut(worktree, "add", ".fabric/verify.sh")
	c.GitOut(worktree, "commit", "-qm", "Prüfskript")
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.WriteFile(filepath.Join(repo, "main-rot.txt"), "rot\n")
	c.GitOut(repo, "add", "main-rot.txt")
	c.GitOut(repo, "commit", "-qm", "main macht den Merge rot")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	mark := c.Mark()

	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "ist rot")
	c.Contains(result.Stderr, "nicht abgenommen")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	if value := acc.Get(ticket, "verdict"); value != nil {
		t.Fatalf("Urteil sollte fehlen: %v", value)
	}
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	c.Equal("fail", acc.Str(ticket, "merge", "state"))
	wakes := c.WakeSince(mark, tid)
	c.Equal(1, len(wakes))
	c.Equal("zap", wakes[0].Target)
	c.Equal([]string{"t7"}, gitflowSendAddresses(c))
	c.False(acc.Exists(filepath.Join(repo, "aenderung.txt")), "aenderung.txt wurde gemergt")
	c.Equal(0, len(gitflowMergeWorktrees(c, tid)))
}

func TestGitflow_accept_weckt_bei_neuem_merge_konflikt_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert dieselbe Datei")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	mark := c.Mark()

	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "Merge-Konflikt")
	c.Contains(result.Stderr, "nicht abgenommen")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	if value := acc.Get(ticket, "verdict"); value != nil {
		t.Fatalf("Urteil sollte fehlen: %v", value)
	}
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge sollte fehlen")
	}
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	wakes := c.WakeSince(mark, tid)
	c.Equal(1, len(wakes))
	c.Equal("zap", wakes[0].Target)
	c.Equal([]string{"t7"}, gitflowSendAddresses(c))
	c.Equal("von main\n", c.ReadFile(filepath.Join(repo, "aenderung.txt")))
	c.Equal("", c.GitOut(repo, "log", "--merges", "--oneline"))
}

func TestGitflow_accept_nimmt_bei_gleichem_merge_tree_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	recorded := acc.Str(acc.Obj(c.Ticket(tid), "merge"), "tree")
	c.GitOut(repo, "commit", "--allow-empty", "-qm", "main ohne Tree-Änderung")

	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
	c.Equal(recorded, c.GitOut(repo, "rev-parse", "main^{tree}"))
}

func TestGitflow_accept_mergt_und_raeumt_auf(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := gitflowReviewTicket(c)
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	ticket := c.Ticket(tid)
	c.Equal("done", acc.Str(ticket, "status"))
	c.Equal(0, len(acc.Strs(ticket, "waiting")))
	c.Contains(c.GitOut(repo, "log", "--merges", "--oneline", "-n", "1"), "Merge heddle/T-1-kurzer-titel")
	c.True(acc.Exists(filepath.Join(repo, "aenderung.txt")), "aenderung.txt fehlt")
	c.Equal("", c.GitOut(repo, "branch", "--list", "heddle/T-1-kurzer-titel"))
	c.False(acc.Exists(worktree), "Worktree existiert noch")
	found := false
	for _, call := range c.HCCalls("kill") {
		for _, arg := range call {
			if arg == "t900" || strings.Contains(arg, "t900") {
				found = true
			}
		}
	}
	c.True(found, "t900 wurde nicht beendet")
	c.Equal("accept", gitflowLastEventKind(c))
}

func TestGitflow_accept_beendet_sessions_auch_ohne_eintrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := gitflowReviewTicket(c)
	c.SetTerminals([]map[string]any{
		{"address": "t7", "name": "heddle-herdr-app-ada-t-1", "state": "live"},
		{"address": "t8", "name": "frei-name", "state": "live",
			"labels": map[string]any{"heddle.ticket": tid}},
		{"address": "t9", "name": "heddle-herdr-app-orchestrator", "state": "live"},
		{"address": "t5", "name": "heddle-herdr-app-ada-t-2", "state": "live"},
	})
	c.ClearLog()
	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	kills := []string{}
	for _, call := range c.HCCalls("kill") {
		if len(call) > 1 {
			kills = append(kills, call[1])
		}
	}
	c.True(contains(kills, "heddle-herdr-app-ada-t-1"), "ada t-1 fehlt: %v", kills)
	c.True(contains(kills, "frei-name"), "frei-name fehlt: %v", kills)
	c.False(contains(kills, "heddle-herdr-app-orchestrator"), "orchestrator beendet: %v", kills)
	c.False(contains(kills, "heddle-herdr-app-ada-t-2"), "ada t-2 beendet: %v", kills)
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
}

func TestGitflow_accept_mergt_trotz_fremder_lokaler_aenderung(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	c.WriteFile(filepath.Join(repo, "README.md"), "lokal\n")
	result := c.OK("accept", tid)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("lokal\n", c.ReadFile(filepath.Join(repo, "README.md")))
	c.Contains(c.GitOut(repo, "status", "--porcelain"), "README.md")
	c.Equal("done", acc.Str(c.Ticket(tid), "status"))
	c.True(acc.Exists(filepath.Join(repo, "aenderung.txt")), "aenderung.txt fehlt")
}

func TestGitflow_accept_bricht_bei_ueberschneidung_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "README.md", "vom branch\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.WriteFile(filepath.Join(repo, "README.md"), "lokal\n")
	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "README.md")
	c.Contains(result.Stderr, "nicht sauber")
	c.True(acc.Exists(worktree), "Worktree fehlt")
	c.Equal("review", acc.Str(c.Ticket(tid), "status"))
	c.Equal("lokal\n", c.ReadFile(filepath.Join(repo, "README.md")))
}

func TestGitflow_accept_verweigert_falschen_branch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowReviewTicket(c)
	c.Git(repo, "checkout", "-q", "-b", "andere")
	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "steht auf andere")
}

func TestGitflow_accept_nur_im_status_review(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	result := c.Fail("accept", tid)
	c.Contains(result.Stderr, "nur im Status review")
}

func TestGitflow_accept_rot_setzt_merge_zurueck(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, worktree := gitflowReviewTicket(c)
	c.WriteFile(filepath.Join(worktree, "mods", "demo", "main.js"), "export default {}\n")
	c.WriteFile(filepath.Join(worktree, "mods", "demo", "mod.json"), "{}\n")
	c.WriteFile(filepath.Join(worktree, "mods", "demo", "test", "demo.test.mjs"), "// Test für die Logik\n")
	c.GitOut(worktree, "add", "mods")
	commit := c.Git(worktree, "commit", "-qm", "mods")
	c.Equal(0, commit.Code)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Nachtrag geprüft")
	c.OK("handover", tid, "--from", "zap", "Nachtrag")
	mainBefore := c.GitOut(repo, "rev-parse", "main")

	c.FailEnv(map[string]string{"HERDR_APP_FAIL": "1"}, "accept", tid)

	ticket := c.Ticket(tid)
	c.Equal("review", acc.Str(ticket, "status"))
	c.Equal(mainBefore, c.GitOut(repo, "rev-parse", "main"))
	c.False(acc.Exists(filepath.Join(repo, "aenderung.txt")), "aenderung.txt wurde gemergt")
	c.True(acc.Exists(worktree), "Worktree fehlt")
	c.NotEqual("", c.GitOut(repo, "branch", "--list", "heddle/T-1-kurzer-titel"))
	for _, event := range c.Events() {
		if event.Kind == "accept" {
			t.Fatalf("accept-Ereignis trotz Fehler")
		}
	}

	rows := []map[string]any{}
	if err := json.Unmarshal([]byte(c.OK("inbox", "--json").Stdout), &rows); err != nil {
		t.Fatalf("inbox: %v", err)
	}
	attention := []map[string]any{}
	for _, row := range rows {
		if acc.Str(row, "kind") == "attention" && acc.Str(row, "ticket") == tid {
			attention = append(attention, row)
		}
	}
	c.Equal(1, len(attention))
	c.True(strings.HasPrefix(acc.Str(attention[0], "text"), "Merge zurückgesetzt:"),
		"Hinweis: %q", acc.Str(attention[0], "text"))
	c.Contains(acc.Str(attention[0], "text"), "kein Fenster")
}

func TestGitflow_reject_weckt_den_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := gitflowReviewTicket(c)
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("reject", tid, "Bitte mehr Tests")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	comments := acc.Objs(ticket, "comments")
	c.Equal("mensch", acc.Str(comments[len(comments)-1], "author"))
	c.Contains(acc.Str(comments[len(comments)-1], "text"), "Bitte mehr Tests")
	sends := gitflowSends(c)
	c.Equal([]string{"t7", "t900"}, gitflowSendAddresses(c))
	c.Equal("t7", sends[0][1])
	c.Contains(sends[1][2], "heddle lesson propose")
	wakes := c.WakeEvents(tid)
	c.Equal("orchestrator", wakes[len(wakes)-1].Target)
	c.True(wakes[len(wakes)-1].Text == "gestartet" || wakes[len(wakes)-1].Text == "geweckt",
		"Wecktext: %q", wakes[len(wakes)-1].Text)
	c.Equal("reject", gitflowLastEventKind(c))
}

func TestGitflow_drop_beendet_sessions_und_behaelt_worktree(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	c.OK("drop", tid, "--from", "mensch", "nicht mehr nötig")
	ticket := c.Ticket(tid)
	c.Equal("dropped", acc.Str(ticket, "status"))
	c.True(acc.Exists(worktree), "Worktree fehlt")
	c.True(len(acc.Objs(ticket, "comments")) > 0, "Kommentare fehlen")
	c.True(len(c.HCCalls("kill")) > 0, "keine kill-Aufrufe")
	c.Equal("drop", gitflowLastEventKind(c))
}

func TestGitflow_drop_beendet_sessions_auch_ohne_eintrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	c.SetTerminals([]map[string]any{
		{"address": "t7", "name": "heddle-herdr-app-ada-t-1", "state": "live"},
		{"address": "t8", "name": "frei-name", "state": "live",
			"labels": map[string]any{"heddle.ticket": tid}},
	})
	c.ClearLog()
	c.OK("drop", tid, "--from", "mensch", "nicht mehr nötig")
	kills := []string{}
	for _, call := range c.HCCalls("kill") {
		if len(call) > 1 {
			kills = append(kills, call[1])
		}
	}
	c.True(contains(kills, "heddle-herdr-app-ada-t-1"), "ada t-1 fehlt: %v", kills)
	c.True(contains(kills, "frei-name"), "frei-name fehlt: %v", kills)
}

// gitflowKonfliktTicket legt einen Konflikt zwischen Branch und main an.
func gitflowKonfliktTicket(c *acc.Case) (string, string, string) {
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "vom branch\n")
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.Git(repo, "add", "aenderung.txt")
	commit := c.Git(repo, "commit", "-qm", "main ändert aenderung.txt")
	c.Equal(0, commit.Code)
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	return repo, tid, worktree
}

func TestGitflow_handover_verweigert_merge_konflikt(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo, tid, _ := gitflowKonfliktTicket(c)
	statusBefore := c.GitOut(repo, "status", "--porcelain", "--untracked-files=no")
	mainBefore := c.GitOut(repo, "rev-parse", "main")
	branchBefore := c.GitOut(repo, "rev-parse", "heddle/T-1-kurzer-titel")
	result := c.Fail("handover", tid, "--from", "zap", "Fertig")
	c.Contains(result.Stderr, "Merge-Konflikt mit main")
	c.Contains(result.Stderr, "aenderung.txt")
	ticket := c.Ticket(tid)
	c.Equal("doing", acc.Str(ticket, "status"))
	c.False(contains(acc.Strs(ticket, "waiting"), "mensch"), "mensch steht noch in waiting")
	comments := acc.Objs(ticket, "comments")
	text := acc.Str(comments[len(comments)-1], "text")
	c.Contains(text, "aenderung.txt")
	c.Contains(text, "einmergen")
	c.Equal(statusBefore, c.GitOut(repo, "status", "--porcelain", "--untracked-files=no"))
	c.Equal(mainBefore, c.GitOut(repo, "rev-parse", "main"))
	c.Equal(branchBefore, c.GitOut(repo, "rev-parse", "heddle/T-1-kurzer-titel"))
}

func TestGitflow_handover_konflikt_weckt_den_zustaendigen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, _ := gitflowKonfliktTicket(c)
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.ClearLog()
	mark := c.Mark()
	result := c.Fail("handover", tid, "--from", "ada", "Fertig")
	c.Contains(result.Stderr, "Merge-Konflikt mit main")
	sends := gitflowSends(c)
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
	c.Contains(sends[0][2], "Merge-Konflikt mit main")
	c.Contains(sends[0][2], "aenderung.txt")
	wakes := c.WakeSince(mark, tid)
	c.Equal(1, len(wakes))
	c.Equal("zap", wakes[0].Target)
	c.Equal("geweckt", wakes[len(wakes)-1].Text)
}
