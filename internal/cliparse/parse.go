package argparse

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Decision ist das Ergebnis, das argparse vor dem Ausführen des Befehls
// selbst trifft: Hilfe (Exit 0) oder ein Bedienfehler (Exit 2).
type Decision struct {
	Node    *Tree
	Help    bool
	Message string
}

// Parse prüft argv wie argparse und liefert den gewählten Befehlspfad.
// decision != nil heißt: Hilfe oder Fehler; der Befehl wird nicht ausgeführt.
func Parse(args []string) (path []string, decision *Decision) {
	tree, err := Load()
	if err != nil {
		return nil, &Decision{Message: err.Error()}
	}
	extras, path, decision := tree.parse(args, nil)
	if decision != nil {
		return nil, decision
	}
	if len(extras) > 0 {
		return nil, &Decision{
			Node:    tree,
			Message: translate("unrecognized arguments: " + strings.Join(extras, " ")),
		}
	}
	return path, nil
}

type optTuple struct {
	action       *Action
	optionString string
	sep          string
	explicit     *string
}

func (t *Tree) parse(args []string, path []string) (extras []string, outPath []string, decision *Decision) {
	pattern := make([]byte, len(args))
	options := map[int]optTuple{}
	for i := range len(args) {
		if args[i] == "--" {
			pattern[i] = '-'
			for j := i + 1; j < len(args); j++ {
				pattern[j] = 'A'
			}
			break
		}
		tuple, isOption, bad := t.parseOptional(args[i])
		if bad != nil {
			return nil, nil, bad
		}
		if isOption {
			options[i] = tuple
			pattern[i] = 'O'
		} else {
			pattern[i] = 'A'
		}
	}
	patternString := string(pattern)

	conflicts := map[*Action][]*Action{}
	for _, group := range t.Groups {
		for i, member := range group.Members {
			action := t.Actions[member]
			for j, other := range group.Members {
				if i != j {
					conflicts[action] = append(conflicts[action], t.Actions[other])
				}
			}
		}
	}

	seen := map[*Action]bool{}
	seenNonDefault := map[*Action]bool{}
	extras = []string{}
	positionals := append([]*Action(nil), t.positionals...)
	outPath = path

	var takeAction func(action *Action, argumentStrings []string) *Decision
	takeAction = func(action *Action, argumentStrings []string) *Decision {
		seen[action] = true
		values, bad := t.getValues(action, argumentStrings)
		if bad != nil {
			return bad
		}
		if !isDefault(action, argumentStrings) {
			seenNonDefault[action] = true
			for _, conflict := range conflicts[action] {
				if seenNonDefault[conflict] {
					msg := fmt.Sprintf("argument %s: not allowed with argument %s",
						actionName(action), actionName(conflict))
					return &Decision{Node: t, Message: translate(msg)}
				}
			}
		}
		switch action.Kind {
		case "help":
			return &Decision{Node: t, Help: true}
		case "subparsers":
			name := values[0]
			child := childParser(action, name)
			childPath := append(append([]string(nil), path...), name)
			childExtras, childPath, childDecision := child.parse(values[1:], childPath)
			if childDecision != nil {
				return childDecision
			}
			extras = append(extras, childExtras...)
			outPath = childPath
		}
		return nil
	}

	matchArgument := func(action *Action, pattern string) (int, *Decision) {
		match := action.re.FindStringSubmatch(pattern)
		if match == nil {
			message := map[string]string{
				"":     "expected one argument",
				"?":    "expected at most one argument",
				"+":    "expected at least one argument",
				"*":    "expected at least one argument",
				"A...": "expected one argument",
			}[action.Nargs]
			if message == "" {
				if n, err := strconv.Atoi(action.Nargs); err == nil {
					message = plural(n)
				}
			}
			msg := fmt.Sprintf("argument %s: %s", actionName(action), message)
			return 0, &Decision{Node: t, Message: translate(msg)}
		}
		return len(match[1]), nil
	}

	matchPositionals := func(actions []*Action, pattern string) ([]int, *Decision) {
		for count := len(actions); count > 0; count-- {
			var builder strings.Builder
			builder.WriteString("^")
			for _, action := range actions[:count] {
				builder.WriteString(action.pattern)
			}
			re, err := regexp.Compile(builder.String())
			if err != nil {
				return nil, &Decision{Node: t, Message: err.Error()}
			}
			match := re.FindStringSubmatchIndex(pattern)
			if match == nil {
				continue
			}
			counts := make([]int, count)
			for i := range count {
				counts[i] = match[2*i+3] - match[2*i+2]
			}
			return counts, nil
		}
		return nil, nil
	}

	consumePositionals := func(start int) (int, *Decision) {
		counts, bad := matchPositionals(positionals, patternString[start:])
		if bad != nil {
			return 0, bad
		}
		for i, count := range counts {
			action := positionals[i]
			values := args[start : start+count]
			start += count
			if bad := takeAction(action, values); bad != nil {
				return 0, bad
			}
		}
		positionals = positionals[len(counts):]
		return start, nil
	}

	consumeOptional := func(start int) (int, *Decision) {
		tuple := options[start]
		action := tuple.action
		optionString := tuple.optionString
		sep := tuple.sep
		explicit := tuple.explicit
		type taken struct {
			action       *Action
			args         []string
			optionString string
		}
		var takenActions []taken
		stop := start + 1
		for {
			if action == nil {
				extras = append(extras, args[start])
				return start + 1, nil
			}
			if explicit != nil {
				argCount, bad := matchArgument(action, "A")
				if bad != nil {
					return 0, bad
				}
				if argCount == 0 && len(optionString) > 1 && optionString[1] != '-' && *explicit != "" {
					if sep != "" || (*explicit)[0] == '-' {
						msg := fmt.Sprintf("argument %s: ignored explicit argument %s",
							actionName(action), pythonRepr(*explicit))
						return 0, &Decision{Node: t, Message: translate(msg)}
					}
					takenActions = append(takenActions, taken{action, nil, optionString})
					char := optionString[:1]
					optionString = char + (*explicit)[:1]
					next, ok := t.optionAction[optionString]
					if !ok {
						extras = append(extras, char+*explicit)
						stop = start + 1
						goto taken
					}
					action = next
					rest := (*explicit)[1:]
					switch {
					case rest == "":
						sep = ""
						explicit = nil
					case rest[0] == '=':
						sep = "="
						value := rest[1:]
						explicit = &value
					default:
						sep = ""
						explicit = &rest
					}
					continue
				}
				if argCount == 1 {
					value := *explicit
					takenActions = append(takenActions, taken{action, []string{value}, optionString})
					stop = start + 1
					break
				}
				msg := fmt.Sprintf("argument %s: ignored explicit argument %s",
					actionName(action), pythonRepr(*explicit))
				return 0, &Decision{Node: t, Message: translate(msg)}
			}
			argCount, bad := matchArgument(action, patternString[start+1:])
			if bad != nil {
				return 0, bad
			}
			stop = start + 1 + argCount
			values := args[start+1 : stop]
			takenActions = append(takenActions, taken{action, values, optionString})
			break
		}
	taken:
		for _, item := range takenActions {
			if bad := takeAction(item.action, item.args); bad != nil {
				return 0, bad
			}
		}
		return stop, nil
	}

	start := 0
	maxOptionIndex := -1
	for index := range options {
		if index > maxOptionIndex {
			maxOptionIndex = index
		}
	}
	for start <= maxOptionIndex {
		nextOptionIndex := len(args)
		for index := range options {
			if index >= start && index < nextOptionIndex {
				nextOptionIndex = index
			}
		}
		if start != nextOptionIndex {
			end, bad := consumePositionals(start)
			if bad != nil {
				return nil, nil, bad
			}
			if end > start {
				start = end
				continue
			}
			start = end
		}
		if _, ok := options[start]; !ok {
			extras = append(extras, args[start:nextOptionIndex]...)
			start = nextOptionIndex
		}
		end, bad := consumeOptional(start)
		if bad != nil {
			return nil, nil, bad
		}
		start = end
	}
	stop, bad := consumePositionals(start)
	if bad != nil {
		return nil, nil, bad
	}
	extras = append(extras, args[stop:]...)

	var required []string
	for _, action := range t.Actions {
		if !seen[action] && action.Required {
			required = append(required, actionName(action))
		}
	}
	if len(required) > 0 {
		msg := translate("the following arguments are required: " + strings.Join(required, ", "))
		return nil, nil, &Decision{Node: t, Message: msg}
	}
	for _, group := range t.Groups {
		if !group.Required {
			continue
		}
		present := false
		for _, index := range group.Members {
			if seenNonDefault[t.Actions[index]] {
				present = true
				break
			}
		}
		if present {
			continue
		}
		var names []string
		for _, index := range group.Members {
			action := t.Actions[index]
			if !action.Suppress {
				names = append(names, actionName(action))
			}
		}
		return nil, nil, &Decision{
			Node:    t,
			Message: "one of the arguments " + strings.Join(names, " ") + " is required",
		}
	}
	return extras, outPath, nil
}

