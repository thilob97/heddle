// Package argparse bildet die Kommandozeilenschnittstelle der Python-CLI
// nativ nach: Hilfe, Nutzung, Fehlermeldungen und Exit-Codes kommen aus dem
// argparse-Baum, den `make contract` aus der Python-Fassung exportiert.
//
// Nachgebildet ist Python 3.11 (argparse und textwrap) mit den Einstellungen
// der Python-CLI: prog "fab", HelpFormatter, Breite aus COLUMNS bzw. dem
// Terminal. Wortlaut und Zeilenumbrüche sind byte-gleich.
package argparse

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/thilob97/heddle/internal/contract"
)

// Tree ist ein Parser: prog, Beschreibung und Aktionen in Reihenfolge.
type Tree struct {
	Prog        string    `json:"prog"`
	Description *string   `json:"description"`
	Epilog      *string   `json:"epilog"`
	UsageText   *string   `json:"usage"`
	Actions     []*Action `json:"actions"`
	Groups      []Group   `json:"groups"`

	optionAction map[string]*Action
	optionOrder  []string
	positionals  []*Action
}

// Action ist ein Argument, ein Schalter oder eine Unterbefehlswahl.
type Action struct {
	Kind          string          `json:"kind"`
	Index         int             `json:"index"`
	Dest          string          `json:"dest"`
	OptionStrings []string        `json:"option_strings"`
	Metavar       string          `json:"metavar"`
	Help          *string         `json:"help"`
	Suppress      bool            `json:"suppress"`
	Nargs         string          `json:"nargs"`
	Required      bool            `json:"required"`
	Choices       []string        `json:"choices"`
	Type          string          `json:"type"`
	Display       []DisplayChoice `json:"display"`
	Parsers       []NamedParser   `json:"parsers"`

	pattern string
	re      *regexp.Regexp
}

// DisplayChoice ist eine Zeile der Unterbefehlshilfe.
type DisplayChoice struct {
	Name string  `json:"name"`
	Help *string `json:"help"`
}

// NamedParser verbindet einen Unterbefehl mit seinem Parser.
type NamedParser struct {
	Name   string `json:"name"`
	Parser *Tree  `json:"parser"`
}

// Group ist eine Gruppe, aus der genau eine Option gilt.
type Group struct {
	Required bool  `json:"required"`
	Members  []int `json:"members"`

	Actions []*Action
}

var (
	loadOnce sync.Once
	loaded   *Tree
	loadErr  error
)

// Load liefert den eingebetteten Parserbaum (einmal gelesen).
func Load() (*Tree, error) {
	loadOnce.Do(func() {
		var tree Tree
		if err := json.Unmarshal(contract.ParserJSON(), &tree); err != nil {
			loadErr = fmt.Errorf("argparse-Baum ist kein gültiges JSON: %w", err)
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

// normalize bereitet die Nachschlagetabellen auf und prüft den Baum.
func (t *Tree) normalize() error {
	t.optionAction = map[string]*Action{}
	for _, action := range t.Actions {
		if action.Index < 0 || action.Index >= len(t.Actions) {
			return fmt.Errorf("argparse-Baum: Aktion %q hat ungültigen Index", action.Dest)
		}
		action.pattern = action.nargsPattern()
		action.re = regexp.MustCompile("^" + action.pattern)
		if len(action.OptionStrings) > 0 {
			for _, option := range action.OptionStrings {
				t.optionAction[option] = action
				t.optionOrder = append(t.optionOrder, option)
			}
		} else {
			t.positionals = append(t.positionals, action)
		}
		switch action.Kind {
		case "subparsers":
			if len(action.Parsers) == 0 {
				return fmt.Errorf("argparse-Baum: %s hat keine Unterbefehle", action.Dest)
			}
			action.Choices = action.Choices[:0]
			for _, named := range action.Parsers {
				action.Choices = append(action.Choices, named.Name)
				if err := named.Parser.normalize(); err != nil {
					return err
				}
			}
		case "help", "flag", "option", "positional":
		default:
			return fmt.Errorf("argparse-Baum: unbekannte Aktionsart %q", action.Kind)
		}
	}
	for i := range t.Groups {
		group := &t.Groups[i]
		for _, index := range group.Members {
			if index < 0 || index >= len(t.Actions) {
				return fmt.Errorf("argparse-Baum: Gruppe zeigt auf Aktion %d", index)
			}
			group.Actions = append(group.Actions, t.Actions[index])
		}
	}
	return nil
}

// Child liefert den gleichnamigen Unterbefehl oder nil.
func (t *Tree) Child(name string) *Tree {
	for _, action := range t.Actions {
		if action.Kind != "subparsers" {
			continue
		}
		for _, named := range action.Parsers {
			if named.Name == name {
				return named.Parser
			}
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

// nargsPattern entspricht ArgumentParser._get_nargs_pattern samt der
// Bereinigung für Optionen.
func (a *Action) nargsPattern() string {
	var pattern string
	switch a.Nargs {
	case "0":
		pattern = "(-*-*)"
	case "?":
		pattern = "(-*A?-*)"
	case "+":
		pattern = "(-*A[A-]*)"
	case "*":
		pattern = "(-*[A-]*)"
	case "A...":
		pattern = "(-*A[-AO]*)"
	default:
		pattern = "(-*A-*)"
	}
	if len(a.OptionStrings) > 0 {
		pattern = strings.ReplaceAll(pattern, "-*", "")
		pattern = strings.ReplaceAll(pattern, "-", "")
	}
	return pattern
}
