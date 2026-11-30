// Unit-Tests für die Autopilot-Schleife: Abbruch, fremde Commits,
// Push-Fehler, wackliger main, Revert-Fehler sowie Anhänge und Fehlerzitat.
// Die Nähte in loop.go ersetzen Pipeline, Git-Kopf, Haupt-Checkout-Prüfung,
// Unterbefehle und Schlaf; Ablage und git bleiben echt.
package autopilot

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// loopTestDB legt eine frische Ablage unter einem Temp-Home an.
func loopTestDB(t *testing.T) *store.DB {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	if err := store.Ensure(home, filepath.Join(home, "roster"), bootstrap.Rebuild); err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("Ablage öffnen: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		Reset()
	})
	return db
}

// loopTicket baut die Ticketform, die TryAccept liest.
func loopTicket(id, repo, head string) *pyjson.Object {
	return pyjson.New().
		Set("id", id).
		Set("status", "review").
		Set("repo", repo).
		Set("worktree", repo).
		Set("assignee", "zap").
		Set("checks", pyjson.New().Set("state", "pass").Set("head", head)).
		Set("verdict", pyjson.New().Set("state", "pass").Set("head", head))
}

// loopSeedTicket legt ein Ticket in der Ablage an; Anhänge brauchen die Zeile.
func loopSeedTicket(t *testing.T, db *store.DB, tid string) {
	t.Helper()
	err := db.Locked(func(tx *store.Tx) error {
		ticket := pyjson.New().
			Set("id", tid).
			Set("title", "Ticket "+tid).
			Set("status", "todo").
			Set("comments", pyjson.Array{}).
			Set("sessions", pyjson.Array{}).
			Set("attachments", pyjson.Array{})
		return store.WriteTicket(tx, tid, ticket)
	})
	if err != nil {
		t.Fatalf("Ticket %s: %v", tid, err)
	}
}

// loopSeedMainRun legt einen roten main-Lauf samt Schritt an.
func loopSeedMainRun(t *testing.T, db *store.DB, repo string) int64 {
	t.Helper()
	runID, err := db.PipelineRunNew(store.RunNew{
		Trigger: "main", Repo: repo, Worktree: repo, State: "fail",
	})
	if err != nil {
		t.Fatalf("main-Lauf: %v", err)
	}
	if err := db.PipelineRunFinish(runID, "fail", 1, ""); err != nil {
		t.Fatalf("main-Lauf beenden: %v", err)
	}
	if err := db.PipelineStepAdd(runID, 1, "unittest", "sh .fabric/verify.sh", "fail"); err != nil {
		t.Fatalf("main-Schritt: %v", err)
	}
	return runID
}

// loopSH sammelt Unterbefehle.
type loopSH struct {
	calls [][]string
}

func (s *loopSH) run(_ time.Duration, args ...string) (int, string) {
	s.calls = append(s.calls, append([]string{}, args...))
	return 0, ""
}

func (s *loopSH) comments() []string {
	out := []string{}
	for _, call := range s.calls {
		if len(call) >= 2 && call[1] == "comment" {
			out = append(out, call[len(call)-1])
		}
	}
	return out
}

// loopPipeline liefert die vorgegebenen Ergebnisse der Reihe nach.
type loopPipeline struct {
	t       *testing.T
	results []pipeline.Result
}

func (p *loopPipeline) run(_ *store.DB, _ string, _ pipeline.RunOptions) (pipeline.Result, error) {
	p.t.Helper()
	if len(p.results) == 0 {
		p.t.Fatalf("unerwarteter Pipeline-Aufruf")
	}
	result := p.results[0]
	p.results = p.results[1:]
	return result, nil
}

