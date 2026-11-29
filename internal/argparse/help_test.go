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

// TestHelpGolden vergleicht jede Hilfe mit der festgeschriebenen Ausgabe.
// UPDATE_GOLDEN=1 schreibt sie neu (nach einer Änderung des Parserbaums).
func TestHelpGolden(t *testing.T) {
	tree, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "help.json")
	update := os.Getenv("UPDATE_GOLDEN") != ""
	var golden map[string]map[string]string
	if update {
		golden = map[string]map[string]string{}
	} else {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &golden); err != nil {
			t.Fatal(err)
		}
	}
	for width, entries := range golden {
		columns, err := strconv.Atoi(width)
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range entries {
			fields := strings.Fields(key)
			var commandPath []string
			if len(fields) > 1 {
				commandPath = fields[1:]
			}
			node := tree.Find(commandPath)
			if node == nil {
				t.Fatalf("Pfad fehlt im Baum: %q", key)
			}
			if got := node.Help(columns); got != want {
				t.Errorf("Hilfe %q (COLUMNS=%d) weicht ab:\n--- erwartet ---\n%s\n--- bekommen ---\n%s",
					key, columns, want, got)
			}
		}
	}
	if update {
		for _, columns := range []int{80, 200} {
			entries := map[string]string{}
			walkTree(tree, nil, func(node *Tree, path []string) {
				entries[strings.Join(append([]string{"heddle"}, path...), " ")] = node.Help(columns)
			})
			golden[strconv.Itoa(columns)] = entries
		}
		raw, err := json.MarshalIndent(golden, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// walkTree besucht jeden Parser im Baum.
func walkTree(node *Tree, path []string, visit func(*Tree, []string)) {
	visit(node, path)
	for _, action := range node.Actions {
		if action.Kind != "subparsers" {
			continue
		}
		for _, named := range action.Parsers {
			walkTree(named.Parser, append(append([]string{}, path...), named.Name), visit)
		}
	}
}

// TestErrorsGolden vergleicht Fehlerbild und Exit-Code mit der
// festgeschriebenen Ausgabe. UPDATE_GOLDEN=1 schreibt sie neu.
func TestErrorsGolden(t *testing.T) {
	path := filepath.Join("testdata", "errors.json")
	update := os.Getenv("UPDATE_GOLDEN") != ""
	var cases []errorCase
	if !update {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatal(err)
		}
	} else {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatal(err)
		}
	}
	for index, item := range cases {
		_, decision := Parse(item.Argv)
		if decision == nil {
			t.Errorf("argv %q: kein Fehler erkannt", item.Argv)
			continue
		}
		var stdout, stderr bytes.Buffer
		exit := decision.WriteTo(&stdout, &stderr, 80)
		if update {
			cases[index].Exit = exit
			cases[index].Stdout = stdout.String()
			cases[index].Stderr = stderr.String()
			continue
		}
		if exit != item.Exit || stdout.String() != item.Stdout || stderr.String() != item.Stderr {
			t.Errorf("argv %q:\n--- erwartet (Exit %d) ---\nstdout:\n%s\nstderr:\n%s\n--- bekommen (Exit %d) ---\nstdout:\n%s\nstderr:\n%s",
				item.Argv, item.Exit, item.Stdout, item.Stderr, exit, stdout.String(), stderr.String())
		}
	}
	if update {
		raw, err := json.MarshalIndent(cases, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
