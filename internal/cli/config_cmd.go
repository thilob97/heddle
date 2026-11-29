// `config`: Pfad, wirksame Werte und Vorlage der Konfigurationsdatei.
package cli

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/pyjson"
)

func init() {
	register("config", cmdConfig)
}

// cmdConfig entspricht den Aktionen `path`, `show` und `init`.
func cmdConfig(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "path":
		if len(args) > 1 {
			return errUsage
		}
		fmt.Fprintln(env.Stdout, envconfig.Path())
		return nil
	case "show":
		return configShow(args[1:], env)
	case "init":
		return configInit(args[1:], env)
	}
	return errUsage
}

func configShow(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	values, err := envconfig.Values()
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		rows := pyjson.Array{}
		for _, value := range values {
			rows = append(rows, pyjson.New().
				Set("key", value.Key).
				Set("env", value.Env).
				Set("value", value.Value).
				Set("source", string(value.Source)))
		}
		_, statErr := os.Stat(envconfig.Path())
		payload := pyjson.New().
			Set("path", envconfig.Path()).
			Set("datei", statErr == nil).
			Set("values", rows)
		text, err := pyjson.MarshalLine(payload)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(env.Stdout, text)
		return err
	}
	writer := tabwriter.NewWriter(env.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "SCHLÜSSEL\tWERT\tQUELLE")
	for _, value := range values {
		text := value.Value
		if text == "" {
			text = "(leer)"
		}
		fmt.Fprintf(writer, "%s\t%s\t%s\n", value.Key, text, value.Source)
	}
	return writer.Flush()
}

func configInit(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--force"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	path, err := envconfig.Init(p.switches["--force"])
	if err != nil {
		return UserError{Msg: err.Error()}
	}
	fmt.Fprintf(env.Stdout, "angelegt: %s\n", path)
	return nil
}
