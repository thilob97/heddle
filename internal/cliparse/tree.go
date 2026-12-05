// Package cliparse prüft heddles Kommandozeile: Hilfe, Aufrufzeile,
// Bedienfehler und Exit-Codes. Der Kommandobaum steht in
// internal/contract/parser.json und gehört heddle selbst.
package cliparse

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/thilob97/heddle/internal/contract"
)

// Tree beschreibt einen Befehl: Optionen, Positionsargumente und
// Unterbefehle. Ein Zweig hat entweder Unterbefehle oder Argumente.
type Tree struct {
	Program      string      `json:"program"`
	Description  *string     `json:"description,omitempty"`
	CommandLabel string      `json:"command_label,omitempty"`
	Options      []*Option   `json:"options,omitempty"`
	Arguments    []*Argument `json:"arguments,omitempty"`
	Commands     []*Command  `json:"commands,omitempty"`
	Groups       []Group     `json:"groups,omitempty"`
	// Passthrough überlässt alle Argumente dem gestarteten Programm; cliparse
	// prüft sie nicht und fängt auch -h nicht ab.
	Passthrough bool `json:"passthrough,omitempty"`

	optionByName map[string]*Option
	optionByFlag map[string]*Option
}

// Option ist ein Schalter (Arity none) oder eine Option mit Wert.
type Option struct {
	Name     string   `json:"name"`
	Flags    []string `json:"flags"`
	Label    string   `json:"label,omitempty"`
	Arity    string   `json:"arity"`
	Type     string   `json:"type,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Help     *string  `json:"help,omitempty"`
	Required bool     `json:"required,omitempty"`
	Hidden   bool     `json:"hidden,omitempty"`
}

// Argument ist ein Positionsargument; Arity ist "one" oder "optional".
type Argument struct {
	Name    string   `json:"name"`
	Label   string   `json:"label,omitempty"`
	Arity   string   `json:"arity"`
	Choices []string `json:"choices,omitempty"`
	Help    *string  `json:"help,omitempty"`
}

// Command ist ein Unterbefehl samt eigenem Baum.
type Command struct {
	Name   string  `json:"name"`
	Help   *string `json:"help,omitempty"`
	Hidden bool    `json:"hidden,omitempty"`
	Parser *Tree   `json:"parser"`
}

// Group fasst Optionen zusammen, von denen höchstens oder genau eine gilt.
type Group struct {
	Required bool     `json:"required,omitempty"`
	Members  []string `json:"members"`
}

var (
	loadOnce sync.Once
	loaded   *Tree
	loadErr  error
)

// Load liefert den eingebetteten Kommandobaum (einmal gelesen und geprüft).
func Load() (*Tree, error) {
	loadOnce.Do(func() {
		var tree Tree
		if err := json.Unmarshal(contract.ParserJSON(), &tree); err != nil {
			loadErr = fmt.Errorf("Kommandobaum ist kein gültiges JSON: %w", err)
			return
		}
		if err := tree.normalize(); err != nil {
			loadErr = err
			return
		}
		loaded = &tree
	})
	return loaded, loadErr
}

// normalize prüft den Baum und baut die Nachschlagetabelle der Optionen.
func (t *Tree) normalize() error {
	if t.Program == "" {
		return fmt.Errorf("Kommandobaum: Programmname fehlt")
	}
	t.optionByName = map[string]*Option{}
	t.optionByFlag = map[string]*Option{}
	for _, option := range t.Options {
		switch option.Arity {
		case "none", "one", "optional", "oneOrMore":
		default:
			return fmt.Errorf("%s: Option %s hat unbekannte Arity %q", t.Program, option.Name, option.Arity)
		}
		if len(option.Flags) == 0 {
			return fmt.Errorf("%s: Option %s hat kein Flag", t.Program, option.Name)
		}
		if _, dup := t.optionByName[option.Name]; dup {
			return fmt.Errorf("%s: Option %s ist doppelt", t.Program, option.Name)
		}
		t.optionByName[option.Name] = option
		for _, flag := range option.Flags {
			if _, dup := t.optionByFlag[flag]; dup {
				return fmt.Errorf("%s: Flag %s ist doppelt", t.Program, flag)
			}
			t.optionByFlag[flag] = option
		}
	}
	for _, argument := range t.Arguments {
		if argument.Arity != "one" && argument.Arity != "optional" {
			return fmt.Errorf("%s: Argument %s hat unbekannte Arity %q", t.Program, argument.Name, argument.Arity)
		}
	}
	for _, group := range t.Groups {
		for _, member := range group.Members {
			if t.optionByName[member] == nil {
				return fmt.Errorf("%s: Gruppe verweist auf unbekannte Option %q", t.Program, member)
			}
		}
	}
	if len(t.Commands) > 0 {
		if len(t.Arguments) > 0 {
			return fmt.Errorf("%s: Unterbefehle und Argumente zugleich", t.Program)
		}
		if t.CommandLabel == "" {
			t.CommandLabel = "BEFEHL"
		}
		seen := map[string]bool{}
		for _, command := range t.Commands {
			if command.Name == "" || command.Parser == nil {
				return fmt.Errorf("%s: Unterbefehl ohne Name oder Baum", t.Program)
			}
			if seen[command.Name] {
				return fmt.Errorf("%s: Unterbefehl %s ist doppelt", t.Program, command.Name)
			}
			seen[command.Name] = true
			if err := command.Parser.normalize(); err != nil {
				return err
			}
		}
	}
	return nil
}

// Child liefert den gleichnamigen Unterbefehl oder nil.
func (t *Tree) Child(name string) *Tree {
	for _, command := range t.Commands {
		if command.Name == name {
			return command.Parser
		}
	}
	return nil
}

// Find verfolgt einen Befehlspfad; nil heißt unbekannt.
func (t *Tree) Find(path []string) *Tree {
	node := t
	for _, name := range path {
		node = node.Child(name)
		if node == nil {
			return nil
		}
	}
	return node
}