// loopStubs ersetzt die Nähte für einen Test und stellt sie danach zurück.
func loopStubs(t *testing.T, head string, pipelineStub *loopPipeline, shStub *loopSH) {
	t.Helper()
	oldHead := headFn
	oldClean := ensureCleanMainFn
	oldPipeline := pipelineRunFn
	oldSh := runShFn
	oldSleep := sleepFn
	headFn = func(string) string { return head }
	ensureCleanMainFn = func(*store.DB, string) (bool, error) { return true, nil }
	pipelineRunFn = pipelineStub.run
	runShFn = shStub.run
	sleepFn = func(time.Duration) {}
	Reset()
	t.Cleanup(func() {
		headFn = oldHead
		ensureCleanMainFn = oldClean
		pipelineRunFn = oldPipeline
		runShFn = oldSh
		sleepFn = oldSleep
		Reset()
	})
}

// loopGit führt echtes git in einem Test-Repo aus.
func loopGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	all := append([]string{
		"-c", "user.name=Test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
	}, args...)
	command := exec.Command("git", all...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// loopRepoMitOrigin legt Repo und Bare-Remote an; main ist gepusht.
func loopRepoMitOrigin(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	loopGit(t, repo, "init", "-q", "-b", "main")
	loopGit(t, repo, "config", "user.name", "Test")
	loopGit(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "start.txt"), []byte("start\n"), 0o666); err != nil {
		t.Fatalf("Datei: %v", err)
	}
	loopGit(t, repo, "add", "start.txt")
	loopGit(t, repo, "commit", "-qm", "start")
	bare := filepath.Join(t.TempDir(), "origin.git")
	loopGit(t, t.TempDir(), "init", "--bare", "-q", "-b", "main", bare)
	loopGit(t, repo, "remote", "add", "origin", bare)
	loopGit(t, repo, "push", "-q", "origin", "main")
	return repo, bare
}

// loopMergeTopic legt einen echten --no-ff-Merge auf main an.
func loopMergeTopic(t *testing.T, repo string) string {
	t.Helper()
	loopGit(t, repo, "checkout", "-q", "-b", "topic")
	if err := os.WriteFile(filepath.Join(repo, "topic.txt"), []byte("inhalt\n"), 0o666); err != nil {
		t.Fatalf("Datei: %v", err)
	}
	loopGit(t, repo, "add", "topic.txt")
	loopGit(t, repo, "commit", "-qm", "topic")
	loopGit(t, repo, "checkout", "-q", "main")
	loopGit(t, repo, "merge", "--no-ff", "-q", "-m", "Merge topic", "topic")
	return loopGit(t, repo, "rev-parse", "HEAD")
}

func loopAlarmTexts(t *testing.T, db *store.DB) []string {
	t.Helper()
	now, err := clock.NowMS()
	if err != nil {
		t.Fatalf("Uhr: %v", err)
	}
	state, err := index.AlarmStatus(db, now)
	if err != nil {
		t.Fatalf("Alarme: %v", err)
	}
	value, _ := state.Get("alarms")
	items, _ := value.(pyjson.Array)
	texts := []string{}
	for _, item := range items {
		alarm, _ := item.(*pyjson.Object)
		if alarm == nil {
			continue
		}
		text, _ := alarm.Get("text")
		texts = append(texts, textOf(text))
	}
	return texts
}

func loopStateReason(t *testing.T, db *store.DB) string {
	t.Helper()
	value, _ := ReadState(db).Get("reason")
	return textOf(value)
}