func childParser(action *Action, name string) *Tree {
	for _, named := range action.Parsers {
		if named.Name == name {
			return named.Parser
		}
	}
	return nil
}

// parseOptional entspricht ArgumentParser._parse_optional. isOption sagt,
// ob der Token als Option zählt (auch unbekannte), tuple.action == nil heißt
// unbekannte Option.
func (t *Tree) parseOptional(arg string) (tuple optTuple, isOption bool, decision *Decision) {
	if arg == "" || arg[0] != '-' {
		return optTuple{}, false, nil
	}
	if action, ok := t.optionAction[arg]; ok {
		return optTuple{action: action, optionString: arg}, true, nil
	}
	if len(arg) == 1 {
		return optTuple{}, false, nil
	}
	if option, value, found := strings.Cut(arg, "="); found {
		if action, ok := t.optionAction[option]; ok {
			explicit := value
			return optTuple{action: action, optionString: option, sep: "=", explicit: &explicit}, true, nil
		}
	}
	tuples := t.optionTuples(arg)
	if len(tuples) > 1 {
		var matches []string
		for _, item := range tuples {
			matches = append(matches, item.optionString)
		}
		msg := fmt.Sprintf("ambiguous option: %s could match %s", arg, strings.Join(matches, ", "))
		return optTuple{}, true, &Decision{Node: t, Message: translate(msg)}
	}
	if len(tuples) == 1 {
		return tuples[0], true, nil
	}
	if negativeNumber.MatchString(arg) {
		return optTuple{}, false, nil
	}
	if strings.Contains(arg, " ") {
		return optTuple{}, false, nil
	}
	return optTuple{optionString: arg}, true, nil
}

