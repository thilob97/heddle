package acceptance_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// vdSlowVerify legt einen Prüfschritt an, der auf eine Freigabedatei wartet.
func vdSlowVerify(t *testing.T, c *acc.Case, worktree string) (started, release string) {
	t.Helper()
	helper := filepath.Join(c.Tmp, "langsam-helper")
	started = filepath.Join(c.Tmp, "gestartet")
	release = filepath.Join(c.Tmp, "freigabe")
	var command string
	if runtime.GOOS == "windows" {
		script := helper + ".cmd"
		c.WriteFile(script, "@echo off\r\nbreak > \"%~1\"\r\n:wait\r\n"+
			"if exist \"%~2\" goto done\r\nping -n 2 127.0.0.1 >nul\r\ngoto wait\r\n"+
			":done\r\necho langsam ok\r\n")
		command = "\"" + script + "\" \"" + started + "\" \"" + release + "\""
	} else {
		c.WriteShellProgram(helper, "#!/bin/sh\n: > \"$1\"\n"+
			"while [ ! -e \"$2\" ]; do sleep 0.05; done\necho \"langsam ok\"\n")
		command = "\"" + helper + "\" \"" + started + "\" \"" + release + "\""
	}
	c.WriteFile(filepath.Join(worktree, ".fabric", "pipeline.json"),
		`{"steps": [{"name": "langsam", "run": `+goJSONString(command)+`}]}`)
	t.Cleanup(func() { vdRelease(release) })
	return started, release
}

