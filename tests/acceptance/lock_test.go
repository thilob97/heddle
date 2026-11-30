package acceptance_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/tests/acceptance"
)

// lockStartHolder hält die Ablagesperre bis zum Testende.
func lockStartHolder(t *testing.T, c *acceptance.Case) *acceptance.Proc {
	t.Helper()
	proc := c.StartLockHolder()
	if !proc.WaitForOutput("locked", 10*time.Second) {
		t.Fatalf("Halter meldet die Sperre nicht: %q %q", proc.Output(), proc.Errors())
	}
	t.Cleanup(func() {
		proc.CloseStdin()
		proc.Wait(t)
	})
	return proc
}

// lockStart startet heddle im Hintergrund; der Test wartet selbst.
func lockStart(t *testing.T, c *acceptance.Case, extra map[string]string, args ...string) *acceptance.Proc {
	t.Helper()
	proc := c.StartEnv(extra, args...)
	t.Cleanup(proc.Kill)
	return proc
}

func lockWaitStarted(t *testing.T, path string, what string) {
	t.Helper()
	if !lockWaitFor(path) {
		t.Fatalf("%s hat nicht begonnen", what)
	}
}

func lockWaitFor(path string) bool {
	deadline := time.Now().Add(20 * time.Second)
	for {
		if acceptance.Exists(path) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func lockIsFree(t *testing.T, c *acceptance.Case) bool {
	t.Helper()
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	err = db.LockedTimeout(0, func(tx *store.Tx) error { return nil })
	if err == nil {
		return true
	}
	var lockErr *store.LockError
	if errors.As(err, &lockErr) {
		return false
	}
	t.Fatalf("Sperre prüfen: %v", err)
	return false
}

func lockReviewTicket(t *testing.T, c *acceptance.Case) (repo, tid, worktree string) {
	t.Helper()
	return c.ReviewTicket("Kurzer Titel")
}

func lockBlockingVerify(t *testing.T, c *acceptance.Case, worktree, started, release string) {
	t.Helper()
	path := filepath.Join(worktree, ".fabric", "verify.sh")
	c.WriteFile(path,
		"#!/bin/sh\n"+
			"if [ -n \"$HEDDLE_TEST_STARTED\" ]; then\n"+
			"  : > \"$HEDDLE_TEST_STARTED\"\n"+
			"  while [ ! -e \"$HEDDLE_TEST_RELEASE\" ]; do sleep 0.05; done\n"+
			"fi\n"+
			"echo 'prüfung ok'\n"+
			"exit 0\n")
	c.GitOut(worktree, "add", ".fabric/verify.sh")
	c.GitOut(worktree, "commit", "-qm", "Prüfskript")
}

func lockBlockedHandover(t *testing.T, c *acceptance.Case, started, release string) (string, string, string, *acceptance.Proc) {
	t.Helper()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	lockBlockingVerify(t, c, worktree, started, release)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	proc := lockStart(t, c, map[string]string{
		"HEDDLE_TEST_STARTED": started,
		"HEDDLE_TEST_RELEASE": release,
	}, "handover", tid, "--from", "zap", "Fertig")
	lockWaitStarted(t, started, "Merge-Prüfung des Handovers")
	return repo, tid, worktree, proc
}

func lockBlockedHandoverRoterMerge(t *testing.T, c *acceptance.Case, started, release, actor string) (string, string, string, *acceptance.Proc) {
	t.Helper()
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	path := filepath.Join(worktree, ".fabric", "verify.sh")
	c.WriteFile(path,
		"#!/bin/sh\n"+
			"if [ -n \"$HEDDLE_TEST_STARTED\" ]; then\n"+
			"  : > \"$HEDDLE_TEST_STARTED\"\n"+
			"  while [ ! -e \"$HEDDLE_TEST_RELEASE\" ]; do sleep 0.05; done\n"+
			"fi\n"+
			"test ! -f main-rot.txt\n")
	c.GitOut(worktree, "add", ".fabric/verify.sh")
	c.GitOut(worktree, "commit", "-qm", "Prüfskript")
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.WriteFile(filepath.Join(repo, "main-rot.txt"), "rot\n")
	c.GitOut(repo, "add", "main-rot.txt")
	c.GitOut(repo, "commit", "-qm", "main macht den Merge rot")
	proc := lockStart(t, c, map[string]string{
		"HEDDLE_TEST_STARTED": started,
		"HEDDLE_TEST_RELEASE": release,
	}, "handover", tid, "--from", actor, "Fertig")
	lockWaitStarted(t, started, "Merge-Prüfung des Handovers")
	return repo, tid, worktree, proc
}

func lockFollowTicket(t *testing.T, c *acceptance.Case, repo, blocker string) string {
	t.Helper()
	tid := c.NewIn("Danach", repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nEtwas tun.\n\n## Abnahmekriterien\n- [ ] es läuft\n", "--from", "mensch")
	c.OK("status", tid, "todo", "--from", "mensch")
	c.OK("link", tid, "--blocked-by", blocker, "--from", "mensch")
	return tid
}

func lockNoshellPath(t *testing.T, c *acceptance.Case) string {
	t.Helper()
	folder := c.Path("noshell")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatalf("noshell: %v", err)
	}
	for name, target := range map[string]string{
		"git":       acceptance.RealGit,
		"hc":        filepath.Join(c.Bin, "hc"),
		"herdr-app": filepath.Join(c.Bin, "herdr-app"),
	} {
		link := filepath.Join(folder, name)
		if acceptance.Exists(link) {
			continue
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("Symlink %s: %v", name, err)
		}
	}
	return folder
}

func lockReviewTicketPrMerged(t *testing.T, c *acceptance.Case) (string, string, string) {
	t.Helper()
	repo, tid, worktree := lockReviewTicket(t, c)
	c.SetupOrigin(repo, true)
	c.SetupGh()
	c.InstallGitShim()
	result := c.RunEnv(map[string]string{"GIT_FAIL_PUSH_DELETE": "1"}, "accept", tid)
	c.NotEqual(0, result.Code)
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal("merged", acceptance.Str(ticket, "pr", "state"))
	return repo, tid, worktree
}

// 1 -- Schreibender bricht mit Halter-Meldung ab

func TestLock_schreiber_timeout_meldet_halter(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	holder := lockStartHolder(t, c)

	result := c.RunEnv(map[string]string{"HEDDLE_LOCK_TIMEOUT": "0.4"},
		"comment", tid, "--from", "mensch", "zu spät")

	c.Equal(1, result.Code)
	c.Regex(`gesperrt von PID \d+ \(.+\) seit \d+ s`, result.Stderr)
	c.Contains(result.Stderr, strconv.Itoa(holder.PID()))

	holderFile := filepath.Join(c.Home, "lock.holder")
	c.True(acceptance.Exists(holderFile), "Halterdatei %s fehlt", holderFile)
	info := acceptance.DecodeAny(c, c.ReadFile(holderFile)).(map[string]any)
	c.Equal(holder.PID(), acceptance.Int(info, "pid"))
	if _, ok := info["command"].(string); !ok {
		t.Fatalf("command ist kein String: %#v", info["command"])
	}
	c.True(acceptance.Str(info, "command") != "", "command ist leer")
	c.True(acceptance.Get(info, "started") != nil, "started fehlt")
}

// 2 -- Leser warten nie

func TestLock_lesebefehle_ohne_sperre(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := c.ReadyTicket("Kurzer Titel")
	lockStartHolder(t, c)

	commands := [][]string{
		{"list"},
		{"show", tid},
		{"inbox"},
		{"roster"},
		{"agents"},
		{"stats"},
		{"flow", "list"},
		{"autopilot", "status"},
	}
	for _, args := range commands {
		result := c.Run(args...)
		c.Equal(0, result.Code)
		c.False(lockIsFree(t, c), "Lesebefehl %v hat die Sperre genommen oder freigegeben", args)
	}
}

// 3 -- Langes Handover hält die Sperre nicht

func TestLock_handover_lange_pruefung_haelt_sperre_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("handover-started")
	release := c.Path("handover-release")
	_, tid, _, proc := lockBlockedHandover(t, c, started, release)

	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.WriteFile(release, "")
	result := proc.Wait(t)
	c.Equal(0, result.Code)
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

// 4 -- Handover erkennt eine Änderung während der Prüfung

func TestLock_handover_konflikt_bei_aenderung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("handover-started")
	release := c.Path("handover-release")
	_, tid, _, proc := lockBlockedHandover(t, c, started, release)

	c.PatchTicket(tid, map[string]any{"assignee": "ada"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	c.Contains(result.Stderr, "nichts eingetragen")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal("ada", acceptance.Str(ticket, "assignee"))
}

func TestLock_handover_kommentar_waehrend_pruefung_geht_nicht_verloren(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("handover-comment-started")
	release := c.Path("handover-comment-release")
	_, tid, _, proc := lockBlockedHandover(t, c, started, release)

	c.OK("comment", tid, "--from", "mensch", "dazwischen")

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.Equal(0, result.Code)
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	texts := []string{}
	for _, row := range acceptance.Objs(ticket, "comments") {
		texts = append(texts, acceptance.Str(row, "text"))
	}
	c.True(contains(texts, "dazwischen"), "Kommentar fehlt in %v", texts)
}

// 5 -- Handover: rote Zweige brechen ab und lassen den Status stehen

func TestLock_handover_zweig_rot_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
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

	result := c.Run("handover", tid, "--from", "zap", "fertig")

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Merge-Stand mit main ist rot")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge wurde gesetzt: %#v", ticket["merge"])
	}
	c.False(waitingOn(ticket, "mensch"), "mensch steht in waiting: %#v", ticket["waiting"])
}