// optionTuples entspricht ArgumentParser._get_option_tuples.
func (t *Tree) optionTuples(arg string) []optTuple {
	var result []optTuple
	if len(arg) > 1 && arg[0] == '-' && arg[1] == '-' {
		optionPrefix, value, found := strings.Cut(arg, "=")
		var explicit *string
		sep := ""
		if found {
			sep = "="
			explicit = &value
		}
		for _, option := range t.optionOrder {
			if strings.HasPrefix(option, optionPrefix) {
				result = append(result, optTuple{
					action: t.optionAction[option], optionString: option, sep: sep, explicit: explicit,
				})
			}
		}
		return result
	}
	if len(arg) > 1 && arg[0] == '-' && arg[1] != '-' {
		shortPrefix := arg[:2]
		shortExplicit := arg[2:]
		for _, option := range t.optionOrder {
			action := t.optionAction[option]
			if option == shortPrefix {
				result = append(result, optTuple{action: action, optionString: option, explicit: &shortExplicit})
			} else if strings.HasPrefix(option, arg) {
				result = append(result, optTuple{action: action, optionString: option})
			}
		}
	}
	return result
}

// getValues entspricht ArgumentParser._get_values samt Typprüfung und
// Auswahllisten. flags/help liefern nil.
func (t *Tree) getValues(action *Action, argumentStrings []string) ([]string, *Decision) {
	if action.Kind == "help" || action.Kind == "flag" {
		return nil, nil
	}
	values := append([]string(nil), argumentStrings...)
	if len(action.OptionStrings) == 0 && action.Nargs != "A..." {
		for i, value := range values {
			if value == "--" {
				values = append(values[:i], values[i+1:]...)
				break
			}
		}
	}
	if len(values) == 0 && (action.Nargs == "?" || action.Nargs == "*") {
		return nil, nil
	}
	converted := make([]string, len(values))
	for i, value := range values {
		result, bad := convert(action, value)
		if bad != nil {
			return nil, &Decision{Node: t, Message: bad.Error()}
		}
		converted[i] = result
	}
	if action.Nargs == "A..." && len(converted) > 0 {
		if bad := checkChoice(action, converted[0]); bad != nil {
			return nil, &Decision{Node: t, Message: bad.Error()}
		}
		return converted, nil
	}
	for _, value := range converted {
		if bad := checkChoice(action, value); bad != nil {
			return nil, &Decision{Node: t, Message: bad.Error()}
		}
	}
	return converted, nil
}

type argumentError struct{ message string }

