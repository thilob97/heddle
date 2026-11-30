package argparse

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Help liefert die vollständige Hilfe des Parsers für die angegebene
// Terminalbreite (COLUMNS), byte-gleich zu argparse.
func (t *Tree) Help(columns int) string {
	if columns <= 0 {
		columns = 80
	}
	formatter := &helpFormatter{prog: t.Prog, width: columns - 2}
	return formatter.help(t)
}

// Usage liefert nur die Nutzungszeile(n), wie print_usage sie schreibt.
func (t *Tree) Usage(columns int) string {
	if columns <= 0 {
		columns = 80
	}
	formatter := &helpFormatter{prog: t.Prog, width: columns - 2}
	return strings.Trim(formatter.usage(t), "\n") + "\n"
}

// WriteTo gibt Hilfe bzw. Fehler aus und liefert den Exit-Code (0 bzw. 2).
func (d *Decision) WriteTo(stdout, stderr io.Writer, columns int) int {
	if d.Node == nil {
		fmt.Fprintf(stderr, "Fehler: %s\n", d.Message)
		return 2
	}
	if d.Help {
		io.WriteString(stdout, d.Node.Help(columns))
		return 0
	}
	io.WriteString(stderr, d.Node.Usage(columns))
	fmt.Fprintf(stderr, "Fehler: %s\n", d.Message)
	return 2
}

// Columns entspricht shutil.get_terminal_size().columns: COLUMNS, sonst das
// Terminal von stdout, sonst 80.
func Columns() int { return ColumnsFor(os.Stdout) }

// ColumnsFor bestimmt die Breite für einen Ausgabestrom (Tests, Puffer).
func ColumnsFor(writer io.Writer) int {
	if value, err := parsePositive(os.Getenv("COLUMNS")); err == nil {
		return value
	}
	if file, ok := writer.(*os.File); ok {
		if width := terminalColumns(file); width > 0 {
			return width
		}
	}
	return 80
}

func parsePositive(text string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("kein positiver Wert: %q", text)
	}
	return value, nil
}

type helpFormatter struct {
	prog          string
	width         int
	currentIndent int
	actionMax     int
}

// maxHelpPosition entspricht HelpFormatter.__init__.
func (f *helpFormatter) maxHelpPosition() int {
	limit := f.width - 20
	if limit < 4 {
		limit = 4
	}
	if limit > 24 {
		limit = 24
	}
	return limit
}

func (f *helpFormatter) help(t *Tree) string {
	f.actionMax = 0
	for _, action := range t.Actions {
		if action.Suppress {
			continue
		}
		length := runeLen(f.invocation(action))
		if action.Kind == "subparsers" {
			for _, choice := range action.Display {
				length = max(length, runeLen(choice.Name))
			}
		}
		f.actionMax = max(f.actionMax, length+2)
	}

	parts := []string{f.usage(t)}
	if t.Description != nil {
		parts = append(parts, f.formatText(*t.Description))
	}
	parts = append(parts, f.section("positional arguments", f.positionalActions(t)))
	parts = append(parts, f.section("options", f.optionalActions(t)))
	if t.Epilog != nil {
		parts = append(parts, f.formatText(*t.Epilog))
	}
	text := strings.Join(parts, "")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.Trim(text, "\n") + "\n"
}

func (f *helpFormatter) positionalActions(t *Tree) []*Action {
	var actions []*Action
	for _, action := range t.Actions {
		if len(action.OptionStrings) == 0 && !action.Suppress {
			actions = append(actions, action)
		}
	}
	return actions
}

func (f *helpFormatter) optionalActions(t *Tree) []*Action {
	var actions []*Action
	for _, action := range t.Actions {
		if len(action.OptionStrings) > 0 && !action.Suppress {
			actions = append(actions, action)
		}
	}
	return actions
}

// section entspricht HelpFormatter._Section.format_help: leer → nichts,
// sonst Leerzeile, Überschrift, Einträge und Leerzeile.
func (f *helpFormatter) section(heading string, actions []*Action) string {
	if len(actions) == 0 {
		return ""
	}
	f.currentIndent = 2
	var items strings.Builder
	for _, action := range actions {
		items.WriteString(f.formatAction(action))
	}
	f.currentIndent = 0
	return "\n" + heading + ":\n" + items.String() + "\n"
}

func (f *helpFormatter) formatText(text string) string {
	if strings.Contains(text, "%(prog)") {
		text = strings.ReplaceAll(text, "%(prog)s", f.prog)
	}
	width := max(f.width-f.currentIndent, 11)
	indent := strings.Repeat(" ", f.currentIndent)
	return fillText(text, width, indent) + "\n\n"
}

