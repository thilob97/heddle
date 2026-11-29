package ops

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTaskRunWaehltFensterlosenStarter deckt die Wahl der Task-Befehlszeile ab:
// heddlew.exe neben heddle.exe, sonst heddle.exe selbst, mit Anführungszeichen
// nur bei Leerraum.
func TestTaskRunWaehltFensterlosenStarter(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "heddle.exe")
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := taskRunFor(program), program+" tick"; got != want {
		t.Fatalf("ohne Launcher: %q, will %q", got, want)
	}
	launcher := filepath.Join(dir, launcherName)
	if err := os.WriteFile(launcher, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := taskRunFor(program), launcher+" tick"; got != want {
		t.Fatalf("mit Launcher: %q, will %q", got, want)
	}
}

// TestTaskRunQuotetLeerraum: Installationsordner können Leerzeichen enthalten.
func TestTaskRunQuotetLeerraum(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mit leer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "heddle.exe")
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := taskRunFor(program), `"`+program+`" tick`; got != want {
		t.Fatalf("taskRunFor = %q, will %q", got, want)
	}
}

// TestTaskRunIgnoriertVerzeichnis: Liegt ein Ordner namens heddlew.exe daneben,
// zählt er nicht als Starter.
func TestTaskRunIgnoriertVerzeichnis(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "heddle.exe")
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, launcherName), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := taskRunFor(program), program+" tick"; got != want {
		t.Fatalf("taskRunFor = %q, will %q", got, want)
	}
}
