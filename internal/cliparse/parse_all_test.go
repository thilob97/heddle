package cliparse

import (
	"strings"
	"testing"
)

// TestJederBefehlAkzeptiertSeinePflichtangaben stellt für jeden Zweig eine
// minimale gültige Kommandozeile zusammen. So bleibt der Kommandobaum beim
// Umbau vollständig und widerspruchsfrei.
func TestJederBefehlAkzeptiertSeinePflichtangaben(t *testing.T) {
	tree, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	walkTree(tree, nil, func(node *Tree, path []string) {
		argv := append(append([]string{}, path...), sampleArgs(node)...)
		got, decision := Parse(argv)
		if decision != nil {
			t.Errorf("%q: %s", argv, decision.Message)
			return
		}
		if len(got) < len(path) || strings.Join(got[:len(path)], " ") != strings.Join(path, " ") {
			t.Errorf("%q: Pfad %q, will Präfix %q", argv, got, path)
		}
	})
}

func sampleArgs(node *Tree) []string {
	var args []string
	included := map[string]bool{}
	if len(node.Commands) > 0 {
		command := node.Commands[0]
		for _, candidate := range node.Commands {
			if !candidate.Hidden {
				command = candidate
				break
			}
		}
		return append(append(args, command.Name), sampleArgs(command.Parser)...)
	}
	for _, argument := range node.Arguments {
		if argument.Arity != "one" {
			continue
		}
		args = append(args, sampleValue(argument.Choices))
	}
	for _, option := range node.Options {
		if !option.Required || option.Hidden {
			continue
		}
		args = appendOption(args, option)
		included[option.Name] = true
	}
	for _, group := range node.Groups {
		if !group.Required {
			continue
		}
		present := false
		for _, member := range group.Members {
			if included[member] {
				present = true
				break
			}
		}
		if present {
			continue
		}
		for _, member := range group.Members {
			if option := node.optionByName[member]; option != nil && !option.Hidden {
				args = appendOption(args, option)
				included[option.Name] = true
				break
			}
		}
	}
	return args
}

func appendOption(args []string, option *Option) []string {
	args = append(args, option.Flags[0])
	switch option.Arity {
	case "none":
		return args
	case "one", "optional", "oneOrMore":
		if option.Type == "int" {
			return append(args, "1")
		}
		return append(args, sampleValue(option.Choices))
	}
	return args
}

func sampleValue(choices []string) string {
	if len(choices) > 0 {
		return choices[0]
	}
	return "x"
}
