// `blueprint add|edit|rm` und `agent add|edit|rm`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/config"
)

// blueprintWrite verteilt die schreibenden Unterbefehle von `blueprint`.
func blueprintWrite(action string, args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--role", "--color", "--argv-json", "--prompt-text", "--rename", "--from"}})
	if err != nil {
		return errDelegate
	}
	switch action {
	case "add":
		if len(p.rest) != 1 || !present(p, "--role", "--argv-json", "--from") {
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
		entry, err := config.AddBlueprint(db, actor, p.rest[0], p.values["--role"],
			optional(p, "--color"), p.values["--argv-json"], optional(p, "--prompt-text"))
		if err != nil {
			return configError(err)
		}
		name, _ := stringOrEmpty(entry.Obj.GetOr("name"))
		role, _ := stringOrEmpty(entry.Obj.GetOr("role"))
		color, _ := stringOrEmpty(entry.Obj.GetOr("color"))
		prompt, _ := stringOrEmpty(entry.Obj.GetOr("prompt"))
		fmt.Fprintf(env.Stdout, "Blaupause „%s“ angelegt: Rolle %s, Farbe %s, Prompt %s\n",
			name, role, color, prompt)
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
		text, err := config.EditBlueprint(db, actor, p.rest[0], optional(p, "--rename"),
			optional(p, "--role"), optional(p, "--color"), optional(p, "--argv-json"),
			optional(p, "--prompt-text"))
		if err != nil {
			return configError(err)
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	// rm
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
	rel, err := config.RemoveBlueprint(db, actor, p.rest[0])
	if err != nil {
		return configError(err)
	}
	fmt.Fprintf(env.Stdout, "Blaupause „%s“ entfernt; Prompt %s bleibt erhalten\n", p.rest[0], rel)
	return nil
}

// agentWrite verteilt die schreibenden Unterbefehle von `agent`.
func agentWrite(action string, args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--role", "--color", "--argv-json", "--prompt-text", "--rename", "--from"}})
	if err != nil {
		return errDelegate
	}
	switch action {
	case "add":
		if len(p.rest) != 1 || !present(p, "--role", "--argv-json", "--from") {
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
		entry, err := config.AddAgent(db, actor, p.rest[0], p.values["--role"],
			optional(p, "--color"), p.values["--argv-json"], optional(p, "--prompt-text"))
		if err != nil {
			return configError(err)
		}
		name, _ := stringOrEmpty(entry.Obj.GetOr("name"))
		role, _ := stringOrEmpty(entry.Obj.GetOr("role"))
		color, _ := stringOrEmpty(entry.Obj.GetOr("color"))
		prompt, _ := stringOrEmpty(entry.Obj.GetOr("prompt"))
		fmt.Fprintf(env.Stdout, "Agent „%s“ angelegt: Rolle %s, Farbe %s, Prompt %s\n",
			name, role, color, prompt)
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
		text, err := config.EditAgent(db, actor, p.rest[0], optional(p, "--rename"),
			optional(p, "--role"), optional(p, "--color"), optional(p, "--argv-json"),
			optional(p, "--prompt-text"))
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
	rel, err := config.RemoveAgent(db, actor, p.rest[0])
	if err != nil {
		return configError(err)
	}
	fmt.Fprintf(env.Stdout, "Agent „%s“ entfernt; Prompt %s bleibt erhalten\n", p.rest[0], rel)
	return nil
}
