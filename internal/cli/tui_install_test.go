package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestTUIInstallBautDenInstallerAufruf hält beide Plattformen fest.
func TestTUIInstallBautDenInstallerAufruf(t *testing.T) {
	unix := tuiInstallCommand("linux", "/home/ich/.local/bin")
	want := []string{"/bin/sh", "-c", `curl -fsSL "$1" | sh -s -- --dir "$2"`, "sh",
		"https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.sh", "/home/ich/.local/bin"}
	if !reflect.DeepEqual(unix, want) {
		t.Fatalf("unix = %q", unix)
	}
	windows := tuiInstallCommand("windows", `C:\Users\O'Neil\bin`)
	if windows[0] != "powershell.exe" || !strings.Contains(windows[len(windows)-1], `-Dir 'C:\Users\O''Neil\bin'`) ||
		!strings.Contains(windows[len(windows)-1], "heddle-tui/main/install.ps1") {
		t.Fatalf("windows = %q", windows)
	}
}

// TestTUIInstallLegtNebenHeddleAb: ohne vorhandenes heddle-tui landet es im
// Ordner von heddle; Homebrew bekommt den brew-Befehl statt eines Downloads.
func TestTUIInstallLegtNebenHeddleAb(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HEDDLE_TUI", filepath.Join(dir, "fehlt"))
	self := filepath.Join(dir, "heddle")
	originalExecutable, originalInstall := tuiExecutable, tuiInstallRun
	t.Cleanup(func() { tuiExecutable, tuiInstallRun = originalExecutable, originalInstall })
	tuiExecutable = func() string { return self }
	var got []string
	tuiInstallRun = func(command []string, _ Env) error { got = command; return nil }
	var stderr bytes.Buffer
	if err := cmdTUI([]string{"--install"}, Env{Stderr: &stderr}); err != nil {
		t.Fatalf("cmdTUI --install: %v", err)
	}
	if got[len(got)-1] != dir && !strings.Contains(got[len(got)-1], dir) {
		t.Fatalf("Zielordner fehlt: %q", got)
	}
	if !strings.Contains(stderr.String(), "heddle-tui wird nach "+dir) {
		t.Fatalf("Hinweis fehlt: %q", stderr.String())
	}

	tuiExecutable = func() string { return "/opt/homebrew/Cellar/heddle/0.9.0/bin/heddle" }
	got = nil
	err := cmdTUI([]string{"--install"}, Env{Stderr: &stderr})
	if err == nil || !strings.Contains(err.Error(), "brew install thilob97/heddle/heddle-tui") || got != nil {
		t.Fatalf("Homebrew: err=%v, Aufruf=%q", err, got)
	}
}

// TestTUIVerlangtUnterWindowsExe: eine Datei ohne .exe zählt unter Windows
// nicht als heddle-tui, auch nicht über HEDDLE_TUI.
func TestTUIVerlangtUnterWindowsExe(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("nur unter Windows")
	}
	dir := t.TempDir()
	plain := filepath.Join(dir, "heddle-tui")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isTUIExecutable(plain) {
		t.Fatal("Datei ohne .exe gilt als ausführbar")
	}
	exe := filepath.Join(dir, "heddle-tui.EXE")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isTUIExecutable(exe) {
		t.Fatal(".EXE wird nicht erkannt")
	}
}
