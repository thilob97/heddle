package cli

import (
	"bytes"
	"strings"
	"testing"
)

// TestRunHilfeUndFehlerNativ: Hilfe und Bedienfehler entscheidet cliparse
// anhand des Kommandobaums.
func TestRunHilfeUndFehlerNativ(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	var stdout, stderr bytes.Buffer
	env := Env{Stdout: &stdout, Stderr: &stderr}

	if code := Run([]string{"--help"}, env); code != 0 {
		t.Fatalf("--help: Exit %d, stderr %q", code, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "Aufruf: heddle [-h] BEFEHL ...\n") ||
		!strings.Contains(stdout.String(), "Befehle:") {
		t.Fatalf("--help: unerwartete Ausgabe %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("--help: stderr %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"team", "-h"}, env); code != 0 {
		t.Fatalf("team -h: Exit %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Aufruf: heddle team [-h] AKTION ...") {
		t.Fatalf("team -h: unerwartete Ausgabe %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run(nil, env); code != 2 {
		t.Fatalf("ohne Argumente: Exit %d", code)
	}
	want := "Aufruf: heddle [-h] BEFEHL ...\nFehler: fehlende Argumente: BEFEHL\n"
	if stderr.String() != want || stdout.Len() != 0 {
		t.Fatalf("ohne Argumente: stderr %q, stdout %q", stderr.String(), stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"list", "--status"}, env); code != 2 {
		t.Fatalf("list --status: Exit %d", code)
	}
	if !strings.Contains(stderr.String(), "Fehler: Argument --status: erwartet einen Wert\n") {
		t.Fatalf("list --status: stderr %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"list", "--stat", "doing"}, env); code != 2 {
		t.Fatalf("list --stat: Exit %d", code)
	}
	if !strings.Contains(stderr.String(), "Fehler: unbekannte Option: --stat\n") {
		t.Fatalf("list --stat: stderr %q", stderr.String())
	}
}

// TestNormalizeWakeOptionenVorPositionals: wie cli._normalize_argv muss der
// optionale TEXT auch hinter Optionen beim Positional landen.
func TestNormalizeWakeOptionenVorPositionals(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"wake", "T-1", "zap", "--from", "mensch", "hallo welt"},
			"wake --from mensch T-1 zap hallo welt"},
		{[]string{"wake", "T-1", "zap", "--from", "mensch", "--", "-wichtig"},
			"wake --from mensch T-1 zap -- -wichtig"},
		{[]string{"wake", "T-1", "zap", "--from=mensch", "text"},
			"wake --from=mensch T-1 zap text"},
	}
	for _, item := range cases {
		got := strings.Join(normalizeArgv(item.argv), " ")
		if got != item.want {
			t.Errorf("normalizeArgv(%q) = %q, will %q", item.argv, got, item.want)
		}
	}
}
