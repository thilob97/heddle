package toolpath

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// isolate lenkt HOME und die Konfigurationsdatei in einen Temp-Ordner und
// ersetzt die Nähte. Die Rückgabe stellt alles wieder her.
func isolate(t *testing.T) (home string, restore func()) {
	t.Helper()
	home = t.TempDir()
	config := filepath.Join(home, "config.toml")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HEDDLE_CONFIG", config)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("HEDDLE_HC", "")
	t.Setenv("HEDDLE_HERDR_APP", "")

	oldExecutable, oldLookPath, oldHome := executableFn, lookPathFn, homeDirFn
	executableFn = func() string { return filepath.Join(home, "bin", "heddle") }
	lookPathFn = func(name string) (string, error) {
		return filepath.Join("/pfad", name), nil
	}
	homeDirFn = func() (string, error) { return home, nil }
	return home, func() {
		executableFn, lookPathFn, homeDirFn = oldExecutable, oldLookPath, oldHome
	}
}

// writeProgram legt ein ausführbares Programm an.
func writeProgram(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestCandidatesReihenfolge hält die Suchreihenfolge fest: HEDDLE_HC, neben
// heddle, ~/.local/bin, /opt/homebrew/bin, /usr/local/bin, PATH.
func TestCandidatesReihenfolge(t *testing.T) {
	home, restore := isolate(t)
	defer restore()
	t.Setenv("HEDDLE_HC", "~/werkzeuge/hc")

	want := []string{
		filepath.Join(home, "werkzeuge", "hc"),
		filepath.Join(home, "bin", "hc"),
		filepath.Join(home, ".local", "bin", "hc"),
		"/opt/homebrew/bin/hc",
		"/usr/local/bin/hc",
		filepath.Join("/pfad", "hc"),
	}
	got := Candidates(Hc)
	if len(got) != len(want) {
		t.Fatalf("Candidates = %v, will %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("Candidates[%d] = %q, will %q (alle: %v)", index, got[index], want[index], got)
		}
	}
}

// TestFindNimmtErsteAusfuehrbareDatei prüft Vorrang und Überspringen nicht
// ausführbarer Kandidaten.
func TestFindNimmtErsteAusfuehrbareDatei(t *testing.T) {
	home, restore := isolate(t)
	defer restore()

	if _, ok := Find(Hc); ok {
		t.Fatal("ohne Dateien darf Find nichts liefern")
	}
	// Neben heddle liegt eine Datei ohne Ausführungsrecht: überspringen.
	nextTo := filepath.Join(home, "bin", "hc")
	if err := os.MkdirAll(filepath.Dir(nextTo), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nextTo, []byte("kein Programm\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	local := writeProgram(t, filepath.Join(home, ".local", "bin", "hc"))
	if got, ok := Find(Hc); !ok || got != local {
		t.Fatalf("Find = %q, %v; will %q", got, ok, local)
	}

	explicit := writeProgram(t, filepath.Join(home, "werkzeuge", "hc"))
	t.Setenv("HEDDLE_HC", explicit)
	if got, ok := Find(Hc); !ok || got != explicit {
		t.Fatalf("HEDDLE_HC muss vorn stehen: %q, %v", got, ok)
	}
}

// TestResolveNimmtKonfigurationsdatei: der Schlüssel `hc` wirkt wie die
// Umgebungsvariable.
func TestResolveNimmtKonfigurationsdatei(t *testing.T) {
	home, restore := isolate(t)
	defer restore()
	config := os.Getenv("HEDDLE_CONFIG")
	explicit := writeProgram(t, filepath.Join(home, "aus-datei", "hc"))
	if err := os.WriteFile(config, []byte("hc = \""+explicit+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Resolve(Hc); got != explicit {
		t.Fatalf("Resolve = %q, will %q", got, explicit)
	}
}

// TestHerdrAppEigenerSchluessel: herdr-app nutzt HEDDLE_HERDR_APP und die
// übrigen Orte.
func TestHerdrAppEigenerSchluessel(t *testing.T) {
	home, restore := isolate(t)
	defer restore()
	explicit := writeProgram(t, filepath.Join(home, "werkzeuge", "herdr-app"))
	t.Setenv("HEDDLE_HERDR_APP", explicit)
	if got, ok := Find(HerdrApp); !ok || got != explicit {
		t.Fatalf("Find(herdr-app) = %q, %v", got, ok)
	}
	t.Setenv("HEDDLE_HERDR_APP", "")
	local := writeProgram(t, filepath.Join(home, ".local", "bin", "herdr-app"))
	if got, ok := Find(HerdrApp); !ok || got != local {
		t.Fatalf("Find(herdr-app) = %q, %v, will %q", got, ok, local)
	}
}

// TestNotFoundNenntSuchorte hält die ehrliche Meldung fest.
func TestNotFoundNenntSuchorte(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Pfadtexte sind Unix")
	}
	message := NotFound(Hc)
	for _, want := range []string{"hc nicht gefunden", "HEDDLE_HC", "~/.local/bin", "PATH"} {
		if !strings.Contains(message, want) {
			t.Fatalf("NotFound = %q, enthält %q nicht", message, want)
		}
	}
	if strings.Contains(NotFound(HerdrApp), "HEDDLE_HC") {
		t.Fatal("herdr-app darf nicht HEDDLE_HC nennen")
	}
}