func waitingOn(ticket map[string]any, name string) bool {
	for _, item := range acceptance.Strs(ticket, "waiting") {
		if item == name {
			return true
		}
	}
	return false
}

func TestLock_handover_zweig_konflikt_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "vom branch\n")
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert dieselbe Datei")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")

	result := c.Run("handover", tid, "--from", "zap", "fertig")

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Merge-Konflikt")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge wurde gesetzt: %#v", ticket["merge"])
	}
	c.False(waitingOn(ticket, "mensch"), "mensch steht in waiting: %#v", ticket["waiting"])
}

func TestLock_handover_zweig_ohne_pruefskript_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, false)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")

	result := c.Run("handover", tid, "--from", "zap", "fertig")

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Merge-Stand mit main konnte nicht geprüft werden")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge wurde gesetzt: %#v", ticket["merge"])
	}
	c.False(waitingOn(ticket, "mensch"), "mensch steht in waiting: %#v", ticket["waiting"])
}

// 6 -- Accept erkennt eine Änderung während der Prüfung

func TestLock_accept_konflikt_bei_aenderung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("accept-started")
	release := c.Path("accept-release")
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	lockBlockingVerify(t, c, worktree, started, release)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.OK("handover", tid, "--from", "zap", "Fertig")

	before := c.Ticket(tid)
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "fremd\n")
	c.GitOut(repo, "add", "fremd.txt")
	c.GitOut(repo, "commit", "-qm", "main läuft weiter")
	mark := c.Mark()
	c.SetLive(map[string]string{"heddle-herdr-app-ada-t-1": "t8"})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"HEDDLE_TEST_STARTED": started,
		"HEDDLE_TEST_RELEASE": release,
	}, "accept", tid)
	lockWaitStarted(t, started, "Merge-Prüfung des Accepts")
	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	after := c.Ticket(tid)
	c.Equal("review", acceptance.Str(after, "status"))
	c.Equal(lockValuesEqual(acceptance.Get(after, "verdict"), acceptance.Get(before, "verdict")), true)
	c.Equal(lockValuesEqual(acceptance.Get(after, "merge"), acceptance.Get(before, "merge")), true)
	c.Equal(0, len(c.EventsSince(mark, "accept")))
	c.Equal(0, len(c.HCCalls("send")))
}

