package cli

// `commands`, `flow list` und `flow runs`: lesende Befehle ohne Ablage-
// Änderungen. Die schreibenden flow-Aktionen liegen in flow_write.go.

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/contract"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("commands", cmdCommands)
	register("flow", cmdFlow)
}

// cmdCommands: `commands [--json]` – der Katalog aus dem Vertrag.
func cmdCommands(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	if p.switches["--json"] {
		_, err = env.Stdout.Write(contract.Catalog())
		return err
	}
	entries, err := contract.Entries()
	if err != nil {
		return errDelegate
	}
	for _, entry := range entries {
		fmt.Fprintf(env.Stdout, "fab %s  –  %s\n", strings.Join(entry.Path, " "), entry.Help)
	}
	return nil
}

// leftPad füllt links auf; die Python-CLI zählt Zeichen, nicht Bytes.
func leftPad(text string, width int) string {
	count := utf8.RuneCountInString(text)
	if count >= width {
		return text
	}
	return strings.Repeat(" ", width-count) + text
}

// cmdFlow führt die lesenden flow-Aktionen aus.
func cmdFlow(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "list":
		return flowList(args[1:], env)
	case "runs":
		return flowRuns(args[1:], env)
	case "add":
		return flowAdd(args[1:], env)
	case "edit":
		return flowEdit(args[1:], env)
	case "rm":
		return flowRemove(args[1:], env)
	case "run":
		return flowRun(args[1:], env)
	case "pause":
		return flowPause(args[1:], env)
	case "resume":
		return flowResume(args[1:], env)
	case "cancel":
		return flowCancel(args[1:], env)
	}
	return errDelegate
}

func flowList(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.FlowDefinitions()
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		array := pyjson.Array{}
		for _, row := range rows {
			array = append(array, row)
		}
		text, err := pyjson.MarshalString(array)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(rows) == 0 {
		fmt.Fprintln(env.Stdout, "Keine Workflows.")
		return nil
	}
	for _, row := range rows {
		nodes, _ := row.Get("nodes")
		edges, _ := row.Get("edges")
		updated, _ := row.Get("updated_at")
		fmt.Fprintf(env.Stdout, "%s  %d Knoten · %d Kanten · geändert %s\n",
			textOf(row, "name"), lengthOrEmpty(nodes), lengthOrEmpty(edges), index.FmtMS(updated))
	}
	return nil
}

// scalarText entspricht str(wert) für einfache Werte. Objekte und Listen
// würde Python in eigener Syntax ausgeben; dafür gibt es hier keinen Text.
func scalarText(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "None", nil
	case string:
		return typed, nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case int64:
		return fmt.Sprint(typed), nil
	case float64:
		return pyjson.Float(typed), nil
	}
	return "", errDelegate
}

// textOf entspricht str(row[schlüssel]) für Textfelder.
func textOf(row *pyjson.Object, key string) string {
	value, _ := row.Get(key)
	text, err := scalarText(value)
	if err != nil {
		return ""
	}
	return text
}

// lengthOrEmpty entspricht `len(wert or [])`.
func lengthOrEmpty(value any) int {
	if array, ok := value.(pyjson.Array); ok {
		return len(array)
	}
	return 0
}

func flowRuns(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--workflow"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	var workflow *string
	if value, ok := p.values["--workflow"]; ok {
		workflow = &value
	}
	runs, err := db.FlowRuns(workflow)
	if err != nil {
		return err
	}
	if p.switches["--json"] {
		array := pyjson.Array{}
		for _, run := range runs {
			array = append(array, flowRunValue(run))
		}
		text, err := pyjson.MarshalString(array)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if len(runs) == 0 {
		fmt.Fprintln(env.Stdout, "Keine Läufe.")
		return nil
	}
	for _, run := range runs {
		current := flowFieldText(run.Data, "current")
		if current == "" {
			current = "—"
		}
		line := fmt.Sprintf("%s  %s %s %s %s",
			leftPad(fmt.Sprint(run.ID), 3),
			padRune(run.Workflow, 20),
			padRune(run.Status, 9),
			padRune(current, 12),
			run.Reason)
		fmt.Fprintln(env.Stdout, strings.TrimRight(line, " \t\n\r\f\v"))
	}
	return nil
}

// flowRunValue entspricht flows.runs für einen Lauf.
func flowRunValue(run store.FlowRun) *pyjson.Object {
	outputs, ok := run.Data.Get("outputs")
	if !ok || !pyTruthy(outputs) {
		outputs = pyjson.New()
	}
	steps := pyjson.Array{}
	for _, step := range run.Steps {
		steps = append(steps, pyjson.New().
			Set("run", step.Run).
			Set("position", step.Position).
			Set("node", step.Node).
			Set("kind", step.Kind).
			Set("status", step.Status).
			Set("data", step.Data).
			Set("at", step.At))
	}
	return pyjson.New().
		Set("id", run.ID).
		Set("workflow", run.Workflow).
		Set("status", run.Status).
		Set("reason", run.Reason).
		Set("current", flowFieldText(run.Data, "current")).
		Set("started_at", run.StartedAt).
		Set("updated_at", run.UpdatedAt).
		Set("outputs", outputs).
		Set("steps", steps)
}

// orEmptyText entspricht `data.get(key) or ""` für Textfelder.
func flowFieldText(data *pyjson.Object, key string) string {
	value, ok := data.Get(key)
	if !ok || !pyTruthy(value) {
		return ""
	}
	text, err := scalarText(value)
	if err != nil {
		return ""
	}
	return text
}

// truthyValue entspricht Pythons Wahrheitswert für gelesene JSON-Werte.
func pyTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	case pyjson.Array:
		return len(typed) > 0
	case *pyjson.Object:
		return typed.Len() > 0
	}
	return true
}
