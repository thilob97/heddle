// Unlesbare oder kaputte Workflow-Dateien sind Bedienfehler vor jedem
// Schreiben.
package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlowAddMeldetKaputteDatei(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workflow.json")
	if err := os.WriteFile(path, []byte("{kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := cmdFlow([]string{"add", path}, Env{Stdout: io.Discard, Stderr: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "kein gültiges JSON") {
		t.Fatalf("flow add mit kaputter Datei = %v, will JSON-Fehler", err)
	}
}

func TestFlowAddMeldetFehlendeDatei(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gibtsnicht.json")
	err := cmdFlow([]string{"add", path}, Env{Stdout: io.Discard, Stderr: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "nicht lesbar") {
		t.Fatalf("flow add ohne Datei = %v, will Lesefehler", err)
	}
}
