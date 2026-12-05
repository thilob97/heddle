package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestCmdTUIStartetFakeNebenHeddle legt ein ausführbares heddle-tui neben
// heddle und prüft, dass alle Argumente ankommen und HEDDLE_BIN auf das
// laufende Programm zeigt.
func TestCmdTUIStartetFakeNebenHeddle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Shell-Fake ist nur unter Unix ausführbar")
	}
	dir := t.TempDir()
	self := filepath.Join(dir, "heddle")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "heddle-tui")
	script := "#!/bin/sh\nprintf 'args=%s\\n' \"$*\"\nprintf 'bin=%s\\n' \"$HEDDLE_BIN\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	originalExecutable, originalRun := tuiExecutable, tuiRun
	t.Cleanup(func() { tuiExecutable, tuiRun = originalExecutable, originalRun })
	tuiExecutable = func() string { return self }
	var stdout bytes.Buffer
	tuiRun = func(path string, args, environ []string, _ Env) error {
		command := exec.Command(path, args...)
		command.Env = environ
		command.Stdout = &stdout
		command.Stderr = &stdout
		return command.Run()
	}

	if err := cmdTUI([]string{"-h", "--from", "ich"}, Env{}); err != nil {
		t.Fatalf("cmdTUI: %v", err)
	}
	out := stdout.String()
	if !strings.Contains(out, "args=-h --from ich\n") {
		t.Fatalf("Argumente nicht weitergegeben: %q", out)
	}
	if !strings.Contains(out, "bin="+self+"\n") {
		t.Fatalf("HEDDLE_BIN fehlt oder falsch: %q", out)
	}
}

// TestCmdTUIMeldetFehlendeInstallation prüft die Meldung samt Installations-
// Einzeiler, wenn weder HEDDLE_TUI noch ein Suchort heddle-tui hat.
func TestCmdTUIMeldetFehlendeInstallation(t *testing.T) {
	t.Setenv("HEDDLE_TUI", filepath.Join(t.TempDir(), "fehlt"))
	err := cmdTUI(nil, Env{})
	var user UserError
	if !errors.As(err, &user) {
		t.Fatalf("cmdTUI = %v, will UserError", err)
	}
	if user.Msg != installTUIHint() {
		t.Fatalf("Meldung = %q, will %q", user.Msg, installTUIHint())
	}
	if !strings.Contains(user.Msg, "heddle-tui ist nicht installiert") {
		t.Fatalf("Meldung ohne Hinweis: %q", user.Msg)
	}
}

// TestTUISuchtNebenHeddleVorPATH prüft die Reihenfolge: ein Programm neben
// heddle gewinnt gegen eines im PATH.
func TestTUISuchtNebenHeddleVorPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Dateirechte und Programmsuffix unterscheiden sich")
	}
	near, pathDir := t.TempDir(), t.TempDir()
	self := filepath.Join(near, "heddle")
	nearTUI := filepath.Join(near, "heddle-tui")
	pathTUI := filepath.Join(pathDir, "heddle-tui")
	for _, path := range []string{self, nearTUI, pathTUI} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HEDDLE_TUI", "")
	t.Setenv("PATH", pathDir)
	originalLookPath := tuiLookPath
	t.Cleanup(func() { tuiLookPath = originalLookPath })
	tuiLookPath = exec.LookPath

	got, ok := findHeddleTUI(self)
	if !ok || got != nearTUI {
		t.Fatalf("findHeddleTUI = %q, %v; will %q", got, ok, nearTUI)
	}
}
