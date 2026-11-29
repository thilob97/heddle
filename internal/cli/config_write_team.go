// `team add|edit|rm`.
package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/config"
)

// teamWrite verteilt die schreibenden Unterbefehle von `team`.
func teamWrite(action string, args []string, env Env) error {
	p, repos, err := parseRepos(args, spec{values: []string{
		"--members-json", "--reviewer", "--fabric", "--max-sessions",
		"--orchestrator-argv-json", "--orchestrator-prompt", "--rename",
		"--brief", "--brief-file", "--from",
	}})
	if err != nil {
		return errDelegate
	}
	switch action {
	case "add":
		if len(p.rest) != 1 || repos == nil || !present(p, "--members-json", "--reviewer", "--from") {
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
		entry, err := config.AddTeam(db, actor, p.rest[0], repos,
			p.values["--members-json"], optional(p, "--orchestrator-argv-json"),
			optional(p, "--orchestrator-prompt"), optional(p, "--reviewer"),
			optional(p, "--max-sessions"), optional(p, "--fabric"))
		if err != nil {
			return configError(err)
		}
		name, _ := stringOrEmpty(entry.Obj.GetOr("name"))
		reposValue := entry.Obj.GetOr("repos").ItemsOrNil()
		members, err := teamMemberNames(entry)
		if err != nil {
			return err
		}
		reviewer, _ := stringOrEmpty(entry.Obj.GetOr("reviewer"))
		limit, _ := stringOrEmpty(entry.Obj.GetOr("max_sessions"))
		fmt.Fprintf(env.Stdout, "Team „%s“ angelegt: %d Repo(s), Mitglieder %s, Prüfer %s, max_sessions %s\n",
			name, len(reposValue), members, reviewer, limit)
		return nil
	case "edit":
		if len(p.rest) != 1 || !present(p, "--from") {
			return errDelegate
		}
		if _, brief := p.values["--brief"]; brief {
			if _, file := p.values["--brief-file"]; file {
				// argparse: „nicht zusammen mit … erlaubt“.
				return errDelegate
			}
		}
		var brief *string
		if path, ok := p.values["--brief-file"]; ok {
			text, err := readBriefFile(path)
			if err != nil {
				return err
			}
			brief = &text
		} else {
			brief = optional(p, "--brief")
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
		text, err := config.EditTeam(db, actor, p.rest[0], optional(p, "--rename"),
			repos, optional(p, "--members-json"), optional(p, "--orchestrator-argv-json"),
			optional(p, "--orchestrator-prompt"), optional(p, "--reviewer"),
			optional(p, "--max-sessions"), brief, optional(p, "--fabric"))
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
	if _, err := config.RemoveTeam(db, actor, p.rest[0]); err != nil {
		return configError(err)
	}
	fmt.Fprintf(env.Stdout, "Team „%s“ entfernt\n", p.rest[0])
	return nil
}

// readBriefFile liest --brief-file wie `open(path, encoding="utf-8").read()`
// und meldet einen Lesefehler im Python-Wortlaut (OSError).
func readBriefFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			text := errno.Error()
			if text != "" {
				text = strings.ToUpper(text[:1]) + text[1:]
			}
			return "", UserError{Msg: fmt.Sprintf(
				"Brief-Datei %s ist nicht lesbar: [Errno %d] %s: %s",
				path, int(errno), text, pythonQuote(path))}
		}
		return "", errDelegate
	}
	if !utf8.Valid(data) {
		return "", errDelegate
	}
	return string(data), nil
}

// pythonQuote bildet repr() für einen Pfad nach (einfache Anführungszeichen).
func pythonQuote(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	text = strings.ReplaceAll(text, "'", `\'`)
	return "'" + text + "'"
}
