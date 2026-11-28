// `repo add` und `repo set`: Repo anlegen/aufnehmen und `.fabric`-Dateien
// schreiben. `repo test` braucht die Pipeline (Phase 4) und bleibt bei der
// Python-CLI.
package cli

import (
	"errors"
	"fmt"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/repowrite"
)

// repoWrite verteilt die schreibenden Unterbefehle von `repo`.
func repoWrite(action string, args []string, env Env) error {
	switch action {
	case "add":
		p, err := parse(args, spec{
			switches: []string{"--new", "--init", "--json"},
			values:   []string{"--team", "--from"},
		})
		if err != nil || len(p.rest) != 1 || !present(p, "--team", "--from") {
			return errDelegate
		}
		if p.switches["--new"] && p.switches["--init"] {
			// argparse: „nicht zusammen mit … erlaubt“.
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
		result, err := repowrite.AddRepo(db, actor, p.rest[0], p.values["--team"],
			p.switches["--new"], p.switches["--init"])
		if err != nil {
			return repoWriteError(err)
		}
		if p.switches["--json"] {
			text, err := pyjson.MarshalString(pyjson.New().
				Set("path", result.Path).
				Set("team", result.Team).
				Set("created", result.Created).
				Set("initialized", result.Initialized).
				Set("branch", result.Branch))
			if err != nil {
				return err
			}
			fmt.Fprintln(env.Stdout, text)
			return nil
		}
		state := "bestehend"
		switch {
		case result.Created:
			state = "neu angelegt"
		case result.Initialized:
			state = "initialisiert"
		}
		fmt.Fprintf(env.Stdout, "Repo %s zu Team %s hinzugefügt (%s)\n",
			result.Path, result.Team, state)
		return nil
	case "set":
		p, err := parse(args, spec{values: []string{"--text", "--from"}})
		if err != nil || len(p.rest) != 2 || !present(p, "--text", "--from") {
			return errDelegate
		}
		if !repoKind(p.rest[1]) {
			// argparse `choices`: unbekannte Datei meldet die Python-CLI.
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
		target, err := repowrite.SetFile(db, p.rest[0], p.rest[1], p.values["--text"], actor)
		if err != nil {
			return repoWriteError(err)
		}
		fmt.Fprintf(env.Stdout, "%s gespeichert\n", target)
		return nil
	}
	return errDelegate
}

// repoKind meldet, ob die Datei in der Auswahl von `repo set` liegt.
func repoKind(kind string) bool {
	for _, allowed := range repowrite.Files {
		if kind == allowed {
			return true
		}
	}
	return false
}

// repoWriteError macht Fehler aus internal/repowrite und dem Roster zu
// „Fehler: …“; die Delegationsmarke bleibt.
func repoWriteError(err error) error {
	var reported *repowrite.Error
	if errors.As(err, &reported) {
		return UserError{Msg: reported.Msg}
	}
	return configError(err)
}
