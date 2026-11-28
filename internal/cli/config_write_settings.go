// `settings set`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/config"
)

func init() { register("settings", cmdSettings) }

// cmdSettings entspricht cli.cmd_settings.
func cmdSettings(args []string, env Env) error {
	if len(args) == 0 || args[0] != "set" {
		return errDelegate
	}
	p, err := parse(args[1:], spec{values: []string{"--team", "--from"}})
	if err != nil {
		return errDelegate
	}
	if len(p.rest) != 2 || !present(p, "--from") {
		return errDelegate
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	text, err := config.SetSetting(db, actor, p.rest[0], p.rest[1], optional(p, "--team"))
	if err != nil {
		return configError(err)
	}
	fmt.Fprintln(env.Stdout, text)
	return nil
}
