package cli

// `repos` und `repo show`: bekannte Repos und ihre .fabric-Dateien. Die
// schreibenden Unterbefehle (`repo add/set`) und `knowledge …` liegen in
// repo_write.go und knowledge.go; `repo test` braucht die Pipeline (Phase 4).

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
)

func init() {
	register("repos", cmdRepos)
	register("repo", cmdRepo)
}

// reportsUserError macht Fehler aus internal/reports zu „Fehler: …“.
func reportsUserError(err error) error {
	var reported *reports.Error
	if errors.As(err, &reported) {
		return UserError{Msg: reported.Msg}
	}
	return err
}

func cmdRepos(args []string, env Env) error {
	extra, rest, err := splitAdd(args)
	if err != nil {
		return err
	}
	p, err := parse(rest, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := reports.Known(db, extra)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		array := pyjson.Array{}
		for _, row := range rows {
			array = append(array, pyjson.New().
				Set("path", row.Path).
				Set("branch", row.Branch).
				Set("open_tickets", row.OpenTickets).
				Set("verify_exists", row.VerifyExists).
				Set("lessons_exists", row.LessonsExists).
				Set("project_exists", row.ProjectExists))
		}
		text, err := pyjson.MarshalString(array)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(rows) == 0 {
		fmt.Fprintln(env.Stdout, "Keine bekannten Repos")
		return nil
	}
	for _, row := range rows {
		branch := row.Branch
		if branch == "" {
			branch = "—"
		}
		var marks []string
		if row.VerifyExists {
			marks = append(marks, "Prüfskript")
		}
		if row.LessonsExists {
			marks = append(marks, "Lernnotizen")
		}
		if row.ProjectExists {
			marks = append(marks, "Steckbrief")
		}
		markText := "keine .fabric-Dateien"
		if len(marks) > 0 {
			markText = strings.Join(marks, ", ")
		}
		fmt.Fprintf(env.Stdout, "%s · %s · offen %d · %s\n",
			row.Path, branch, row.OpenTickets, markText)
	}
	return nil
}

// splitAdd liest `--add PFAD …` (argparse nargs="+") aus den Argumenten; die
// übrigen Optionen prüft parse.
func splitAdd(args []string) ([]string, []string, error) {
	var extra, rest []string
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--add" {
			start := index + 1
			index = start
			for index < len(args) && !strings.HasPrefix(args[index], "-") {
				extra = append(extra, args[index])
				index++
			}
			if len(extra) == 0 {
				return nil, nil, errDelegate // argparse: mindestens ein Pfad
			}
			index--
			continue
		}
		if strings.HasPrefix(arg, "--add=") {
			extra = append(extra, strings.TrimPrefix(arg, "--add="))
			continue
		}
		rest = append(rest, arg)
	}
	return extra, rest, nil
}

func cmdRepo(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "add", "set":
		return repoWrite(args[0], args[1:], env)
	case "test":
		// Das Prüfskript läuft über pipeline.run (Phase 4).
		return errDelegate
	case "show":
	default:
		return errDelegate
	}
	p, err := parse(args[1:], spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := reports.ShowRepo(p.rest[0])
	if err != nil {
		return reportsUserError(err)
	}
	if p.switches["--json"] {
		text, err := pyjson.MarshalString(data)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	branch, _ := data.Get("branch")
	shown := "—"
	if text, ok := branch.(string); ok && text != "" {
		shown = text
	}
	path, _ := data.Get("path")
	fmt.Fprintf(env.Stdout, "%v · %s\n", path, shown)
	for _, item := range [][2]string{
		{"verify", "Prüfskript"},
		{"lessons", "Lernnotizen"},
		{"project", "Steckbrief"},
	} {
		object, _ := data.Get(item[0])
		entry, _ := object.(*pyjson.Object)
		exists, _ := entry.Get("exists")
		state := "fehlt"
		if flag, ok := exists.(bool); ok && flag {
			state = "vorhanden"
		}
		fmt.Fprintf(env.Stdout, "%s: %s\n", item[1], state)
	}
	project, _ := data.Get("project")
	projectEntry, _ := project.(*pyjson.Object)
	exists, _ := projectEntry.Get("exists")
	if flag, ok := exists.(bool); ok && !flag {
		fmt.Fprintln(env.Stdout, "Vorlage für den Steckbrief:")
		template, _ := data.Get("project_template")
		if text, ok := template.(string); ok {
			fmt.Fprintln(env.Stdout, strings.TrimRight(text, " \t\n\r\f\v"))
		}
	}
	return nil
}