func loopContainsAll(values []string, needles ...string) bool {
	for _, value := range values {
		matched := true
		for _, needle := range needles {
			if !strings.Contains(value, needle) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func TestAutopilotAbortDoesNotRevertButPausesWithReason(t *testing.T) {
	db := loopTestDB(t)
	repo, _ := loopRepoMitOrigin(t)
	before := loopGit(t, repo, "rev-parse", "HEAD")
	shStub := &loopSH{}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{
		{State: "fail", Stdout: "rot", Reason: pipeline.AbortPrefix + "Signal 15 im Schritt unittest", RunID: 41},
		{State: "fail", Stdout: "rot", Reason: pipeline.AbortPrefix + "Signal 15 im Schritt unittest", RunID: 42},
	}}
	loopStubs(t, "abc123def456", pipelineStub, shStub)

	ok, err := TryAccept(db, loopTicket("T-1", repo, "abc123def456"))
	if err != nil || ok {
		t.Fatalf("TryAccept = %v, %v", ok, err)
	}
	if !paused || !Paused(db) {
		t.Fatalf("Autopilot pausiert nicht")
	}
	reason := loopStateReason(t, db)
	for _, needle := range []string{"Abbruch: Signal 15 im Schritt unittest", "kein Revert"} {
		if !strings.Contains(reason, needle) {
			t.Fatalf("Grund %q enthält %q nicht", reason, needle)
		}
	}
	if !loopContainsAll(loopAlarmTexts(t, db), "Abbruch: Signal 15 im Schritt unittest") {
		t.Fatalf("Alarm fehlt")
	}
	comments := shStub.comments()
	if len(comments) != 1 {
		t.Fatalf("%d Kommentare statt 1: %v", len(comments), comments)
	}
	if !strings.Contains(comments[0], "@orchestrator") ||
		!strings.Contains(comments[0], "Abbruch: Signal 15 im Schritt unittest") ||
		strings.Contains(comments[0], "--no-wake") {
		t.Fatalf("Kommentar: %q", comments[0])
	}
	if got := loopGit(t, repo, "rev-parse", "HEAD"); got != before {
		t.Fatalf("HEAD wurde verändert: %s", got)
	}
}

func TestAutopilotForeignLocalCommitBlocksRevertAndPauses(t *testing.T) {
	db := loopTestDB(t)
	repo, bare := loopRepoMitOrigin(t)
	originBefore := loopGit(t, bare, "rev-parse", "refs/heads/main")
	loopMergeTopic(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "fremd.txt"), []byte("lokal\n"), 0o666); err != nil {
		t.Fatalf("Datei: %v", err)
	}
	loopGit(t, repo, "add", "fremd.txt")
	loopGit(t, repo, "commit", "-qm", "fremd")
	localBefore := loopGit(t, repo, "rev-parse", "HEAD")
	shStub := &loopSH{}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{
		{State: "fail", Stdout: "rot", RunID: 51},
		{State: "fail", Stdout: "rot", RunID: 52},
	}}
	loopStubs(t, localBefore, pipelineStub, shStub)

	ok, err := TryAccept(db, loopTicket("T-1", repo, localBefore))
	if err != nil || ok {
		t.Fatalf("TryAccept = %v, %v", ok, err)
	}
	if !paused {
		t.Fatalf("Autopilot pausiert nicht")
	}
	if reason := loopStateReason(t, db); !strings.Contains(reason, "fremde lokale Commits") {
		t.Fatalf("Grund: %q", reason)
	}
	if got := loopGit(t, repo, "rev-parse", "HEAD"); got != localBefore {
		t.Fatalf("HEAD verändert: %s", got)
	}
	if got := loopGit(t, bare, "rev-parse", "refs/heads/main"); got != originBefore {
		t.Fatalf("origin/main verändert: %s", got)
	}
	if !loopContainsAll(loopAlarmTexts(t, db), "fremde lokale Commits") {
		t.Fatalf("Alarm fehlt")
	}
	comments := shStub.comments()
	if len(comments) != 1 || !strings.Contains(comments[0], "@orchestrator") ||
		!strings.Contains(comments[0], "fremde lokale Commits") {
		t.Fatalf("Kommentar: %v", comments)
	}
}

