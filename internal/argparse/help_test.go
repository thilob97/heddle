package argparse

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type errorCase struct {
	Argv   []string `json:"argv"`
	Exit   int      `json:"exit"`
	Stdout string   `json:"stdout"`
	Stderr string   `json:"stderr"`
}

// TestHelpGolden vergleicht jede Hilfe mit der Ausgabe der Python-CLI
// (`fab <pfad> -h` bei COLUMNS 80 und 200).
func TestHelpGolden(t *testing.T) {
	tree, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "help.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]map[string]string
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	for width, entries := range golden {
		columns, err := strconv.Atoi(width)
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range entries {
			fields := strings.Fields(key)
			var path []string
			if len(fields) > 1 {
				path = fields[1:]
			}
			node := tree.Find(path)
			if node == nil {
				t.Fatalf("Pfad fehlt im Baum: %q", key)
			}
			if got := node.Help(columns); got != want {
				t.Errorf("Hilfe %q (COLUMNS=%d) weicht ab:\n--- erwartet ---\n%s\n--- bekommen ---\n%s",
					key, columns, want, got)
			}
		}
	}
}

// TestErrorsGolden vergleicht Fehlerbild und Exit-Code mit der Python-CLI.
func TestErrorsGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "errors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []errorCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		_, decision := Parse(item.Argv)
		if decision == nil {
			t.Errorf("argv %q: kein Fehler erkannt", item.Argv)
			continue
		}
		var stdout, stderr bytes.Buffer
		exit := decision.WriteTo(&stdout, &stderr, 80)
		if exit != item.Exit || stdout.String() != item.Stdout || stderr.String() != item.Stderr {
			t.Errorf("argv %q:\n--- erwartet (Exit %d) ---\nstdout:\n%s\nstderr:\n%s\n--- bekommen (Exit %d) ---\nstdout:\n%s\nstderr:\n%s",
				item.Argv, item.Exit, item.Stdout, item.Stderr, exit, stdout.String(), stderr.String())
		}
	}
}
