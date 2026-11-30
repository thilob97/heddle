// `map` und `issue list`: Projektkarte schreiben, offene GitHub-Issues lesen.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
)

func init() {
	register("map", cmdMap)
	register("issue", cmdIssue)
}

// cmdMap erneuert `.fabric/map.md` für den Repo-Pfad.
func cmdMap(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) > 1 {
		return errUsage
	}
	path := "."
	if len(p.rest) == 1 {
		path = p.rest[0]
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "heddle"
	}
	result, err := gitflow.BuildMap(path)
	if err != nil {
		return gitflowError(err)
	}
	if result.Changed {
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		if err := lifecycle.AppendStandaloneEvent(db, "config", "", actor, "",
			".fabric/map.md erneuert", ""); err != nil {
			return asUserError(err)
		}
	}
	state := "unverändert"
	if result.Changed {
		state = "geschrieben"
	}
	fmt.Fprintf(env.Stdout, "%s %s\n", result.Path, state)
	return nil
}

// cmdIssue listet die Issues eines Repos.
func cmdIssue(args []string, env Env) error {
	if len(args) == 0 || args[0] != "list" {
		return errUsage
	}
	p, err := parse(args[1:], spec{switches: []string{"--json"}, values: []string{"--repo"}})
	if err != nil || len(p.rest) != 0 {
		return errUsage
	}
	repo := ""
	if raw := p.values["--repo"]; raw != "" {
		repo, err = absRepoCLI(raw)
		if err != nil {
			return err
		}
	} else {
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			return errUsage
		}
		repo = gitflow.MainToplevel(cwd)
	}
	if repo == "" {
		return UserError{"Repo fehlt: --repo PFAD angeben oder in einem Git-Checkout ausführen"}
	}
	rows, err := gitflow.GhIssueList(repo)
	if err != nil {
		return gitflowError(err)
	}
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(rows)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	for _, row := range rows {
		object, ok := row.(*jsonv.Object)
		if !ok {
			continue
		}
		number, _ := object.Get("number")
		title, _ := object.Get("title")
		line := "#" + mustScalar(number)
		if title != nil {
			if text := mustScalar(title); text != "" {
				line += " " + text
			}
		}
		fmt.Fprintln(env.Stdout, strings.TrimRight(line, " "))
	}
	return nil
}

// absRepoCLI löst `~` und relative Repo-Pfade auf; Fehler werden zu errUsage.
func absRepoCLI(raw string) (string, error) {
	if strings.HasPrefix(raw, "~") && raw != "~" && !strings.HasPrefix(raw, "~/") {
		return "", errUsage
	}
	path := raw
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	folder, err := filepath.Abs(path)
	if err != nil {
		return "", errUsage
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return "", UserError{fmt.Sprintf("Repo-Pfad gibt es nicht: %s", folder)}
	}
	if top := gitflow.MainToplevel(folder); top != "" {
		return top, nil
	}
	return folder, nil
}

// gitflowError macht Fehler aus internal/gitflow zu „Fehler: …“.
func gitflowError(err error) error {
	var reported *gitflow.Error
	if asGitflowError(err, &reported) {
		return UserError{Msg: reported.Msg}
	}
	return err
}

func asGitflowError(err error, target **gitflow.Error) bool {
	reported, ok := err.(*gitflow.Error)
	if !ok {
		return false
	}
	*target = reported
	return true
}
