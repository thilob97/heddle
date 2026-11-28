// Gemeinsame Helfer der schreibenden Pflegebefehle: Akteur, mehrfache
// `--repo`-Werte und die Weitergabe an die Python-CLI, wo argparse genauere
// Meldungen hat.
package cli

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/roster"
)

// present meldet, ob alle genannten Optionen gesetzt wurden. Fehlt eine,
// übernimmt die Python-CLI: ihre argparse-Meldung nennt alle fehlenden
// Argumente auf einmal.
func present(p parsed, names ...string) bool {
	for _, name := range names {
		if _, ok := p.values[name]; !ok {
			return false
		}
	}
	return true
}

// optional liefert den Optionswert oder nil, wenn die Option fehlt.
func optional(p parsed, name string) *string {
	value, ok := p.values[name]
	if !ok {
		return nil
	}
	return &value
}

// writeActor entspricht cli._require_actor.
func writeActor(p parsed) (string, error) {
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		return "", UserError{Msg: "--from NAME fehlt: wer schreibt?"}
	}
	return actor, nil
}

// configError macht Roster-Fehler zu „Fehler: …“; alles andere bleibt.
func configError(err error) error { return rosterUserError(err) }

// parseRepos liest die Optionen eines Team-Befehls samt `--repo` mit
// beliebig vielen Pfaden (argparse `nargs="+" action="extend"`).
func parseRepos(args []string, s spec) (parsed, []string, error) {
	out := parsed{switches: map[string]bool{}, values: map[string]string{}}
	var repos []string
	hasRepos := false
	isSwitch := func(name string) bool { return containsName(s.switches, name) }
	isValue := func(name string) bool { return containsName(s.values, name) }
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 >= len(args) {
				return parsed{}, nil, errDelegate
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
		case name == "--repo" && hasValue:
			repos = append(repos, value)
			hasRepos = true
		case name == "--repo":
			collected := []string{}
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				collected = append(collected, args[i])
			}
			if len(collected) == 0 {
				return parsed{}, nil, errDelegate
			}
			repos = append(repos, collected...)
			hasRepos = true
		case isSwitch(name) && !hasValue:
			out.switches[name] = true
		case isValue(name) && hasValue:
			out.values[name] = value
		case isValue(name) && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			out.values[name] = args[i+1]
			i++
		default:
			return parsed{}, nil, errDelegate
		}
	}
	if !hasRepos {
		return out, nil, nil
	}
	return out, repos, nil
}

func containsName(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// readTextFile liest eine UTF-8-Datei für --text-file/--brief-file. Fehler
// und ungültiges UTF-8 übernimmt die Python-CLI, damit ihre Meldung bleibt.
func readTextFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errDelegate
	}
	if !utf8.Valid(data) {
		return "", errDelegate
	}
	return string(data), nil
}

// teamMemberNames entspricht der Mitgliederausgabe von `team add`.
func teamMemberNames(entry roster.Value) (string, error) {
	names := []string{}
	for _, member := range entry.Obj.GetOr("members").ItemsOrNil() {
		if !member.IsObject() {
			continue
		}
		name, err := stringOrEmpty(member.Obj.GetOr("blueprint"))
		if err != nil {
			return "", configError(err)
		}
		names = append(names, name)
	}
	return strings.Join(names, ", "), nil
}

// stringOrEmpty entspricht `str(wert or "")`.
func stringOrEmpty(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "", nil
	}
	return value.PyStr()
}
