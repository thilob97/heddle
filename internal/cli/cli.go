// Package cli verteilt Aufrufe auf die Befehle. Jeder Befehl des Vertrags läuft
// nativ; es gibt keine Weitergabe an eine Python-CLI mehr.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/argparse"
	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/ops"
	"github.com/thilob97/heddle/internal/store"
)

// Env bündelt Ein-/Ausgabe, damit Tests Befehle ohne Prozess prüfen können.
type Env struct {
	Stdout io.Writer
	Stderr io.Writer
}

// UserError ist ein erwarteter Fehler; er erscheint als
// „Fehler: …“ und endet mit Exit-Code 1.
type UserError struct{ Msg string }

func (e UserError) Error() string { return e.Msg }

// UsageError meldet ungültige Argumente; Run beendet mit Exit-Code 2 wie
// argparse.
type UsageError struct{ Msg string }

func (e UsageError) Error() string { return e.Msg }

// errUsage ist der gemeinsame Bedienfehler der Befehls-Parser.
var errUsage = UsageError{Msg: "ungültige Argumente"}

// ExitError beendet den Aufruf mit einem Code, ohne „Fehler: …“ zu drucken.
// Befehle wie `verify` melden ein rotes Prüfergebnis über die Ausgabe, nicht
// als Bedienfehler.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("Exit %d", e.Code) }

// Command führt einen Befehl aus.
type Command func(args []string, env Env) error

// commands sind die nativ umgesetzten Befehle nach ihrem ersten Wort. Jede
// Befehlsdatei meldet sich in init() über register an.
var commands = map[string]Command{}

func register(name string, command Command) {
	if _, dup := commands[name]; dup {
		panic("Befehl doppelt registriert: " + name)
	}
	commands[name] = command
}

// openDB öffnet die Ablage für einen Befehl. Eine fehlende oder alte Ablage
// legt heddle selbst an bzw. hebt sie (bootstrap). Die Nebenwirkungen jedes
// Aufrufs (Wächter, Wächter-Alarm) hat Run vorher selbst erledigt.
func openDB() (*store.DB, error) {
	if err := bootstrap.Ensure(); err != nil {
		return nil, err
	}
	return store.Open()
}

// Run führt einen Aufruf aus und liefert den Exit-Code.
func Run(args []string, env Env) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(env.Stdout, Version())
		return 0
	}
	args = normalizeArgv(args)
	// Hilfe und Bedienfehler entscheidet argparse: Wortlaut, Umbruch und
	// Exit-Code (0 bzw. 2) sind die der Python-CLI. Erst danach läuft der
	// native Befehl; gültige Aufrufe bleiben unverändert.
	if _, decision := argparse.Parse(args); decision != nil {
		return decision.WriteTo(env.Stdout, env.Stderr, argparse.ColumnsFor(env.Stdout))
	}
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, "Fehler: fehlende Argumente: BEFEHL")
		return 2
	}
	command, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(env.Stderr, "Fehler: unbekannter Befehl: %s\n", args[0])
		return 2
	}
	// Eine kaputte Konfigurationsdatei bricht jeden Befehl ab, bevor er
	// schreibt. `config path` und die Hilfe brauchen die Datei nicht.
	if !(args[0] == "config" && len(args) > 1 && args[1] == "path") {
		if err := envconfig.Load(); err != nil {
			fmt.Fprintf(env.Stderr, "Fehler: %v\n", err)
			return 1
		}
	}
	// Wie `heddle main()`: Wächter anlegen und den Wächter-Alarm
	// veröffentlichen, bevor der Befehl läuft.
	ops.Preflight(args)
	err := command(args[1:], env)
	switch {
	case err == nil:
		return 0
	}
	var usage UsageError
	if errors.As(err, &usage) {
		fmt.Fprintf(env.Stderr, "Fehler: %s\n", usage.Msg)
		return 2
	}
	var user UserError
	if errors.As(err, &user) {
		fmt.Fprintf(env.Stderr, "Fehler: %s\n", user.Msg)
		return 1
	}
	var exit ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	fmt.Fprintf(env.Stderr, "Fehler: %v\n", err)
	return 1
}

// DefaultEnv nutzt die Standardausgaben des Prozesses.
func DefaultEnv() Env { return Env{Stdout: os.Stdout, Stderr: os.Stderr} }

// normalizeArgv entspricht cli._normalize_argv: `decide T-1 …` ist die
// Kurzform für `decide propose T-1 …`; bei `wake` rücken Optionen vor die
// Positionals, damit argparse einen Text mit führendem `-` hinter `--`
// weiterhin dem optionalen TEXT zuordnet.
func normalizeArgv(args []string) []string {
	if len(args) == 0 {
		return args
	}
	if args[0] == "decide" {
		if len(args) > 1 {
			switch args[1] {
			case "propose", "confirm", "reject", "list", "-h", "--help":
				return args
			}
		}
		return append([]string{"decide", "propose"}, args[1:]...)
	}
	if args[0] != "wake" {
		return args
	}
	body := append([]string(nil), args[1:]...)
	var tail []string
	for index, token := range body {
		if token == "--" {
			body, tail = body[:index], body[index:]
			break
		}
	}
	var positionals, options []string
	for index := 0; index < len(body); {
		token := body[index]
		switch {
		case token == "--from":
			end := min(index+2, len(body))
			options = append(options, body[index:end]...)
			index += 2
		case strings.HasPrefix(token, "--from=") || token == "-h" || token == "--help" || token == "--retry":
			options = append(options, token)
			index++
		default:
			positionals = append(positionals, token)
			index++
		}
	}
	normalized := append([]string{"wake"}, options...)
	normalized = append(normalized, positionals...)
	return append(normalized, tail...)
}