func lockValuesEqual(left, right any) bool {
	return reflect.DeepEqual(left, right)
}

// 7 -- Accept per PR erkennt eine Änderung während des PR-Anlegens

func TestLock_accept_pr_weg_konflikt_bei_aenderung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := lockReviewTicket(t, c)
	c.SetupOrigin(repo, true)
	c.SetupGh()
	started := c.Path("gh-started")
	release := c.Path("gh-release")

	proc := lockStart(t, c, map[string]string{
		"GH_CREATE_STARTED": started,
		"GH_CREATE_RELEASE": release,
	}, "accept", tid)
	lockWaitStarted(t, started, "PR-Anlegen")
	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	ticket := c.Ticket(tid)
	if _, ok := ticket["pr"]; ok {
		t.Fatalf("pr wurde gesetzt: %#v", ticket["pr"])
	}
	c.NotEqual("done", acceptance.Str(ticket, "status"))
}

func TestLock_accept_pr_weg_merge_konflikt_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := lockReviewTicket(t, c)
	c.SetupOrigin(repo, true)
	c.SetupGh()
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert dieselbe Datei")
	c.GitOut(repo, "push", "-q", "origin", "main")
	mark := c.Mark()

	result := c.Run("accept", tid)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Merge-Konflikt")
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	if _, ok := ticket["pr"]; ok {
		t.Fatalf("pr wurde gesetzt: %#v", ticket["pr"])
	}
	c.Equal(0, len(c.EventsSince(mark, "accept")))
}