// formatAction entspricht HelpFormatter._format_action.
func (f *helpFormatter) formatAction(action *Action) string {
	helpPosition := min(f.actionMax+2, f.maxHelpPosition())
	helpWidth := max(f.width-helpPosition, 11)
	actionWidth := helpPosition - f.currentIndent - 2
	header := f.invocation(action)

	indentFirst := 0
	switch {
	case action.Help == nil || *action.Help == "":
		header = strings.Repeat(" ", f.currentIndent) + header + "\n"
	case runeLen(header) <= actionWidth:
		header = strings.Repeat(" ", f.currentIndent) + header +
			strings.Repeat(" ", actionWidth-runeLen(header)) + "  "
	default:
		header = strings.Repeat(" ", f.currentIndent) + header + "\n"
		indentFirst = helpPosition
	}

	parts := []string{header}
	if action.Help != nil && strings.TrimSpace(*action.Help) != "" {
		lines := wrapText(strings.TrimSpace(collapseSpace(*action.Help)), helpWidth)
		if len(lines) > 0 {
			parts = append(parts, strings.Repeat(" ", indentFirst)+lines[0]+"\n")
			for _, line := range lines[1:] {
				parts = append(parts, strings.Repeat(" ", helpPosition)+line+"\n")
			}
		}
	} else if !strings.HasSuffix(header, "\n") {
		parts = append(parts, "\n")
	}
	if action.Kind == "subparsers" {
		f.currentIndent += 2
		for _, choice := range action.Display {
			parts = append(parts, f.formatAction(pseudo(choice)))
		}
		f.currentIndent -= 2
	}
	return strings.Join(parts, "")
}

func pseudo(choice DisplayChoice) *Action {
	return &Action{
		Kind:    "positional",
		Dest:    choice.Name,
		Metavar: choice.Name,
		Help:    choice.Help,
	}
}

// invocation entspricht HelpFormatter._format_action_invocation.
func (f *helpFormatter) invocation(action *Action) string {
	if len(action.OptionStrings) == 0 {
		return action.metavarText(action.Dest)
	}
	if action.Nargs == "0" {
		return strings.Join(action.OptionStrings, ", ")
	}
	argsString := action.formatArgs(strings.ToUpper(action.Dest))
	var parts []string
	for _, option := range action.OptionStrings {
		parts = append(parts, option+" "+argsString)
	}
	return strings.Join(parts, ", ")
}

func (a *Action) metavarText(fallback string) string {
	if a.Metavar != "" {
		return a.Metavar
	}
	if a.Choices != nil {
		return "{" + strings.Join(a.Choices, ",") + "}"
	}
	return fallback
}

// formatArgs entspricht HelpFormatter._format_args.
func (a *Action) formatArgs(defaultMetavar string) string {
	metavar := a.metavarText(defaultMetavar)
	switch a.Nargs {
	case "":
		return metavar
	case "?":
		return "[" + metavar + "]"
	case "+":
		return metavar + " [" + metavar + " ...]"
	case "*":
		return "[" + metavar + " [" + metavar + " ...]]"
	case "A...":
		return metavar + " ..."
	default:
		return metavar
	}
}

// usage entspricht HelpFormatter._format_usage.
func (f *helpFormatter) usage(t *Tree) string {
	const prefix = "usage: "
	if t.UsageText != nil {
		usage := strings.ReplaceAll(*t.UsageText, "%(prog)s", f.prog)
		return prefix + usage + "\n\n"
	}
	if len(t.Actions) == 0 {
		return prefix + f.prog + "\n\n"
	}
	var optionals, positionals []*Action
	for _, action := range t.Actions {
		if len(action.OptionStrings) > 0 {
			optionals = append(optionals, action)
		} else {
			positionals = append(positionals, action)
		}
	}
	actionUsage := f.formatActionsUsage(append(append([]*Action(nil), optionals...), positionals...), t.Groups)
	usage := strings.TrimSpace(strings.Join([]string{f.prog, actionUsage}, " "))
	textWidth := f.width - f.currentIndent
	if runeLen(prefix)+runeLen(usage) > textWidth {
		optionalUsage := f.formatActionsUsage(optionals, t.Groups)
		positionalUsage := f.formatActionsUsage(positionals, t.Groups)
		optionalParts := splitUsageParts(optionalUsage)
		positionalParts := splitUsageParts(positionalUsage)
		getLines := func(parts []string, indent string, prefix *string) []string {
			var lines []string
			var line []string
			lineLen := runeLen(indent) - 1
			if prefix != nil {
				lineLen = runeLen(*prefix) - 1
			}
			for _, part := range parts {
				if lineLen+1+runeLen(part) > textWidth && len(line) > 0 {
					lines = append(lines, indent+strings.Join(line, " "))
					line = nil
					lineLen = runeLen(indent) - 1
				}
				line = append(line, part)
				lineLen += runeLen(part) + 1
			}
			if len(line) > 0 {
				lines = append(lines, indent+strings.Join(line, " "))
			}
			if prefix != nil && len(lines) > 0 {
				lines[0] = lines[0][runeLen(indent):]
			}
			return lines
		}
		if runeLen(prefix)+runeLen(f.prog) <= int(float64(textWidth)*0.75) {
			indent := strings.Repeat(" ", runeLen(prefix)+runeLen(f.prog)+1)
			var lines []string
			if len(optionalParts) > 0 {
				lines = getLines(append([]string{f.prog}, optionalParts...), indent, new(prefix))
				lines = append(lines, getLines(positionalParts, indent, nil)...)
			} else if len(positionalParts) > 0 {
				lines = getLines(append([]string{f.prog}, positionalParts...), indent, new(prefix))
			} else {
				lines = []string{f.prog}
			}
			usage = strings.Join(lines, "\n")
		} else {
			indent := strings.Repeat(" ", runeLen(prefix))
			parts := append(append([]string(nil), optionalParts...), positionalParts...)
			lines := getLines(parts, indent, nil)
			if len(lines) > 1 {
				lines = nil
				lines = append(lines, getLines(optionalParts, indent, nil)...)
				lines = append(lines, getLines(positionalParts, indent, nil)...)
			}
			usage = strings.Join(append([]string{f.prog}, lines...), "\n")
		}
	}
	return prefix + usage + "\n\n"
}

