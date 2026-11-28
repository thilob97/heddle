// Unlesbare oder kaputte Workflow-Dateien gehen vor jedem Schreiben an die
// Python-CLI, damit deren OSError-/JSONDecodeError-Wortlaut erscheint.
package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func TestFlowAddDelegiertKaputteDatei(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workflow.json")
	if err := os.WriteFile(path, []byte("{kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := cmdFlow([]string{"add", path}, Env{Stdout: io.Discard, Stderr: io.Discard})
	if !errors.Is(err, store.ErrDelegate) {
		t.Fatalf("flow add mit kaputter Datei = %v, will ErrDelegate", err)
	}
}

func TestFlowAddDelegiertFehlendeDatei(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gibtsnicht.json")
	err := cmdFlow([]string{"add", path}, Env{Stdout: io.Discard, Stderr: io.Discard})
	if !errors.Is(err, store.ErrDelegate) {
		t.Fatalf("flow add ohne Datei = %v, will ErrDelegate", err)
	}
}