// 8 -- Accept: rote Zweige brechen ab, kein Accept-Ereignis

func TestLock_accept_zweig_roter_merge_stand_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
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
	mark := c.Mark()

	result := c.Run("accept", tid)

	c.NotEqual(0, result.Code)
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal("fail", acceptance.Str(ticket, "merge", "state"))
	c.Equal(0, len(c.EventsSince(mark, "accept")))
}

func TestLock_accept_zweig_konflikt_bricht_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := lockReviewTicket(t, c)
	c.WriteFile(filepath.Join(repo, "aenderung.txt"), "von main\n")
	c.GitOut(repo, "add", "aenderung.txt")
	c.GitOut(repo, "commit", "-qm", "main ändert dieselbe Datei")
	mark := c.Mark()

	result := c.Run("accept", tid)

	c.NotEqual(0, result.Code)
	ticket := c.Ticket(tid)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	if _, ok := ticket["merge"]; ok {
		t.Fatalf("merge wurde gesetzt: %#v", ticket["merge"])
	}
	c.Equal(0, len(c.EventsSince(mark, "accept")))
}

func TestLock_accept_zweig_ohne_pruefskript_bricht_ab(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("PATH ohne sh braucht Unix-Symlinks auf extensionlose Programme")
	}
	c := acceptance.NewCase(t)
	repo, tid, _ := lockReviewTicket(t, c)
	before := c.Ticket(tid)
	c.WriteFile(filepath.Join(repo, "fremd.txt"), "fremd\n")
	c.GitOut(repo, "add", "fremd.txt")
	c.GitOut(repo, "commit", "-qm", "main läuft weiter")
	mark := c.Mark()

	result := c.RunEnv(map[string]string{"PATH": lockNoshellPath(t, c)}, "accept", tid)

	c.NotEqual(0, result.Code)
	ticket := c.Ticket(tid)
	c.Equal("review", acceptance.Str(ticket, "status"))
	c.Equal(lockValuesEqual(acceptance.Get(ticket, "verdict"), acceptance.Get(before, "verdict")), true)
	c.Equal(lockValuesEqual(acceptance.Get(ticket, "merge"), acceptance.Get(before, "merge")), true)
	c.Equal(0, len(c.EventsSince(mark, "accept")))
}

// 9 -- Autostart nach accept: Sperre frei während `hc run`

func TestLock_accept_autostart_haelt_sperre_waehrend_hc_run_nicht(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := lockReviewTicket(t, c)
	follow := lockFollowTicket(t, c, repo, blocker)
	started := c.Path("run-started")
	release := c.Path("run-release")
	c.SetLive(map[string]string{})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"HC_RUN_STARTED": started,
		"HC_RUN_RELEASE": release,
	}, "accept", blocker)
	lockWaitStarted(t, started, "hc run des Autostarts")
	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.Equal(0, result.Code)
	ticket := c.Ticket(follow)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal(1, len(acceptance.List(ticket, "sessions")))
}

// 10 -- CAS-Konflikt in der Dispatch nach `git worktree add`

func TestLock_dispatch_cas_konflikt_nach_worktree_add_startet_keine_session(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, blocker, _ := lockReviewTicket(t, c)
	follow := lockFollowTicket(t, c, repo, blocker)
	started := c.Path("worktree-started")
	release := c.Path("worktree-release")
	c.InstallGitShim()
	c.SetLive(map[string]string{})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"GIT_WORKTREE_STARTED": started,
		"GIT_WORKTREE_RELEASE": release,
	}, "accept", blocker)
	lockWaitStarted(t, started, "worktree add des Autostarts")
	patched := c.PatchTicket(follow, map[string]any{"title": "Zwischendurch geändert"})
	c.Equal("Zwischendurch geändert", acceptance.Str(patched, "title"))

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.Equal(0, result.Code)
	ticket := c.Ticket(follow)
	c.Equal("todo", acceptance.Str(ticket, "status"))
	c.True(acceptance.Get(ticket, "worktree") == nil, "worktree = %v", acceptance.Get(ticket, "worktree"))
	c.Equal(0, len(acceptance.List(ticket, "sessions")))
	c.Equal(0, len(c.HCCalls("run")))
	notes := []string{}
	for _, row := range c.Events() {
		if row.Kind == "dispatch" && row.Ticket == follow {
			notes = append(notes, row.Text)
		}
	}
	found := false
	for _, text := range notes {
		if strings.Contains(text, "automatisch nicht gestartet") {
			found = true
		}
	}
	c.True(found, "Hinweis fehlt in %v", notes)

	c.OK("dispatch", follow, "--from", "mensch")
	ticket = c.Ticket(follow)
	c.Equal("doing", acceptance.Str(ticket, "status"))
	c.Equal(1, len(acceptance.List(ticket, "sessions")))
}

