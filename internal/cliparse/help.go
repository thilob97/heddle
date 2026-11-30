package cliparse

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	usagePrefix = "Aufruf: "
	helpAction  = "Hilfe anzeigen"
)

// Help liefert die vollständige Hilfe des Parsers für die angegebene
// Terminalbreite (COLUMNS).
func (t *Tree) Help(columns int) string {
	if columns <= 0 {
		columns = 80
	}
	var text strings.Builder
	text.WriteString(t.Usage(columns))
	text.WriteString("\n")
	if t.Description != nil && strings.TrimSpace(*t.Description) != "" {
		text.WriteString(wrapText(*t.Description, columns))
		text.WriteString("\n\n")
	}
	if len(t.Commands) > 0 {
		text.WriteString(section("Befehle", t.commandHelp(), columns))
	}
	if len(t.Arguments) > 0 {
		text.WriteString(section("Argumente", t.argumentHelp(), columns))
	}
	text.WriteString(section("Optionen", t.optionHelp(), columns))
	out := text.String()
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return strings.TrimRight(out, "\n") + "\n"
}

// Usage liefert nur die Aufrufzeile(n).
func (t *Tree) Usage(columns int) string {
	if columns <= 0 {
		columns = 80
	}
	parts := append([]string{t.Program}, t.usageParts()...)
	return wrapParts(parts, usagePrefix, columns)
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

// ColumnsFor bestimmt die Breite für einen Ausgabestrom (Tests, Puffer):
// COLUMNS, sonst das Terminal des Stroms, sonst 80.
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

// usageParts baut die Aufrufbausteine in der Reihenfolge Optionen, Gruppen,
// Argumente bzw. Unterbefehl.
func (t *Tree) usageParts() []string {
	parts := []string{"[-h]"}
	handled := map[*Option]bool{}
	for _, option := range t.Options {
		if option.Hidden || handled[option] {
			continue
		}
		group := t.groupFor(option.Name)
		if group == nil {
			parts = append(parts, option.usage())
			continue
		}
		var members []*Option
		for _, name := range group.Members {
			member := t.optionByName[name]
			if member == nil || member.Hidden {
				continue
			}
			members = append(members, member)
			handled[member] = true
		}
		switch len(members) {
		case 0:
		case 1:
			parts = append(parts, members[0].usage())
		default:
			joined := make([]string, len(members))
			for i, member := range members {
				joined[i] = member.usageBare()
			}
			text := strings.Join(joined, " | ")
			if group.Required {
				text = "(" + text + ")"
			} else {
				text = "[" + text + "]"
			}
			parts = append(parts, text)
		}
	}
	if len(t.Commands) > 0 {
		parts = append(parts, t.CommandLabel, "...")
	}
	for _, argument := range t.Arguments {
		if argument.Arity == "optional" {
			parts = append(parts, "["+argument.displayName()+"]")
		} else {
			parts = append(parts, argument.displayName())
		}
	}
	return parts
}

func (t *Tree) groupFor(name string) *Group {
	for i := range t.Groups {
		if groupContains(t.Groups[i], name) {
			return &t.Groups[i]
		}
	}
	return nil
}

// usage liefert den Baustein einer Option in der Aufrufzeile.
func (o *Option) usage() string {
	text := o.usageBare()
	if !o.Required {
		text = "[" + text + "]"
	}
	return text
}

func (o *Option) usageBare() string {
	flag := o.Flags[0]
	switch o.Arity {
	case "none":
		return flag
	case "optional":
		return flag + " [" + o.labelText() + "]"
	case "oneOrMore":
		return flag + " " + o.labelText() + " [" + o.labelText() + " ...]"
	default:
		return flag + " " + o.labelText()
	}
}

// helpInvocation liefert die Schreibweise im Optionen-Abschnitt.
func (o *Option) helpInvocation() string {
	var parts []string
	for _, flag := range o.Flags {
		switch o.Arity {
		case "none":
			parts = append(parts, flag)
		case "optional":
			parts = append(parts, flag+" ["+o.labelText()+"]")
		case "oneOrMore":
			parts = append(parts, flag+" "+o.labelText()+" ["+o.labelText()+" ...]")
		default:
			parts = append(parts, flag+" "+o.labelText())
		}
	}
	return strings.Join(parts, ", ")
}

func (o *Option) labelText() string {
	if o.Label != "" {
		return o.Label
	}
	if len(o.Choices) > 0 {
		return "{" + strings.Join(o.Choices, ",") + "}"
	}
	return strings.ToUpper(o.Name)
}

type helpEntry struct {
	invocation string
	help       string
}

func (t *Tree) commandHelp() []helpEntry {
	var entries []helpEntry
	for _, command := range t.Commands {
		if command.Hidden {
			continue
		}
		help := ""
		if command.Help != nil {
			help = *command.Help
		}
		entries = append(entries, helpEntry{invocation: command.Name, help: help})
	}
	return entries
}

func (t *Tree) argumentHelp() []helpEntry {
	var entries []helpEntry
	for _, argument := range t.Arguments {
		help := ""
		if argument.Help != nil {
			help = *argument.Help
		}
		entries = append(entries, helpEntry{invocation: argument.displayName(), help: help})
	}
	return entries
}

func (t *Tree) optionHelp() []helpEntry {
	entries := []helpEntry{{invocation: "-h, --help", help: helpAction}}
	for _, option := range t.Options {
		if option.Hidden {
			continue
		}
		help := ""
		if option.Help != nil {
			help = *option.Help
		}
		entries = append(entries, helpEntry{invocation: option.helpInvocation(), help: help})
	}
	return entries
}

// section schreibt einen Hilfeabschnitt mit ausgerichteten Einträgen.
func section(title string, entries []helpEntry, columns int) string {
	if len(entries) == 0 {
		return ""
	}
	widest := 0
	for _, entry := range entries {
		widest = max(widest, utf8.RuneCountInString(entry.invocation))
	}
	helpColumn := min(2+widest+2, 32)
	var text strings.Builder
	text.WriteString(title)
	text.WriteString(":\n")
	for _, entry := range entries {
		indent := "  " + entry.invocation
		if entry.help == "" {
			text.WriteString(indent)
			text.WriteString("\n")
			continue
		}
		if utf8.RuneCountInString(indent) < helpColumn {
			text.WriteString(indent)
			text.WriteString(strings.Repeat(" ", helpColumn-utf8.RuneCountInString(indent)))
		} else {
			text.WriteString(indent)
			text.WriteString("\n")
			text.WriteString(strings.Repeat(" ", helpColumn))
		}
		width := max(columns-helpColumn, 20)
		wrapped := wrapText(entry.help, width)
		wrapped = strings.ReplaceAll(wrapped, "\n", "\n"+strings.Repeat(" ", helpColumn))
		text.WriteString(wrapped)
		text.WriteString("\n")
	}
	text.WriteString("\n")
	return text.String()
}

// wrapParts schreibt die Aufrufbausteine; ein Baustein bleibt zusammen.
func wrapParts(parts []string, prefix string, columns int) string {
	if len(parts) == 0 {
		return prefix + "\n"
	}
	indent := strings.Repeat(" ", utf8.RuneCountInString(prefix))
	var lines []string
	line := parts[0]
	for _, part := range parts[1:] {
		limit := columns - utf8.RuneCountInString(indent)
		if len(lines) == 0 {
			limit = columns - utf8.RuneCountInString(prefix)
		}
		if utf8.RuneCountInString(line)+1+utf8.RuneCountInString(part) > limit {
			lines = append(lines, line)
			line = part
			continue
		}
		line += " " + part
	}
	lines = append(lines, line)
	return prefix + strings.Join(lines, "\n"+indent) + "\n"
}

// wrapText bricht Text an Wortgrenzen auf die angegebene Breite um.
func wrapText(text string, columns int) string {
	if columns < 10 {
		columns = 10
	}
	words := strings.Fields(text)
	var lines []string
	line := ""
	for _, word := range words {
		switch {
		case line == "":
			line = word
		case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= columns:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
