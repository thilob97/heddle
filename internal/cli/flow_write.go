// `flow add|edit|rm|run|pause|resume|cancel`: schreibende Workflow-Aktionen
// aus cli.cmd_flow; die Engine liegt in internal/flows.
package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/flows"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// flowActor entspricht `_actor(args) or "mensch"`.
func flowActor(p parsed) string {
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "mensch"
	}
	return actor
}

// flowError übersetzt Engine- und Ablagefehler in „Fehler: …“.
func flowError(err error) error {
	var flowErr *flows.Error
	if errors.As(err, &flowErr) {
		return UserError{Msg: flowErr.Msg}
	}
	var user store.UserError
	if errors.As(err, &user) {
		return UserError{Msg: user.Msg}
	}
	return err
}

func flowAdd(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	// Unlesbare oder kaputte Datei: die Python-CLI meldet OSError bzw. den
	// JSONDecodeError-Wortlaut; vorher wird nichts geschrieben.
	if !flows.WorkflowFileReadable(p.rest[0]) {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	definition, err := flows.AddFile(db, p.rest[0], flowActor(p))
	if err != nil {
		return flowError(err)
	}
	printFlowSaved(env, definition)
	return nil
}

func flowEdit(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	// Python prüft zuerst den Namen, dann liest es die Datei.
	if _, err := flows.Get(db, p.rest[0]); err != nil {
		return flowError(err)
	}
	if !flows.WorkflowFileReadable(p.rest[1]) {
		return errDelegate
	}
	definition, err := flows.Edit(db, p.rest[0], p.rest[1], flowActor(p))
	if err != nil {
		return flowError(err)
	}
	printFlowSaved(env, definition)
	return nil
}

// printFlowSaved entspricht der Erfolgszeile von add und edit.
func printFlowSaved(env Env, definition *pyjson.Object) {
	name, _ := definition.Get("name")
	nodes, _ := definition.Get("nodes")
	edges, _ := definition.Get("edges")
	fmt.Fprintf(env.Stdout, "Workflow „%s“ gespeichert: %d Knoten, %d Kanten\n",
		flowText(name), len(flowArray(nodes)), len(flowArray(edges)))
}

func flowRemove(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := flows.Remove(db, p.rest[0], flowActor(p)); err != nil {
		return flowError(err)
	}
	fmt.Fprintf(env.Stdout, "Workflow „%s“ entfernt\n", p.rest[0])
	return nil
}

func flowRun(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--dry"}, values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := flows.Start(db, p.rest[0], flowActor(p), p.switches["--dry"], now)
	if err != nil {
		return flowError(err)
	}
	for _, line := range result.Lines {
		fmt.Fprintln(env.Stdout, line)
	}
	return nil
}

func flowPause(args []string, env Env) error {
	return flowState(args, env, "pausiert", flows.Pause)
}

func flowResume(args []string, env Env) error {
	return flowState(args, env, "fortgesetzt", flows.Resume)
}

func flowCancel(args []string, env Env) error {
	return flowState(args, env, "abgebrochen", flows.Cancel)
}

// flowState bedient pause/resume/cancel; die Ausgabe nennt die Laufnummer.
func flowState(args []string, env Env, word string,
	action func(*store.DB, string, string) (*pyjson.Object, error)) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	row, err := action(db, p.rest[0], flowActor(p))
	if err != nil {
		return flowError(err)
	}
	id, _ := row.Get("id")
	fmt.Fprintf(env.Stdout, "Lauf %s %s\n", flowText(id), word)
	return nil
}

// flowText entspricht str(value) für die hier vorkommenden Werte.
func flowText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case string:
		return typed
	case int64:
		return fmt.Sprint(typed)
	case int:
		return fmt.Sprint(typed)
	case float64:
		return pyjson.Float(typed)
	case bool:
		if typed {
			return "True"
		}
		return "False"
	}
	return ""
}

// flowArray entspricht `value or []` für Längenangaben.
func flowArray(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}
