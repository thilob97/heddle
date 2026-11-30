// `prompt set` und `template set`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/config"
)

// promptSet speichert den Prompt-Text und warnt bei unbekannten Platzhaltern.
func promptSet(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--text", "--team", "--from"}})
	if err != nil {
		return errUsage
	}
	if len(p.rest) != 1 || !present(p, "--text", "--from") {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	// Der Roster wird vor der Prüfung des Akteurs geladen; eine fällige
	// Migration wird dabei schon geschrieben.
	session, err := config.LoadForPrompt(db)
	if err != nil {
		return configError(err)
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	path, size, unknown, err := session.SavePrompt(db, actor, p.rest[0],
		p.values["--text"], optional(p, "--team"))
	if err != nil {
		return configError(err)
	}
	if len(unknown) > 0 {
		fmt.Fprintf(env.Stderr,
			"Warnung: unbekannte Platzhalter in „%s“: %s; bekannt sind: %s\n",
			p.rest[0], config.PlaceholderList(unknown), config.KnownPlaceholderList())
	}
	fmt.Fprintf(env.Stdout, "Prompt „%s“ gespeichert (%d Bytes): %s\n", p.rest[0], size, path)
	return nil
}

// templateSet speichert den Vorlagentext.
func templateSet(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--text", "--from"}})
	if err != nil {
		return errUsage
	}
	if len(p.rest) != 1 || !present(p, "--text", "--from") {
		return errUsage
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
	path, size, err := config.SaveTemplate(db, actor, p.rest[0], p.values["--text"])
	if err != nil {
		return configError(err)
	}
	fmt.Fprintf(env.Stdout, "Vorlage „%s“ gespeichert (%d Bytes): %s\n", p.rest[0], size, path)
	return nil
}