// 11 -- Handover weckt bei einem CAS-Konflikt nicht

func TestLock_handover_weckt_nicht_bei_cas_konflikt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("handover-rot-started")
	release := c.Path("handover-rot-release")
	_, tid, _, proc := lockBlockedHandoverRoterMerge(t, c, started, release, "ada")
	c.SetLive(map[string]string{"heddle-herdr-app-zap-t-1": "t7"})
	c.ClearLog()

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	c.Equal(0, len(c.HCCalls("send")))
	c.Equal(0, len(c.HCCalls("run")))
}

// 12 -- Gegenprobe: ohne CAS weckt der rote Merge den Zuständigen

func TestLock_handover_weckt_zustaendigen_bei_rotem_merge(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	started := c.Path("handover-rot-started")
	release := c.Path("handover-rot-release")
	_, _, _, proc := lockBlockedHandoverRoterMerge(t, c, started, release, "ada")
	c.SetLive(map[string]string{"heddle-herdr-app-zap-t-1": "t7"})
	c.ClearLog()

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Übergabe verweigert")
	sends := c.HCCalls("send")
	c.Equal(1, len(sends))
	c.Equal("t7", sends[0][1])
}

// 13 -- Accept weckt Prüfer-Hinweise bei einem CAS-Konflikt nicht

func TestLock_accept_weckt_pruefer_hinweise_nicht_bei_cas_konflikt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := lockReviewTicket(t, c)
	c.OK("comment", tid, "--from", "ada", "Hinweis: Bitte Doku nachziehen")
	started := c.Path("kill-started")
	release := c.Path("kill-release")
	c.SetLive(map[string]string{"heddle-herdr-app-orchestrator": "t11"})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"HC_KILL_STARTED": started,
		"HC_KILL_RELEASE": release,
	}, "accept", tid)
	lockWaitStarted(t, started, "Session-Abbau des Accepts")

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	c.Equal(0, len(c.HCCalls("send")))
}

// 13a -- Accept über den PR-Weg weckt Prüfer-Hinweise bei CAS-Konflikt nicht

func TestLock_accept_pr_weg_weckt_pruefer_hinweise_nicht_bei_cas_konflikt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := lockReviewTicket(t, c)
	c.SetupOrigin(repo, true)
	c.SetupGh()
	c.OK("comment", tid, "--from", "ada", "Hinweis: Bitte Doku nachziehen")
	started := c.Path("pr-kill-started")
	release := c.Path("pr-kill-release")
	c.SetLive(map[string]string{"heddle-herdr-app-orchestrator": "t11"})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"HC_KILL_STARTED": started,
		"HC_KILL_RELEASE": release,
	}, "accept", tid)
	lockWaitStarted(t, started, "Session-Abbau des PR-Accepts")
	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal(0, len(c.HCCalls("send")))
}

// 13b -- Auch die Wiederholung mit schon gemergter PR weckt nichts

func TestLock_accept_gemergter_pr_weckt_pruefer_hinweise_nicht_bei_cas_konflikt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := lockReviewTicketPrMerged(t, c)
	c.OK("comment", tid, "--from", "ada", "Hinweis: Bitte Doku nachziehen")
	started := c.Path("merged-kill-started")
	release := c.Path("merged-kill-release")
	c.SetLive(map[string]string{"heddle-herdr-app-orchestrator": "t11"})
	c.ClearLog()

	proc := lockStart(t, c, map[string]string{
		"HC_KILL_STARTED": started,
		"HC_KILL_RELEASE": release,
	}, "accept", tid)
	lockWaitStarted(t, started, "Session-Abbau des PR-Accepts")
	c.True(lockIsFree(t, c), "Sperre ist belegt")

	c.PatchTicket(tid, map[string]any{"title": "Zwischendurch geändert"})

	c.WriteFile(release, "")
	result := proc.Wait(t)

	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "geändert")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
	c.Equal(0, len(c.HCCalls("send")))
}
