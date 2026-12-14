//go:build windows

package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestRunTUIProcessReichtExitCodeWeiter: Unter Windows läuft heddle-tui als
// Kindprozess; sein Exit-Code muss als ExitError ankommen.
func TestRunTUIProcessReichtExitCodeWeiter(t *testing.T) {
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	var out bytes.Buffer
	err := runTUIProcess(cmd, []string{"/c", "echo da& exit 2"}, os.Environ(), Env{Stdout: &out, Stderr: &out})
	var exit ExitError
	if !errors.As(err, &exit) || exit.Code != 2 {
		t.Fatalf("runTUIProcess = %v, will ExitError{2}", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("da")) {
		t.Fatalf("Ausgabe nicht durchgereicht: %q", out.String())
	}
	if err := runTUIProcess(cmd, []string{"/c", "exit 0"}, os.Environ(), Env{Stdout: &out, Stderr: &out}); err != nil {
		t.Fatalf("Exit 0 = %v", err)
	}
}
