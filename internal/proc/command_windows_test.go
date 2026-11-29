//go:build windows

package proc

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeBatch(t *testing.T, dir, name string) {
	t.Helper()
	body := "@echo off\r\necho {\"ok\": true}\r\nexit /b 0\r\n"
	if err := os.WriteFile(filepath.Join(dir, name+".cmd"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runProbe(t *testing.T, name string, detach bool) string {
	t.Helper()
	cmd := Command(name)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if detach {
		Detach(cmd)
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("run %s: %v (out=%q)", name, err, out.String())
	}
	return out.String()
}

func TestCommandBatchWithoutDetach(t *testing.T) {
	dir := t.TempDir()
	writeBatch(t, dir, "probe1")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe1", false)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

func TestCommandBatchWithDetach(t *testing.T) {
	dir := t.TempDir()
	writeBatch(t, dir, "probe2")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe2", true)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

func writePythonBatch(t *testing.T, dir, name string) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		python, err = exec.LookPath("python3")
	}
	if err != nil {
		t.Skip("python fehlt")
	}
	script := "import json\nprint(json.dumps({\"ok\": True}))\n"
	if err := os.WriteFile(filepath.Join(dir, name+".py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	body := "@echo off\r\n\"" + python + "\" \"%~dp0" + name + ".py\" issue view 5\r\nexit /b %ERRORLEVEL%\r\n"
	if err := os.WriteFile(filepath.Join(dir, name+".cmd"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommandBatchPythonDetach(t *testing.T) {
	dir := t.TempDir()
	writePythonBatch(t, dir, "probe3")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe3", true)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

func TestCommandBatchPythonNoDetach(t *testing.T) {
	dir := t.TempDir()
	writePythonBatch(t, dir, "probe4")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe4", false)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

func TestPythonDirektMehrzeiligesArgument(t *testing.T) {
	// Der Starter der Abnahmesuite ruft Python direkt (ohne cmd.exe); so
	// bleibt ein mehrzeiliges Argument unverändert.
	python, err := exec.LookPath("python")
	if err != nil {
		python, err = exec.LookPath("python3")
	}
	if err != nil {
		t.Skip("python fehlt")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "probe7.py")
	if err := os.WriteFile(script, []byte("import json, sys\nprint(json.dumps(sys.argv[1:]))\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "Fertig\n\n## Checks\n- grün"
	var out bytes.Buffer
	cmd := exec.Command(python, script, want)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v (out=%q)", err, out.String())
	}
	var got []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &got); err != nil {
		t.Fatalf("kein JSON: %v (out=%q)", err, out.String())
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("argv=%q", got)
	}
}
