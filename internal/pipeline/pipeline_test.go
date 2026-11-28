package pipeline

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func TestLoadStepsAusPipelineJSON(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".fabric"), 0o777); err != nil {
		t.Fatal(err)
	}
	text := `{"steps":[{"name":"eins","run":"true"},{"name":"zwei","run":"false"}]}`
	if err := os.WriteFile(filepath.Join(repo, StepsFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	steps, err := LoadSteps(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[1].Name != "zwei" || steps[1].Run != "false" {
		t.Fatalf("Schritte = %+v", steps)
	}
}

func TestLoadStepsFehlt(t *testing.T) {
	_, err := LoadSteps(t.TempDir())
	if err == nil {
		t.Fatal("ohne Pipeline kein Fehler")
	}
	want := "Keine Pipeline: "
	if len(err.Error()) < len(want) || err.Error()[:len(want)] != want {
		t.Fatalf("Fehler = %q", err.Error())
	}
}

func TestAbortReasonWiePython(t *testing.T) {
	if got := abortReason("toter", -15, "", "", 1200); got != "Abbruch: Signal 15 im Schritt toter" {
		t.Fatalf("Signal = %q", got)
	}
	if got := abortReason("langsam", 124, "", "x\nTimeout nach 0.2 s", 0.2); got != "Abbruch: Zeitlimit nach 0.2 s im Schritt langsam" {
		t.Fatalf("Timeout = %q", got)
	}
	if got := abortReason("haengt", StallExit, "", "Stillstand: 600 s ohne Ausgabe", 600); got != "Abbruch: stillstehender Lauf (600 s ohne Ausgabe) im Schritt haengt" {
		t.Fatalf("Stillstand = %q", got)
	}
	if got := abortReason("rot", 1, "kaputt\n", "", 1200); got != "" {
		t.Fatalf("Rot = %q", got)
	}
}

func TestTailBegrenztZeilen(t *testing.T) {
	parts := []string{"eins\nzwei\n", "drei\n"}
	if got := tail(parts, 2); got != "\ndrei" {
		t.Fatalf("tail = %q", got)
	}
}

func TestLoadStepsKaputtesJSONDelegiert(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".fabric"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, StepsFile), []byte(`{"steps": [`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSteps(repo); !errors.Is(err, store.ErrDelegate) {
		t.Fatalf("LoadSteps = %v, will Weitergabe", err)
	}
}