// goJSONString kodiert einen String als JSON-Literal.
func goJSONString(text string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, char := range text {
		switch char {
		case '\\', '"':
			builder.WriteByte('\\')
			builder.WriteRune(char)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			builder.WriteRune(char)
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

// vdRelease legt die Freigabedatei an.
func vdRelease(path string) {
	if !acc.Exists(path) {
		_ = os.WriteFile(path, []byte{}, 0o666)
	}
}

// vdRuns liefert die Läufe eines Tickets über die CLI.
func vdRuns(c *acc.Case, tid string) []map[string]any {
	c.T.Helper()
	return acc.DecodeJSON[[]map[string]any](c, c.OK("runs", "--ticket", tid, "--json"))
}

// vdLastState ist der Zustand des letzten Laufs.
func vdLastState(c *acc.Case, tid string) string {
	c.T.Helper()
	rows := vdRuns(c, tid)
	if len(rows) == 0 {
		return ""
	}
	return acc.Str(rows[len(rows)-1], "state")
}

// vdFinalRun liefert den abgeschlossenen letzten Lauf, sonst nil.
func vdFinalRun(c *acc.Case, tid string) map[string]any {
	rows := vdRuns(c, tid)
	if len(rows) == 0 {
		return nil
	}
	last := rows[len(rows)-1]
	state := acc.Str(last, "state")
	if state == "queued" || state == "running" {
		return nil
	}
	return last
}

// vdStepStates liest die Schritt-Zustände eines Laufs.
func vdStepStates(c *acc.Case, runID int) []string {
	c.T.Helper()
	payload := acc.DecodeJSON[map[string]any](c,
		c.OK("run", "show", itoa(runID), "--json"))
	out := []string{}
	for _, step := range acc.Objs(payload, "steps") {
		out = append(out, acc.Str(step, "state"))
	}
	return out
}

// vdLockOwner liest die PID aus der Besitzdatei. Bewusst nur den Anfang:
// Windows sperrt Byte 64 per LockFileEx, und ein Lesevorgang, der darüber
// hinausreicht (Go liest Dateien mindestens 512 Byte weit), scheitert dort mit
// "another process has locked a portion of the file".
func vdLockOwner(c *acc.Case, path string) int {
	c.T.Helper()
	file, err := os.Open(path)
	if err != nil {
		c.T.Fatalf("öffne %s: %v", path, err)
	}
	defer file.Close()
	buffer := make([]byte, 32)
	n, err := file.Read(buffer)
	if n == 0 {
		c.T.Fatalf("lese %s: %v", path, err)
	}
	return acc.Int(acc.DecodeAny(c, strings.TrimSpace(string(buffer[:n]))))
}

// vdChecks liefert die Checks des Tickets.
func vdChecks(c *acc.Case, tid string) map[string]any {
	out := acc.Obj(c.Ticket(tid), "checks")
	if out == nil {
		return map[string]any{}
	}
	return out
}

func TestVerifyDetach_sigterm_am_aufrufer_beendet_den_lauf_nicht(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows kennt kein SIGTERM an Prozesse; terminate() liefert Exit 1")
	}
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	started, release := vdSlowVerify(t, c, worktree)
	caller := c.Start("verify", tid)
	defer caller.Kill()
	c.True(c.WaitFor(func() bool { return acc.Exists(started) }, 30*time.Second), "Lauf startete nicht")
	c.True(c.WaitFor(func() bool { return len(vdRuns(c, tid)) > 0 }, 10*time.Second), "Lauf fehlt")
	rows := vdRuns(c, tid)
	c.Equal("running", acc.Str(rows[len(rows)-1], "state"))

	c.True(caller.Signal(portTermSignal()) == nil, "SIGTERM fehlgeschlagen")
	result := caller.Wait(t)
	c.Equal(-portTermNumber(), result.Code)
	c.Equal(portTermNumber(), result.Signal)
	c.Equal("running", vdLastState(c, tid))

	vdRelease(release)
	c.True(c.WaitFor(func() bool { return vdFinalRun(c, tid) != nil }, 60*time.Second), "Lauf endete nicht")
	final := vdFinalRun(c, tid)
	c.Equal("pass", acc.Str(final, "state"))
	c.Equal("", acc.Str(final, "reason"))
	c.Equal([]string{"pass"}, vdStepStates(c, acc.Int(final, "id")))

	c.True(c.WaitFor(func() bool {
		return acc.Int(vdChecks(c, tid), "run_id") == acc.Int(final, "id")
	}, 30*time.Second), "Checks wurden nicht geschrieben")
	c.Equal("pass", acc.Str(vdChecks(c, tid), "state"))
	c.NotContains(acc.Str(final, "reason"), "verwaister Lauf")
}

func TestVerifyDetach_zweites_verify_wartet_auf_denselben_lauf(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	started, release := vdSlowVerify(t, c, worktree)
	first := c.Start("verify", tid)
	defer first.Kill()
	second := c.Start("verify", tid)
	defer second.Kill()
	c.True(c.WaitFor(func() bool { return acc.Exists(started) }, 30*time.Second), "Lauf startete nicht")
	c.True(c.WaitFor(func() bool { return len(vdRuns(c, tid)) > 0 }, 10*time.Second), "Lauf fehlt")
	rows := vdRuns(c, tid)
	runID := acc.Int(rows[len(rows)-1], "id")
	c.Equal("running", acc.Str(rows[len(rows)-1], "state"))

	attached := c.WaitFor(func() bool {
		text := second.Errors()
		return strings.Contains(text, "läuft bereits") ||
			strings.Contains(text, "Lauf #"+itoa(runID))
	}, 30*time.Second)
	c.True(attached, "Zweiter Aufruf nahm den Lauf nicht wieder auf\nstdout:\n%s\nstderr:\n%s\nläufe: %v",
		second.Output(), second.Errors(), vdRuns(c, tid))

	// Beide Aufrufer nennen den Lauf: Wer ihn startet, meldet ihn genauso wie
	// der Wartende; keiner darf bis zum Ergebnis stumm warten.
	both := c.WaitFor(func() bool {
		return strings.Contains(first.Errors(), "Lauf #"+itoa(runID)) &&
			strings.Contains(second.Errors(), "Lauf #"+itoa(runID))
	}, 30*time.Second)
	c.True(both, "Nicht beide Aufrufe nannten den Lauf\nfirst stderr:\n%s\nsecond stderr:\n%s",
		first.Errors(), second.Errors())

	// Solange der erste Lauf lebt, entsteht kein zweiter für denselben Stand.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.Equal(1, len(vdRuns(c, tid)))
		if runtime.GOOS != "windows" {
			c.True(previewProcessRunning(second.PID()), "Zweiter Aufruf endete zu früh")
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.Equal("running", vdLastState(c, tid))

	vdRelease(release)
	firstResult := first.Wait(t)
	secondResult := second.Wait(t)
	c.True(firstResult.Code == 0, "Exit %d\n%s", firstResult.Code, firstResult.Stderr)
	c.True(secondResult.Code == 0, "Exit %d\n%s", secondResult.Code, secondResult.Stderr)
	c.Contains(firstResult.Stdout, "Lauf #"+itoa(runID))
	c.Contains(secondResult.Stdout, "Lauf #"+itoa(runID))
	c.Contains(secondResult.Stdout, "checks pass")
	c.Equal(1, len(vdRuns(c, tid)))
	c.Equal("pass", vdLastState(c, tid))
	c.Equal(runID, acc.Int(vdChecks(c, tid), "run_id"))
	c.Equal("pass", acc.Str(vdChecks(c, tid), "state"))
}

func TestVerifyDetach_getoeteter_lauf_bleibt_ein_abbruch(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	started, release := vdSlowVerify(t, c, worktree)
	caller := c.Start("verify", tid)
	defer caller.Kill()
	c.True(c.WaitFor(func() bool { return acc.Exists(started) }, 30*time.Second), "Lauf startete nicht")
	c.True(c.WaitFor(func() bool { return len(vdRuns(c, tid)) > 0 }, 10*time.Second), "Lauf fehlt")
	rows := vdRuns(c, tid)
	runID := acc.Int(rows[len(rows)-1], "id")
	lock := filepath.Join(c.Home, "verify-runs", "run-"+itoa(runID)+".lock")
	c.True(c.WaitFor(func() bool { return acc.Exists(lock) }, 30*time.Second), "Sperrdatei fehlt")
	owner := vdLockOwner(c, lock)
	c.True(owner > 0, "Besitzer unlesbar")
	c.True(portKillHard(owner), "Laufprozess ließ sich nicht beenden")

	result := caller.Wait(t)
	c.True(result.Code == 1, "Exit %d\n%s", result.Code, result.Stderr)
	c.Contains(result.Stdout, "checks fail")
	final := vdRuns(c, tid)
	c.Equal("fail", acc.Str(final[len(final)-1], "state"))
	c.Contains(acc.Str(final[len(final)-1], "reason"), "verwaister Lauf")
	c.Equal("fail", acc.Str(vdChecks(c, tid), "state"))
	vdRelease(release)
}