func opening(existing, bracket string) string {
	if existing == "" {
		return bracket
	}
	return " " + bracket
}

func closing(existing, bracket string) string {
	return existing + bracket
}

// formatActionsUsage entspricht HelpFormatter._format_actions_usage.
func (f *helpFormatter) formatActionsUsage(actions []*Action, groups []Group) string {
	inGroup := map[*Action]bool{}
	inserts := map[int]string{}
	for _, group := range groups {
		members := group.Actions
		if len(members) == 0 {
			continue
		}
		start := indexAction(actions, members[0])
		if start < 0 {
			continue
		}
		end := start + len(members)
		if end > len(actions) {
			continue
		}
		mismatch := false
		for i, member := range members {
			if actions[start+i] != member {
				mismatch = true
				break
			}
		}
		if mismatch {
			continue
		}
		exposed := 0
		for _, member := range members {
			inGroup[member] = true
			if !member.Suppress {
				exposed++
			}
		}
		if exposed == 0 {
			continue
		}
		if !group.Required {
			inserts[start] += opening(inserts[start], "[")
			inserts[end] += closing(inserts[end], "]")
		} else if exposed > 1 {
			inserts[start] += opening(inserts[start], "(")
			inserts[end] += closing(inserts[end], ")")
		}
		for i := start + 1; i < end; i++ {
			inserts[i] = "|"
		}
	}

	var parts []*string
	for i, action := range actions {
		if action.Suppress {
			parts = append(parts, nil)
			if inserts[i] == "|" {
				delete(inserts, i)
			} else if inserts[i+1] == "|" {
				delete(inserts, i+1)
			}
			continue
		}
		var part string
		if len(action.OptionStrings) == 0 {
			part = action.formatArgs(action.Dest)
			if inGroup[action] && strings.HasPrefix(part, "[") && strings.HasSuffix(part, "]") {
				part = part[1 : len(part)-1]
			}
		} else {
			option := action.OptionStrings[0]
			if action.Nargs == "0" {
				part = option
			} else {
				part = option + " " + action.formatArgs(strings.ToUpper(action.Dest))
			}
			if !action.Required && !inGroup[action] {
				part = "[" + part + "]"
			}
		}
		parts = append(parts, new(part))
	}
	keys := make([]int, 0, len(inserts))
	for key := range inserts {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	slices.Reverse(keys)
	for _, key := range keys {
		value := inserts[key]
		parts = insertStringPtr(parts, key, new(value))
	}
	var items []string
	for _, part := range parts {
		if part != nil {
			items = append(items, *part)
		}
	}
	text := strings.Join(items, " ")
	text = regexpOpen.ReplaceAllString(text, "$1")
	text = regexpClose.ReplaceAllString(text, "$1")
	text = regexpEmpty.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

func indexAction(actions []*Action, action *Action) int {
	for i, candidate := range actions {
		if candidate == action {
			return i
		}
	}
	return -1
}

func insertStringPtr(items []*string, index int, value *string) []*string {
	if index > len(items) {
		index = len(items)
	}
	items = append(items, nil)
	copy(items[index+1:], items[index:])
	items[index] = value
	return items
}

func splitUsageParts(usage string) []string {
	var parts []string
	index := 0
	for index < len(usage) {
		if usage[index] == ' ' {
			index++
			continue
		}
		open := usage[index]
		if open == '(' || open == '[' {
			close := byte(')')
			if open == '[' {
				close = ']'
			}
			start := index
			depth := 0
			for index < len(usage) {
				switch usage[index] {
				case open:
					depth++
				case close:
					depth--
				}
				index++
				if depth == 0 {
					for index < len(usage) && usage[index] == close {
						index++
					}
					if index == len(usage) || usage[index] == ' ' {
						break
					}
					depth = 1
				}
			}
			parts = append(parts, usage[start:index])
			continue
		}
		start := index
		for index < len(usage) && usage[index] != ' ' {
			index++
		}
		parts = append(parts, usage[start:index])
	}
	return parts
}