func TestAutopilotPushFailureDiscardsLocalRevertAndPauses(t *testing.T) {
	db := loopTestDB(t)
	repo, bare := loopRepoMitOrigin(t)
	originBefore := loopGit(t, bare, "rev-parse", "refs/heads/main")
	mergeHead := loopMergeTopic(t, repo)
	hook := filepath.Join(bare, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("Hook: %v", err)
	}
	shStub := &loopSH{}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{
		{State: "fail", Stdout: "rot", RunID: 61},
		{State: "fail", Stdout: "rot", RunID: 62},
	}}
	loopStubs(t, mergeHead, pipelineStub, shStub)

	ok, err := TryAccept(db, loopTicket("T-1", repo, mergeHead))
	if err != nil || ok {
		t.Fatalf("TryAccept = %v, %v", ok, err)
	}
	if !paused {
		t.Fatalf("Autopilot pausiert nicht")
	}
	reason := loopStateReason(t, db)
	for _, needle := range []string{"Push nach origin/main fehlgeschlagen", "verworfen"} {
		if !strings.Contains(reason, needle) {
			t.Fatalf("Grund %q enthält %q nicht", reason, needle)
		}
	}
	if got := loopGit(t, repo, "rev-parse", "HEAD"); got != mergeHead {
		t.Fatalf("lokaler Revert blieb stehen: %s", got)
	}
	if got := loopGit(t, bare, "rev-parse", "refs/heads/main"); got != originBefore {
		t.Fatalf("origin/main verändert: %s", got)
	}
	if !loopContainsAll(loopAlarmTexts(t, db), "Push nach origin/main fehlgeschlagen") {
		t.Fatalf("Alarm fehlt")
	}
	comments := shStub.comments()
	if len(comments) != 1 || !strings.Contains(comments[0], "@orchestrator") ||
		!strings.Contains(comments[0], "Push nach origin/main fehlgeschlagen") {
		t.Fatalf("Kommentar: %v", comments)
	}
}

func TestAutopilotFirstRedSecondGreenNeitherRevertNorPause(t *testing.T) {
	db := loopTestDB(t)
	repo := t.TempDir()
	shStub := &loopSH{}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{
		{State: "fail", Stdout: "rot", RunID: 51},
		{State: "pass", Stdout: "grün", RunID: 52},
		{State: "fail", Stdout: "rot", RunID: 53},
		{State: "pass", Stdout: "grün", RunID: 54},
	}}
	loopStubs(t, "abc123def456", pipelineStub, shStub)

	ok, out, errText, runID, reason, err := CheckMain(db, repo)
	if err != nil {
		t.Fatalf("CheckMain: %v", err)
	}
	if !ok || out != "grün" || reason != "" || runID == 0 || errText != "" {
		t.Fatalf("CheckMain = %v, %q, %q, %d, %q, %q", ok, out, errText, runID, reason, "")
	}
	if paused {
		t.Fatalf("Autopilot pausierte beim wackligen main")
	}
	accepted, err := TryAccept(db, loopTicket("T-1", repo, "abc123def456"))
	if err != nil || !accepted {
		t.Fatalf("TryAccept = %v, %v", accepted, err)
	}
	if paused || Paused(db) {
		t.Fatalf("Autopilot pausierte")
	}
	if comments := shStub.comments(); len(comments) != 0 {
		t.Fatalf("unerwartete Kommentare: %v", comments)
	}
}

func TestAutopilotRevertFailureStillPausesAndReportsOnce(t *testing.T) {
	db := loopTestDB(t)
	repo := t.TempDir()
	loopGit(t, repo, "init", "-q", "-b", "main")
	loopGit(t, repo, "config", "user.name", "Test")
	loopGit(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "start.txt"), []byte("start\n"), 0o666); err != nil {
		t.Fatalf("Datei: %v", err)
	}
	loopGit(t, repo, "add", "start.txt")
	loopGit(t, repo, "commit", "-qm", "start")
	shStub := &loopSH{}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{
		{State: "fail", Stdout: "rot", RunID: 41},
		{State: "fail", Stdout: "rot", RunID: 42},
	}}
	loopStubs(t, "abc123def456", pipelineStub, shStub)

	ok, err := TryAccept(db, loopTicket("T-1", repo, "abc123def456"))
	if err != nil || ok {
		t.Fatalf("TryAccept = %v, %v", ok, err)
	}
	if !paused || !Paused(db) {
		t.Fatalf("Autopilot pausiert nicht")
	}
	if reason := loopStateReason(t, db); !strings.Contains(reason, "nicht erreichbar") {
		t.Fatalf("Grund: %q", reason)
	}
	comments := shStub.comments()
	if len(comments) != 1 || !strings.Contains(comments[0], "@orchestrator") ||
		!strings.Contains(comments[0], "nicht erreichbar") {
		t.Fatalf("Kommentar: %v", comments)
	}
}

