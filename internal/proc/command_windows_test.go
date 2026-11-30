//go:build windows

package proc

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// writeStubBatch legt ein Batchskript ab, das den Hilfsprozess der
// Testbinärdatei aufruft (Neustart über -test.run=TestHelperProcess).
func writeStubBatch(t *testing.T, dir, name string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body := "@echo off\r\n" +
		"set GO_WANT_HELPER_PROCESS=1\r\n" +
		"\"" + exe + "\" -test.run=TestHelperProcess -- issue view 5\r\n" +
		"exit /b %ERRORLEVEL%\r\n"
	if err := os.WriteFile(filepath.Join(dir, name+".cmd"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommandBatchStubDetach(t *testing.T) {
	dir := t.TempDir()
	writeStubBatch(t, dir, "probe3")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe3", true)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

func TestCommandBatchStubNoDetach(t *testing.T) {
	dir := t.TempDir()
	writeStubBatch(t, dir, "probe4")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out := runProbe(t, "probe4", false)
	if strings.TrimSpace(out) != `{"ok": true}` {
		t.Fatalf("out=%q", out)
	}
}

// TestHelperProcess ist kein eigenständiger Test: Der Elternprozess startet
// die Testbinärdatei mit -test.run=TestHelperProcess neu und nutzt sie als
// Stub. `echo-args` gibt die Argumente nach `--` als JSON-Liste aus, sonst
// kommt die feste Erfolgsantwort.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := helperArgs(os.Args)
	if len(args) > 0 && args[0] == "echo-args" {
		out, err := json.Marshal(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(string(out))
		os.Exit(0)
	}
	fmt.Println(`{"ok": true}`)
	os.Exit(0)
}

// helperArgs liefert die Argumente hinter dem ersten `--`.
func helperArgs(argv []string) []string {
	for i, arg := range argv {
		if arg == "--" {
			return argv[i+1:]
		}
	}
	return nil
}

func TestDirektMehrzeiligesArgument(t *testing.T) {
	// Der Aufrufer startet den Stub direkt (ohne cmd.exe); so
	// bleibt ein mehrzeiliges Argument unverändert.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := "Fertig\n\n## Checks\n- grün"
	var out bytes.Buffer
	cmd := exec.Command(exe, "-test.run=TestHelperProcess", "--", "echo-args", want)
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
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
