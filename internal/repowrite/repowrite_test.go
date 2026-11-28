// Tests der Pfad- und Namensprüfungen aus fablib.repos.
package repowrite

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddPathPrueftPfade(t *testing.T) {
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := addPath("", false); err == nil || err.Error() != "Repo-Pfad ist leer" {
		t.Fatalf("leerer Pfad = %v", err)
	}
	if _, err := addPath("/", true); err == nil ||
		!strings.Contains(err.Error(), "hat keinen Ordnernamen") {
		t.Fatalf("Wurzel = %v", err)
	}
	if _, err := addPath(filepath.Join(root, "fehlt", "x"), true); err == nil ||
		!strings.Contains(err.Error(), "Überordner gibt es nicht") {
		t.Fatalf("fehlender Überordner = %v", err)
	}

	// --new löst den vorhandenen Überordner auf und behält den neuen Namen.
	newPath, err := addPath(filepath.Join(root, "neues-repo"), true)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved, "neues-repo"); newPath != want {
		t.Fatalf("Pfad = %q, will %q", newPath, want)
	}

	// Ein bestehender Ordner wird ohne --new vollständig aufgelöst.
	created := filepath.Join(root, "vorhanden")
	if err := os.MkdirAll(created, 0o777); err != nil {
		t.Fatal(err)
	}
	existing, err := addPath(created, false)
	if err != nil || existing != filepath.Join(resolved, "vorhanden") {
		t.Fatalf("vorhanden = %q, %v", existing, err)
	}

	// Eine Datei am Zielort lehnt --new ab.
	file := filepath.Join(root, "datei.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := addPath(file, true); err == nil || !strings.Contains(err.Error(), "ist kein Ordner") {
		t.Fatalf("Datei = %v", err)
	}
}

func TestKnowledgeNamePrueftNamen(t *testing.T) {
	for _, name := range []string{"x.pdf", "handbuch.md", "a b.txt"} {
		got, err := knowledgeName(" " + name + " ")
		if err != nil || got != name {
			t.Fatalf("%q = %q, %v", name, got, err)
		}
	}
	cases := map[string]string{
		"":        "darf nicht leer sein",
		"   ":     "darf nicht leer sein",
		"a/b.pdf": "keine Pfadtrenner",
		`a\b.pdf`: "keine Pfadtrenner",
		"a..pdf":  "kein „..“",
		".geheim": "nicht mit einem Punkt",
	}
	for name, want := range cases {
		if _, err := knowledgeName(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q = %v, will %q", name, err, want)
		}
	}
}

func TestResolvePathLoestVorhandeneElternAuf(t *testing.T) {
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	got := resolvePath(filepath.Join(root, "noch", "nicht", "da"))
	if want := filepath.Join(resolved, "noch", "nicht", "da"); got != want {
		t.Fatalf("resolvePath = %q, will %q", got, want)
	}
	if inside(resolved, filepath.Join(resolved, "x", "y")) != true {
		t.Fatal("echtes Kind gilt als außerhalb")
	}
	if inside(resolved, filepath.Join(resolved, "..", "x")) {
		t.Fatal("Geschwisterordner gilt als innerhalb")
	}
}

func TestErrorIstErwarteterFehler(t *testing.T) {
	var reported *Error
	if !errors.As(failf("Meldung %d", 1), &reported) || reported.Msg != "Meldung 1" {
		t.Fatal("failf liefert keinen *Error")
	}
}
