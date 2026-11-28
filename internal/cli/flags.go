package cli

import (
	"slices"
	"strings"
)

// spec beschreibt die Optionen eines Befehls: Schalter ohne Wert und
// Optionen mit Wert, jeweils mit führendem `--`.
type spec struct {
	switches []string
	values   []string
}

// parsed ist das Ergebnis von parse.
type parsed struct {
	switches map[string]bool
	values   map[string]string
	rest     []string
}

// parse liest `--schalter`, `--option WERT` und `--option=WERT`. Alles, was
// es nicht genau kennt (Abkürzungen, `-h`, unbekannte Optionen), führt zu
// errDelegate: Fehlermeldungen und Hilfe bleiben dann die der Python-CLI.
func parse(args []string, s spec) (parsed, error) {
	out := parsed{switches: map[string]bool{}, values: map[string]string{}}
	isSwitch := func(name string) bool { return slices.Contains(s.switches, name) }
	isValue := func(name string) bool { return slices.Contains(s.values, name) }
	// Klassische Schleife: Ein Optionswert überspringt das nächste Argument.
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			// argparse behält ein abschließendes `--` als unbekanntes Argument
			// (Exit 2); diese Meldung gehört der Python-CLI.
			if i+1 >= len(args) {
				return parsed{}, errDelegate
			}
			out.rest = append(out.rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out.rest = append(out.rest, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch {
		case isSwitch(name) && !hasValue:
			out.switches[name] = true
		case isValue(name) && hasValue:
			out.values[name] = value
		case isValue(name) && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			out.values[name] = args[i+1]
			i++
		default:
			return parsed{}, errDelegate
		}
	}
	return out, nil
}
