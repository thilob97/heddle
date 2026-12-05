package acceptance_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// TestTui_startet_heddle_tui_neben_heddle legt ein Fake-heddle-tui neben die
// kopierte heddle-Binary und prüft Argumentweitergabe samt HEDDLE_BIN.
func TestTui_startet_heddle_tui_neben_heddle(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Shell-Fake ist nur unter Unix ausführbar")
	}
	c := acc.NewCase(t)
	binary, link := c.HomebrewBinary()
	fake := filepath.Join(filepath.Dir(binary), "heddle-tui")
	c.WriteShellProgram(fake, "#!/bin/sh\n"+
		"printf 'args=%s\\n' \"$*\"\n"+
		"printf 'bin=%s\\n' \"$HEDDLE_BIN\"\n")

	result := c.ExecOK(link, nil, c.Tmp, "tui", "-h", "--from", "ich")
	c.Contains(result.Stdout, "args=-h --from ich\n")
	c.Contains(result.Stdout, "bin="+binary+"\n")
}

// TestTui_meldet_fehlende_installation prüft Exit-Code 1 und den
// Installations-Einzeiler, wenn heddle-tui nirgends liegt.
func TestTui_meldet_fehlende_installation(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.FailEnv(map[string]string{
		"HEDDLE_TUI": c.Path("fehlt", "heddle-tui"),
		"PATH":       c.Bin,
	}, "tui")

	c.Equal(1, result.Code)
	c.Contains(result.Stderr, "Fehler: heddle-tui ist nicht installiert. Installieren: ")
	c.Contains(result.Stderr, "https://raw.githubusercontent.com/thilob97/heddle-tui/main/install")
	if runtime.GOOS == "windows" {
		c.Contains(result.Stderr, "install.ps1")
	} else {
		c.Contains(result.Stderr, "install.sh")
	}
	if strings.Contains(result.Stderr, "unbekannte Option") {
		t.Fatalf("Argumente wurden geprüft statt weitergegeben: %s", result.Stderr)
	}
}
