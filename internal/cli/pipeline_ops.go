// `repo test` und `run rerun`: Befehle, die einen Pipeline-Lauf starten.
// Sie laufen im aufrufenden Prozess (nicht gelöst) und wecken niemanden.
package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// repoTest prüft ein Repo und liefert das Ergebnis als Text oder JSON.
func repoTest(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	top, err := repoTestRoot(p.rest[0])
	if err != nil {
		return reportsUserError(err)
	}
	script, _, _ := reports.RepoPaths(top)
	stepsFile := filepath.Join(top, pipeline.StepsFile)
	if !isRegularFile(script) && !isRegularFile(stepsFile) {
		return UserError{fmt.Sprintf(
			"Prüfskript fehlt: %s; lege es im UI unter Repos an oder mit "+
				"heddle repo set %s verify --text \"…\" --from mensch",
			script, jsonv.Quote(top))}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := pipeline.Run(db, top, pipeline.RunOptions{
		Trigger:   "repo-test",
		Repo:      top,
		TailLines: 40,
		Stderr:    env.Stderr,
	})
	if err != nil {
		return asUserError(err)
	}
	if p.switches["--json"] {
		payload := jsonv.New().
			Set("exit", result.Code).
			Set("tail", result.Tail).
			Set("run_id", result.RunID)
		text, err := jsonv.MarshalString(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Prüfskript: Exit %d\n", result.Code)
	if result.RunID != 0 {
		fmt.Fprintf(env.Stdout, "Lauf #%d\n", result.RunID)
	}
	if result.Tail != "" {
		fmt.Fprintln(env.Stdout, result.Tail)
	}
	return nil
}

// repoTestRoot löst den Repo-Pfad auf und verlangt eine Git-Wurzel.
func repoTestRoot(raw string) (string, error) {
	path := raw
	if path == "" {
		path = "."
	}
	path = expandUserPath(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", &reports.Error{Msg: fmt.Sprintf("Ordner gibt es nicht: %s", path)}
	}
	top, ok := reports.GitCheckout(path)
	if !ok {
		return "", &reports.Error{Msg: fmt.Sprintf(
			"„%s“ ist keine Git-Wurzel; .fabric/ gehört in den Haupt-Checkout eines Repos", path)}
	}
	return top, nil
}

// expandUserPath löst `~` auf und macht den Pfad absolut.
func expandUserPath(path string) string {
	if path == "~" || (len(path) > 1 && path[0] == '~' && path[1] == '/') {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[1:])
		}
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return path
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// rebuildIndex entspricht `with store.locked(): index.rebuild()`.
func rebuildIndex(db *store.DB) error {
	return db.Locked(func(tx *store.Tx) error {
		return lifecycle.FinishIDs(db, tx, nil)
	})
}
