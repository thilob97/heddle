package cliparse

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Decision ist das Ergebnis, das cliparse vor dem Ausführen des Befehls
// selbst trifft: Hilfe (Exit 0) oder ein Bedienfehler (Exit 2).
type Decision struct {
	Node    *Tree
	Help    bool
	Message string
}

// Parse prüft argv und liefert den gewählten Befehlspfad. decision != nil
// heißt: Hilfe oder Fehler; der Befehl wird nicht ausgeführt.
func Parse(args []string) (path []string, decision *Decision) {
	tree, err := Load()
	if err != nil {
		return nil, &Decision{Message: err.Error()}
	}
	path, decision = tree.parse(args, nil)
	return path, decision
}

func (t *Tree) parse(args []string, path []string) ([]string, *Decision) {
	seen := map[*Option]bool{}
	var order []*Option
	var positional []string
	optionsDone := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !optionsDone && arg == "--" {
			optionsDone = true
			continue
		}
		if !optionsDone && looksLikeOption(arg) {
			if arg == "-h" || arg == "--help" {
				return nil, &Decision{Node: t, Help: true}
			}
			option, value, hasValue, message := t.matchOption(arg)
			if message != "" {
				return nil, &Decision{Node: t, Message: message}
			}
			if !seen[option] {
				order = append(order, option)
			}
			seen[option] = true
			switch option.Arity {
			case "none":
				if hasValue {
					return nil, &Decision{Node: t, Message: fmt.Sprintf(
						"Argument %s: erwartet keinen Wert", option.displayName())}
				}
			case "one":
				if !hasValue {
					next, ok := nextValue(args, i)
					if !ok {
						return nil, &Decision{Node: t, Message: fmt.Sprintf(
							"Argument %s: erwartet einen Wert", option.displayName())}
					}
					value = next
					i++
				}
				if message := option.validate(value); message != "" {
					return nil, &Decision{Node: t, Message: message}
				}
			case "optional":
				if !hasValue {
					if next, ok := nextValue(args, i); ok {
						value = next
						i++
					} else {
						continue
					}
				}
				if message := option.validate(value); message != "" {
					return nil, &Decision{Node: t, Message: message}
				}
			case "oneOrMore":
				count := 0
				if hasValue {
					if message := option.validate(value); message != "" {
						return nil, &Decision{Node: t, Message: message}
					}
					count++
				}
				for i+1 < len(args) {
					next := args[i+1]
					if next == "--" || looksLikeOption(next) {
						break
					}
					value = next
					i++
					count++
					if message := option.validate(value); message != "" {
						return nil, &Decision{Node: t, Message: message}
					}
				}
				if count == 0 {
					return nil, &Decision{Node: t, Message: fmt.Sprintf(
						"Argument %s: erwartet mindestens einen Wert", option.displayName())}
				}
			}
			continue
		}

		if len(t.Commands) > 0 {
			command := t.command(arg)
			if command == nil {
				return nil, &Decision{Node: t, Message: fmt.Sprintf(
					"Argument %s: ungültige Auswahl: %q (erlaubt: %s)",
					t.CommandLabel, arg, quotedList(t.commandNames()))}
			}
			if command.Parser.Passthrough {
				return appendPath(path, command.Name), nil
			}
			return command.Parser.parse(args[i+1:], appendPath(path, command.Name))
		}
		positional = append(positional, arg)
	}

	if len(t.Commands) > 0 {
		return nil, &Decision{Node: t, Message: "fehlende Argumente: " + t.CommandLabel}
	}

	var missing []string
	for _, option := range t.Options {
		if option.Required && !seen[option] {
			missing = append(missing, option.displayName())
		}
	}
	if len(positional) > len(t.Arguments) {
		return nil, &Decision{Node: t, Message: "unbekannte Argumente: " +
			strings.Join(positional[len(t.Arguments):], " ")}
	}
	for i, argument := range t.Arguments {
		if i >= len(positional) {
			if argument.Arity == "one" {
				missing = append(missing, argument.displayName())
			}
			continue
		}
		if message := argument.validate(positional[i]); message != "" {
			return nil, &Decision{Node: t, Message: message}
		}
	}
	if len(missing) > 0 {
		return nil, &Decision{Node: t, Message: "fehlende Argumente: " + strings.Join(missing, ", ")}
	}

	for _, group := range t.Groups {
		var present []*Option
		for _, option := range order {
			if !groupContains(group, option.Name) {
				continue
			}
			if !seen[option] {
				continue
			}
			present = append(present, option)
		}
		if len(present) > 1 {
			return nil, &Decision{Node: t, Message: fmt.Sprintf(
				"Argument %s: nicht zusammen mit %s erlaubt",
				present[1].displayName(), present[0].displayName())}
		}
		if group.Required && len(present) == 0 {
			var names []string
			for _, member := range group.Members {
				if option := t.optionByName[member]; option != nil {
					names = append(names, option.displayName())
				}
			}
			return nil, &Decision{Node: t, Message: "eines der Argumente " +
				strings.Join(names, ", ") + " ist erforderlich"}
		}
	}

	return path, nil
}