func (e argumentError) Error() string { return e.message }

func convert(action *Action, value string) (string, error) {
	if action.Type != "int" {
		return value, nil
	}
	text := strings.TrimSpace(value)
	cleaned, ok := pythonInt(text)
	if !ok {
		return "", argumentError{translate(fmt.Sprintf("argument %s: invalid int value: %s",
			actionName(action), pythonRepr(value)))}
	}
	return cleaned, nil
}

func checkChoice(action *Action, value string) error {
	if action.Choices == nil {
		return nil
	}
	for _, choice := range action.Choices {
		if choice == value {
			return nil
		}
	}
	var options []string
	for _, choice := range action.Choices {
		options = append(options, pythonRepr(choice))
	}
	return argumentError{translate(fmt.Sprintf(
		"argument %s: invalid choice: %s (choose from %s)",
		actionName(action), pythonRepr(value), strings.Join(options, ", ")))}
}

func isDefault(action *Action, argumentStrings []string) bool {
	switch action.Kind {
	case "flag", "help":
		return false
	case "subparsers":
		return false
	}
	if len(argumentStrings) == 0 && (action.Nargs == "?" || action.Nargs == "*") {
		return true
	}
	return false
}

func actionName(action *Action) string {
	if len(action.OptionStrings) > 0 {
		return strings.Join(action.OptionStrings, "/")
	}
	if action.Metavar != "" {
		return action.Metavar
	}
	return action.Dest
}

var negativeNumber = regexp.MustCompile(`^-\d+$|^-\d*\.\d+$`)

// pythonInt bildet int(str) für Basis 10 nach: Leerraum außen, Vorzeichen,
// Unterstriche zwischen Ziffern. Liefert die normalisierte Ziffernfolge
// (ohne führende Nullen), damit der Vergleich mit Auswahllisten stimmt.
func pythonInt(text string) (string, bool) {
	if text == "" {
		return "", false
	}
	sign := ""
	if text[0] == '+' || text[0] == '-' {
		sign = text[:1]
		text = text[1:]
	}
	if text == "" || text[0] == '_' || text[len(text)-1] == '_' || strings.Contains(text, "__") {
		return "", false
	}
	digits := strings.ReplaceAll(text, "_", "")
	if digits == "" {
		return "", false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	number := new(big.Int)
	if _, ok := number.SetString(digits, 10); !ok {
		return "", false
	}
	if sign == "-" && number.Sign() != 0 {
		return "-" + number.String(), true
	}
	return number.String(), true
}

// plural entspricht ngettext('expected %s argument', 'expected %s arguments').
func plural(n int) string {
	if n == 1 {
		return "expected 1 argument"
	}
	return fmt.Sprintf("expected %d arguments", n)
}

// pythonRepr bildet repr() für Zeichenketten nach (einfache Anführungszeichen,
// bei Bedarf doppelte; Steuerzeichen maskiert).
func pythonRepr(value string) string {
	if !strings.Contains(value, "'") {
		return "'" + escapeRepr(value, '\'') + "'"
	}
	if !strings.Contains(value, "\"") {
		return "\"" + escapeRepr(value, '"') + "\""
	}
	return "'" + escapeRepr(value, '\'') + "'"
}

func escapeRepr(value string, quote byte) string {
	var builder strings.Builder
	for _, r := range value {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		case rune(quote):
			builder.WriteByte('\\')
			builder.WriteRune(r)
		default:
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// translationen entsprechen cli._TRANSLATIONS in dieser Reihenfolge.
var translations = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`the following arguments are required: (.+)`), "fehlende Argumente: $1"},
	{regexp.MustCompile(`unrecognized arguments: (.+)`), "unbekannte Argumente: $1"},
	{regexp.MustCompile(`expected one argument`), "erwartet einen Wert"},
	{regexp.MustCompile(`expected at least one argument`), "erwartet mindestens einen Wert"},
	{regexp.MustCompile(`invalid choice: (.+?) \(choose from (.+)\)`), "ungültige Auswahl: $1 (erlaubt: $2)"},
	{regexp.MustCompile(`not allowed with argument (.+)`), "nicht zusammen mit $1 erlaubt"},
	{regexp.MustCompile(`argument (.+?): `), "Argument $1: "},
}

// translate überträgt die Fehlermeldung ins Deutsche wie GermanParser.error.
func translate(message string) string {
	for _, rule := range translations {
		message = rule.pattern.ReplaceAllString(message, rule.replacement)
	}
	return message
}
