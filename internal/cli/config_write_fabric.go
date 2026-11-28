// `fabric add|edit|rm`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/config"
)

// fabricWrite verteilt die schreibenden Unterbefehle von `fabric`.
func fabricWrite(action string, args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--note", "--rename", "--from"}})
	if err != nil {
		return errDelegate
	}
	switch action {
	case "add":
		if len(p.rest) != 1 || !present(p, "--from") {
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
		entry, err := config.AddFabric(db, actor, p.rest[0], optional(p, "--note"))
		if err != nil {
			return configError(err)
		}
		name, _ := stringOrEmpty(entry.Obj.GetOr("name"))
		note, _ := stringOrEmpty(entry.Obj.GetOr("note"))
		line := "Fabric „" + name + "“ angelegt"
		if note != "" {
			line += ": " + note
		}
		fmt.Fprintln(env.Stdout, line)
		return nil
	case "edit":
		if len(p.rest) != 1 || !present(p, "--from") {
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
		text, err := config.EditFabric(db, actor, p.rest[0], optional(p, "--rename"), optional(p, "--note"))
		if err != nil {
			return configError(err)
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(p.rest) != 1 || !present(p, "--from") {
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
	if _, err := config.RemoveFabric(db, actor, p.rest[0]); err != nil {
		return configError(err)
	}
	fmt.Fprintf(env.Stdout, "Fabric „%s“ entfernt\n", p.rest[0])
	return nil
}