// matchOption sucht ein Flag exakt; Abkürzungen gibt es nicht. Ein Wert
// hinter `=` gilt nur, wenn das Flag selbst bekannt ist.
func (t *Tree) matchOption(arg string) (*Option, string, bool, string) {
	if option, ok := t.optionByFlag[arg]; ok {
		return option, "", false, ""
	}
	if name, value, found := strings.Cut(arg, "="); found {
		if option, ok := t.optionByFlag[name]; ok {
			return option, value, true, ""
		}
	}
	return nil, "", false, "unbekannte Option: " + arg
}

// nextValue liefert den Wert hinter einer Option. Ein Token, das wie eine
// Option aussieht, beendet den Wert; negative Zahlen und `-` sind Werte.
func nextValue(args []string, index int) (string, bool) {
	if index+1 >= len(args) {
		return "", false
	}
	next := args[index+1]
	if next == "--" || looksLikeOption(next) {
		return "", false
	}
	return next, true
}

func looksLikeOption(arg string) bool {
	if arg == "" || arg == "-" || arg[0] != '-' {
		return false
	}
	// Ein Optionsname enthält keinen Leerraum; der Wert hinter `=` darf
	// dagegen beliebigen Text tragen.
	name, _, _ := strings.Cut(arg, "=")
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return false
	}
	return !negativeNumber.MatchString(arg)
}

var negativeNumber = regexp.MustCompile(`^-\d+(\.\d+)?$`)

func (t *Tree) command(name string) *Command {
	for _, command := range t.Commands {
		if command.Name == name {
			return command
		}
	}
	return nil
}

func (t *Tree) commandNames() []string {
	names := make([]string, len(t.Commands))
	for i, command := range t.Commands {
		names[i] = command.Name
	}
	return names
}

func (o *Option) displayName() string { return strings.Join(o.Flags, "/") }

func (a *Argument) displayName() string {
	if a.Label != "" {
		return a.Label
	}
	if len(a.Choices) > 0 {
		return "{" + strings.Join(a.Choices, ",") + "}"
	}
	return strings.ToUpper(a.Name)
}

// validate prüft Typ und Auswahlliste eines Werts.
func (o *Option) validate(value string) string {
	if o.Type == "int" {
		if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
			return fmt.Sprintf("Argument %s: ungültige Ganzzahl: %q", o.displayName(), value)
		}
	}
	if len(o.Choices) > 0 && !slices.Contains(o.Choices, value) {
		return fmt.Sprintf("Argument %s: ungültige Auswahl: %q (erlaubt: %s)",
			o.displayName(), value, quotedList(o.Choices))
	}
	return ""
}

func (a *Argument) validate(value string) string {
	if len(a.Choices) > 0 && !slices.Contains(a.Choices, value) {
		return fmt.Sprintf("Argument %s: ungültige Auswahl: %q (erlaubt: %s)",
			a.displayName(), value, quotedList(a.Choices))
	}
	return ""
}

func quotedList(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = strconv.Quote(value)
	}
	return strings.Join(quoted, ", ")
}

func groupContains(group Group, name string) bool {
	return slices.Contains(group.Members, name)
}

func appendPath(path []string, name string) []string {
	return append(slices.Clone(path), name)
}
