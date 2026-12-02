package tui

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAktionsargumente(t *testing.T) {
	cases := []struct {
		name     string
		action   Action
		args     string
		useActor bool
	}{
		{"comment", CommentAction("T-1", "hallo welt"), "comment T-1 --from mira -- hallo welt", true},
		{"comment mit minus", CommentAction("T-1", "-wichtig"), "comment T-1 --from mira -- -wichtig", true},
		{"status", StatusAction("T-1", "doing"), "status T-1 doing --from mira", true},
		{"assign", AssignAction("T-1", "zap"), "assign T-1 zap --from mira", true},
		{"accept", AcceptAction("T-1"), "accept T-1", false},
		{"reject", RejectAction("T-1", "bitte neu"), "reject T-1 -- bitte neu", false},
		{"drop", DropAction("T-1", "unnötig"), "drop T-1 --from mira -- unnötig", true},
		{"verify", VerifyAction("T-1"), "verify T-1 --from mira", true},
		{"dispatch", DispatchAction("T-1", "zap"), "dispatch T-1 --agent zap --from mira", true},
		{"wake", WakeAction("T-1", "zap", "bitte"), "wake T-1 zap --from mira -- bitte", true},
		{"new", NewAction("Ein Satz", "/tmp/repo"), "new --repo /tmp/repo --from mira -- Ein Satz", true},
		{"decide list", DecideAction("list", "T-1", ""), "decide list", false},
		{"decide propose", DecideAction("propose", "T-1", "X"), "decide propose T-1 --from mira -- X", true},
		{"lesson", LessonAction("confirm", "T-1", "p1"), "lesson confirm T-1 --from mira -- p1", true},
		{"autopilot", AutopilotAction("stop"), "autopilot stop", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.Join(tc.action.CommandArgs("mira"), " "); got != tc.args {
				t.Fatalf("Args = %q, will %q", got, tc.args)
			}
			if tc.action.UseActor != tc.useActor {
				t.Fatalf("UseActor = %v, will %v", tc.action.UseActor, tc.useActor)
			}
			if tc.action.Label == "" {
				t.Fatal("Label fehlt")
			}
		})
	}
	if AcceptAction("T-1").Timeout != DefaultLongTimeout {
		t.Fatal("accept sollte das lange Zeitlimit haben")
	}
	if VerifyAction("T-1").Timeout != DefaultLongTimeout {
		t.Fatal("verify sollte das lange Zeitlimit haben")
	}
}

func TestRunnerFängtAusgabeUndAkteurAb(t *testing.T) {
	runner := &Runner{
		Bin:     os.Args[0],
		Prefix:  []string{"-test.run=TestRunnerHelperProcess", "--"},
		Actor:   "mira",
		Env:     append(os.Environ(), "TUI_RUNNER_HELPER=1"),
		Timeout: time.Second,
	}
	result := runner.Run(context.Background(), CommentAction("T-1", "hallo welt"))
	if !result.OK() {
		t.Fatalf("Runner: %v (%s)", result.Err, result.Stderr)
	}
	want := "comment|T-1|--from|mira|--|hallo welt"
	if !strings.Contains(result.Stdout, want) {
		t.Fatalf("Stdout = %q, will %q", result.Stdout, want)
	}
	if result.Message() != "ARGS:"+want {
		t.Fatalf("Message = %q", result.Message())
	}
}

func TestRunnerFehlerUndExitCode(t *testing.T) {
	runner := &Runner{
		Bin:     os.Args[0],
		Prefix:  []string{"-test.run=TestRunnerHelperProcess", "--"},
		Env:     append(os.Environ(), "TUI_RUNNER_HELPER=1", "TUI_RUNNER_CODE=3", "TUI_RUNNER_STDERR=kaputt"),
		Timeout: time.Second,
	}
	result := runner.Run(context.Background(), StatusAction("T-1", "todo"))
	if result.OK() {
		t.Fatal("Runner sollte scheitern")
	}
	if result.ExitCode != 3 {
		t.Fatalf("ExitCode = %d", result.ExitCode)
	}
	if result.Message() != "kaputt" {
		t.Fatalf("Message = %q", result.Message())
	}
}

func TestRunnerZeitlimit(t *testing.T) {
	runner := &Runner{
		Bin:     os.Args[0],
		Prefix:  []string{"-test.run=TestRunnerHelperProcess", "--"},
		Env:     append(os.Environ(), "TUI_RUNNER_HELPER=1", "TUI_RUNNER_SLEEP=2s"),
		Timeout: 100 * time.Millisecond,
	}
	started := time.Now()
	result := runner.Run(context.Background(), StatusAction("T-1", "todo"))
	if result.OK() {
		t.Fatal("Runner sollte in das Zeitlimit laufen")
	}
	if !strings.Contains(result.Err.Error(), "Zeitüberschreitung") {
		t.Fatalf("Fehler = %v", result.Err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("Abbruch dauerte %s", elapsed)
	}
}

// TestRunnerHelperProcess ist das Ziel des Testbinary-Aufrufs. Er gibt die
// Argumente nach `--` aus oder simuliert Fehler und Laufzeit.
func TestRunnerHelperProcess(t *testing.T) {
	if os.Getenv("TUI_RUNNER_HELPER") != "1" {
		return
	}
	args := os.Args
	for index, arg := range args {
		if arg == "--" {
			args = args[index+1:]
			break
		}
	}
	if code := os.Getenv("TUI_RUNNER_CODE"); code != "" {
		value, _ := strconv.Atoi(code)
		os.Stderr.WriteString(os.Getenv("TUI_RUNNER_STDERR") + "\n")
		os.Exit(value)
	}
	if wait := os.Getenv("TUI_RUNNER_SLEEP"); wait != "" {
		duration, _ := time.ParseDuration(wait)
		time.Sleep(duration)
		os.Exit(0)
	}
	os.Stdout.WriteString("ARGS:" + strings.Join(args, "|") + "\n")
	os.Exit(0)
}