// loopRedRun führt TryAccept mit rotem main aus und liefert Ticket, Kommentar
// und Lauf-ID.
func loopRedRun(t *testing.T, stdout, stderr string) (*store.DB, string, string, int64) {
	t.Helper()
	db := loopTestDB(t)
	repo := t.TempDir()
	tid := "T-1"
	loopSeedTicket(t, db, tid)
	runID := loopSeedMainRun(t, db, repo)
	shStub := &loopSH{}
	result := pipeline.Result{
		State: "fail", Stdout: stdout, Stderr: stderr, RunID: runID,
	}
	pipelineStub := &loopPipeline{t: t, results: []pipeline.Result{result, result}}
	loopStubs(t, "abc123def456", pipelineStub, shStub)

	ok, err := TryAccept(db, loopTicket(tid, repo, "abc123def456"))
	if err != nil || ok {
		t.Fatalf("TryAccept = %v, %v", ok, err)
	}
	comments := shStub.comments()
	if len(comments) != 1 {
		t.Fatalf("%d Kommentare statt 1: %v", len(comments), comments)
	}
	return db, tid, comments[0], runID
}

func loopAttachmentContent(t *testing.T, db *store.DB, tid string) ([]string, []string) {
	t.Helper()
	models, err := db.AttachmentModels(tid)
	if err != nil {
		t.Fatalf("Anhänge: %v", err)
	}
	names := []string{}
	texts := []string{}
	for _, model := range models {
		names = append(names, model.Name)
		data, err := os.ReadFile(model.Path)
		if err != nil {
			t.Fatalf("Anhang %s: %v", model.Name, err)
		}
		texts = append(texts, string(data))
	}
	return names, texts
}

func TestAutopilotRedMainAttachesFullStreamsAndQuotesFirstError(t *testing.T) {
	marker := strings.Repeat("x", 1024*1024+4096)
	stdout := "Zeile eins\nZeile zwei\n" +
		"FAIL: test_bruch (test_mod.TestFall)\n" +
		"  Datei test_mod.py, Zeile 7\n" +
		"Traceback (most recent call last):\n" +
		marker + "\nSTDOUT-ENDE"
	stderr := "ERROR: test_zweit (test_mod.TestFall)\nkurz\n" + strings.Repeat("E", 5000)

	db, tid, comment, _ := loopRedRun(t, stdout, stderr)
	names, texts := loopAttachmentContent(t, db, tid)
	if len(names) != 2 {
		t.Fatalf("%d Anhänge statt 2: %v", len(names), names)
	}
	stdoutName, stderrName := "", ""
	for _, name := range names {
		if strings.HasSuffix(name, "-stdout.log") {
			stdoutName = name
		}
		if strings.HasSuffix(name, "-stderr.log") {
			stderrName = name
		}
	}
	if stdoutName == "" || stderrName == "" {
		t.Fatalf("Anhangsnamen: %v", names)
	}
	wanted := map[string]string{}
	for index, name := range names {
		wanted[name] = texts[index]
	}
	if wanted[stdoutName] != stdout {
		t.Fatalf("stdout-Anhang ist unvollständig")
	}
	if wanted[stderrName] != stderr {
		t.Fatalf("stderr-Anhang ist unvollständig")
	}
	models, _ := db.AttachmentModels(tid)
	paths := map[string]string{}
	for _, model := range models {
		paths[model.Name] = model.Path
	}
	for _, needle := range []string{
		"Anhänge:", paths[stdoutName], paths[stderrName], "Fehlerzeilen:",
		"FAIL: test_bruch", "ERROR: test_zweit",
	} {
		if !strings.Contains(comment, needle) {
			t.Fatalf("Kommentar enthält %q nicht:\n%s", needle, comment)
		}
	}
	if strings.Contains(comment, "STDOUT-ENDE") {
		t.Fatalf("Kommentar zitiert das ganze stdout")
	}
}

