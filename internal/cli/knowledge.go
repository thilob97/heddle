// `knowledge list|add|note|rm`: der Wissensordner `.fabric/knowledge/`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/repowrite"
)

func init() { register("knowledge", cmdKnowledge) }

// cmdKnowledge verteilt die Unterbefehle von `knowledge`.
func cmdKnowledge(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	action := args[0]
	if action == "list" {
		p, err := parse(args[1:], spec{switches: []string{"--json"}})
		if err != nil || len(p.rest) != 1 {
			return errDelegate
		}
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		if _, _, ok := reports.KnowledgePath(p.rest[0]); !ok {
			return UserError{Msg: fmt.Sprintf("„%s“ ist keine Git-Wurzel",
				repowrite.AbsUserPath(p.rest[0]))}
		}
		rows, err := reports.KnowledgeFiles(p.rest[0])
		if err != nil {
			return reportsUserError(err)
		}
		if p.switches["--json"] {
			array := pyjson.Array{}
			for _, row := range rows {
				array = append(array, pyjson.New().
					Set("name", row.Name).
					Set("size", row.Size).
					Set("kind", row.Kind))
			}
			text, err := pyjson.MarshalString(array)
			if err != nil {
				return err
			}
			fmt.Fprintln(env.Stdout, text)
			return nil
		}
		if len(rows) == 0 {
			fmt.Fprintln(env.Stdout, "Keine Wissensdateien")
			return nil
		}
		for _, row := range rows {
			fmt.Fprintf(env.Stdout, "%s · %d · %s\n", row.Name, row.Size, row.Kind)
		}
		return nil
	}

	p, err := parse(args[1:], knowledgeSpec(action))
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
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
	var target string
	switch action {
	case "add":
		target, err = repowrite.KnowledgeAdd(db, p.rest[0], p.rest[1],
			p.values["--name"], p.switches["--force"], actor)
	case "note":
		if !present(p, "--text") {
			return errDelegate
		}
		target, err = repowrite.KnowledgeNote(db, p.rest[0], p.rest[1],
			p.values["--text"], actor)
	case "rm":
		target, err = repowrite.KnowledgeRemove(db, p.rest[0], p.rest[1], actor)
	default:
		return errDelegate
	}
	if err != nil {
		return repoWriteError(err)
	}
	switch action {
	case "add":
		fmt.Fprintf(env.Stdout, "%s hinzugefügt\n", target)
	case "note":
		fmt.Fprintf(env.Stdout, "%s angelegt\n", target)
	default:
		fmt.Fprintf(env.Stdout, "%s entfernt\n", target)
	}
	return nil
}

// knowledgeSpec nennt die Optionen der schreibenden Unterbefehle.
func knowledgeSpec(action string) spec {
	switch action {
	case "add":
		return spec{switches: []string{"--force"}, values: []string{"--name", "--from"}}
	case "note":
		return spec{values: []string{"--text", "--from"}}
	case "rm":
		return spec{values: []string{"--from"}}
	}
	return spec{}
}