func TestAutopilotRedMainWithoutErrorLineQuotesEndWithHint(t *testing.T) {
	stdout := strings.Repeat("viele Zeilen ohne Befund\n", 50) + "STDOUT-ENDE"
	stderr := "STDERR-ENDE"

	_, _, comment, _ := loopRedRun(t, stdout, stderr)
	if !strings.Contains(comment, "keine Fehlerzeile erkannt") {
		t.Fatalf("Hinweis fehlt:\n%s", comment)
	}
	if !strings.Contains(comment, "STDERR-ENDE") {
		t.Fatalf("stderr-Ende fehlt:\n%s", comment)
	}
	if strings.Contains(comment, "Fehlerzeilen:") {
		t.Fatalf("unerwartete Fehlerzeilen:\n%s", comment)
	}
}

func TestAutopilotRedMainCommentLinksStoredRun(t *testing.T) {
	db, _, comment, seeded := loopRedRun(t, "rot\n", "fehler\n")
	match := regexp.MustCompile(`Lauf: #(\d+)`).FindStringSubmatch(comment)
	if match == nil {
		t.Fatalf("Lauf-Verweis fehlt:\n%s", comment)
	}
	runID := match[1]
	if !strings.Contains(comment, "Lauf: #"+runID+" (heddle run show "+runID+")") {
		t.Fatalf("Lauf-Verweis: %q", comment)
	}
	var parsed int64
	for _, char := range runID {
		parsed = parsed*10 + int64(char-'0')
	}
	if parsed != seeded {
		t.Fatalf("Lauf-ID %d, erwartet %d", parsed, seeded)
	}
	run, ok, err := db.PipelineRunLoad(parsed)
	if err != nil || !ok {
		t.Fatalf("Lauf %d: %v, %v", parsed, ok, err)
	}
	if run.Trigger != "main" || run.State != "fail" {
		t.Fatalf("Lauf: trigger=%q state=%q", run.Trigger, run.State)
	}
	steps, err := db.PipelineSteps(parsed)
	if err != nil || len(steps) == 0 {
		t.Fatalf("Schritte: %v, %v", steps, err)
	}
}

func TestAutopilotAttachOutputKeepsEqualStreamsSeparate(t *testing.T) {
	db := loopTestDB(t)
	cases := []struct {
		name   string
		stdout string
		stderr string
	}{
		{"leer", "", ""},
		{"gleich", "gleicher Text\n", "gleicher Text\n"},
	}
	for offset, item := range cases {
		tid := "T-" + strconv.Itoa(offset+1)
		loopSeedTicket(t, db, tid)
		paths := attachOutput(db, tid, item.stdout, item.stderr)
		if len(paths) != 2 {
			t.Fatalf("%s: %d Pfade: %v", item.name, len(paths), paths)
		}
		if !strings.HasSuffix(filepath.Base(paths[0]), "-stdout.log") ||
			!strings.HasSuffix(filepath.Base(paths[1]), "-stderr.log") {
			t.Fatalf("%s: Pfade: %v", item.name, paths)
		}
		names, texts := loopAttachmentContent(t, db, tid)
		if len(names) != 2 {
			t.Fatalf("%s: %d Anhänge: %v", item.name, len(names), names)
		}
		for index, wanted := range []string{item.stdout, item.stderr} {
			if texts[index] != wanted {
				t.Fatalf("%s: Anhang %d = %q, erwartet %q", item.name, index, texts[index], wanted)
			}
		}
		row, err := db.TicketData(tid)
		if err != nil {
			t.Fatalf("%s: Ticket: %v", item.name, err)
		}
		if len(row.Attachments) != 2 {
			t.Fatalf("%s: %d Ticket-Anhänge", item.name, len(row.Attachments))
		}
	}
}
