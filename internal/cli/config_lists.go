package cli

// Listen der Pflegebefehle: `fabric list`, `team list`, `blueprint list`,
// `prompt list/show` und `template list/show`. Alles, was schreibt, bleibt
// bei der Python-CLI.

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/roster"
)

func init() {
	register("fabric", cmdFabric)
	register("team", cmdTeam)
	register("blueprint", cmdBlueprint)
	register("agent", cmdAgent)
	register("prompt", cmdPrompt)
	register("template", cmdTemplate)
}

// listArgs liest `--json`; sonst bleibt der Aufruf der Python-CLI.
func listArgs(args []string) (bool, error) {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return false, errDelegate
	}
	return p.switches["--json"], nil
}

func cmdFabric(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	if args[0] != "list" {
		switch args[0] {
		case "add", "edit", "rm":
			return fabricWrite(args[0], args[1:], env)
		}
		return errDelegate
	}
	asJSON, err := listArgs(args[1:])
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	// config.fabric_rows lädt den ganzen Roster; ungültige Werte melden sich
	// deshalb auch hier.
	if _, err := data.Expansion(); err != nil {
		return rosterUserError(err)
	}
	tickets, err := roster.Tickets(db)
	if err != nil {
		return err
	}
	counts, err := data.FabricCounts(tickets)
	if err != nil {
		return rosterUserError(err)
	}
	rows, err := data.FabricRows(counts, true)
	if err != nil {
		return rosterUserError(err)
	}
	if asJSON {
		return roster.WriteJSON(env.Stdout, roster.List(rows))
	}
	for _, row := range rows {
		mark := ""
		if row.Obj.GetOr("default").Truthy() {
			mark = " (Standard)"
		}
		note := ""
		if text := textValue(row.Obj.GetOr("note")); text != "" {
			note = " · " + text
		}
		teams := joinOrDash(stringList(row.Obj.GetOr("teams")))
		repos := joinOrDash(stringList(row.Obj.GetOr("repos")))
		fmt.Fprintf(env.Stdout, "%s%s  %d offen%s · Teams %s · %s\n",
			textValue(row.Obj.GetOr("name")), mark,
			number(row.Obj.GetOr("open_tickets")), note, teams, repos)
	}
	return nil
}

// orEmptyText entspricht `wert or ""` für die Textausgabe.
func orEmptyText(value roster.Value) string {
	if !value.Truthy() {
		return ""
	}
	return textValue(value)
}

// joinOrDash verbindet mit Komma; eine leere Liste wird zum Gedankenstrich.
func joinOrDash(items []string) string {
	if len(items) == 0 {
		return "—"
	}
	return strings.Join(items, ", ")
}

func cmdTeam(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	if args[0] != "list" {
		switch args[0] {
		case "add", "edit", "rm":
			return teamWrite(args[0], args[1:], env)
		}
		return errDelegate
	}
	asJSON, err := listArgs(args[1:])
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	rows, err := data.TeamRows()
	if err != nil {
		return rosterUserError(err)
	}
	if asJSON {
		return roster.WriteJSON(env.Stdout, roster.List(rows))
	}
	for _, row := range rows {
		members := []string{}
		overrides := []string{}
		for _, member := range row.Obj.GetOr("members").Items {
			if !member.IsObject() {
				continue
			}
			members = append(members, orEmptyText(member.Obj.GetOr("blueprint")))
			marks := []string{}
			if model := member.Obj.GetOr("model"); model.Truthy() {
				marks = append(marks, "model="+textValue(model))
			}
			if cost := member.Obj.GetOr("max_cost"); cost.Kind != roster.NullKind {
				marks = append(marks, "max-cost="+textValue(cost))
			}
			if len(marks) > 0 {
				overrides = append(overrides, textValue(member.Obj.GetOr("blueprint"))+": "+strings.Join(marks, ", "))
			}
		}
		reviewer := textValue(row.Obj.GetOr("reviewer"))
		if reviewer == "" {
			reviewer = "—"
		}
		line := fmt.Sprintf("%s  Prüfer %s · %d Sessions · Fabric %s · %s · Mitglieder %s",
			textValue(row.Obj.GetOr("name")), reviewer,
			number(row.Obj.GetOr("max_sessions")),
			textValue(row.Obj.GetOr("fabric")),
			joinOrDash(stringList(row.Obj.GetOr("repos"))),
			joinOrDash(members))
		if len(overrides) > 0 {
			line += " · Übersteuerungen " + strings.Join(overrides, "; ")
		}
		if brief := textValue(row.Obj.GetOr("brief")); brief != "" {
			line += fmt.Sprintf(" · Brief %d Zeichen", utf8.RuneCountInString(brief))
		}
		fmt.Fprintln(env.Stdout, line)
	}
	return nil
}

func cmdBlueprint(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	if args[0] != "list" {
		switch args[0] {
		case "add", "edit", "rm":
			return blueprintWrite(args[0], args[1:], env)
		}
		return errDelegate
	}
	asJSON, err := listArgs(args[1:])
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	// config.payload validiert den ganzen Roster, bevor die Blaupausen kommen.
	if _, err := data.Expansion(); err != nil {
		return rosterUserError(err)
	}
	rows, err := data.BlueprintRows()
	if err != nil {
		return rosterUserError(err)
	}
	if asJSON {
		return roster.WriteJSON(env.Stdout, roster.List(rows))
	}
	for _, row := range rows {
		program, model, _ := roster.SplitArgv(stringList(row.Obj.GetOr("argv")))
		if program == "" {
			program = "—"
		}
		if model == "" {
			model = "—"
		}
		fmt.Fprintf(env.Stdout, "%s  %s  %s  %s (%s)  Teams: %s\n",
			textValue(row.Obj.GetOr("name")),
			textValue(row.Obj.GetOr("role")),
			textValue(row.Obj.GetOr("color")),
			program, model,
			joinOrDash(stringList(row.Obj.GetOr("teams"))))
	}
	return nil
}

func cmdPrompt(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "list":
		return promptList(args[1:], env)
	case "show":
		return promptShow(args[1:], env)
	case "set":
		return promptSet(args[1:], env)
	}
	return errDelegate
}

// cmdAgent entspricht cli.cmd_agent; `list` kennt die Python-CLI nicht.
func cmdAgent(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "add", "edit", "rm":
		return agentWrite(args[0], args[1:], env)
	}
	return errDelegate
}

func promptList(args []string, env Env) error {
	asJSON, err := listArgs(args)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	expansion, err := data.Expansion()
	if err != nil {
		return rosterUserError(err)
	}
	rows, err := roster.PromptEntries(db, data, expansion)
	if err != nil {
		return rosterUserError(err)
	}
	if asJSON {
		return roster.WriteJSON(env.Stdout, roster.List(rows))
	}
	// Ein Blaupausenname `null` (oder ein Objekt) bringt die Python-CLI beim
	// Formatieren zum Absturz; den ganzen Aufruf gibt heddle deshalb weiter.
	for _, row := range rows {
		switch name := row.Obj.GetOr("name"); name.Kind {
		case roster.NullKind, roster.ObjectKind, roster.ArrayKind:
			return errDelegate
		}
	}
	for _, row := range rows {
		placeholders := stringList(row.Obj.GetOr("placeholders"))
		marks := "—"
		if len(placeholders) > 0 {
			marks = "{" + strings.Join(placeholders, "}, {") + "}"
		}
		fmt.Fprintf(env.Stdout, "%s %s %7d B  %s\n",
			padRune(textValue(row.Obj.GetOr("kind")), 12),
			padRune(textValue(row.Obj.GetOr("name")), 12),
			number(row.Obj.GetOr("bytes")),
			textValue(row.Obj.GetOr("path")))
		fmt.Fprintf(env.Stdout, "    Platzhalter: %s\n", marks)
	}
	return nil
}

func promptShow(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--team"}})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := roster.Load(db)
	if err != nil {
		return rosterUserError(err)
	}
	expansion, err := data.Expansion()
	if err != nil {
		return rosterUserError(err)
	}
	text, err := roster.PromptShow(db, data, expansion, p.rest[0], p.values["--team"])
	if err != nil {
		return rosterUserError(err)
	}
	_, err = io.WriteString(env.Stdout, text)
	return err
}

func cmdTemplate(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "list":
		return templateList(args[1:], env)
	case "show":
		return templateShow(args[1:], env)
	case "set":
		return templateSet(args[1:], env)
	}
	return errDelegate
}

func templateList(args []string, env Env) error {
	asJSON, err := listArgs(args)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if roster.LegacyImportPending(db) {
		return errDelegate
	}
	rows, err := roster.TemplateEntries(db)
	if err != nil {
		return err
	}
	if asJSON {
		return roster.WriteJSON(env.Stdout, roster.List(rows))
	}
	for _, row := range rows {
		fmt.Fprintf(env.Stdout, "%s  %d B  %s\n",
			textValue(row.Obj.GetOr("name")),
			number(row.Obj.GetOr("bytes")),
			textValue(row.Obj.GetOr("path")))
	}
	return nil
}

func templateShow(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) != 1 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if roster.LegacyImportPending(db) {
		return errDelegate
	}
	text, err := roster.TemplateShow(db, p.rest[0])
	if err != nil {
		return rosterUserError(err)
	}
	_, err = io.WriteString(env.Stdout, text)
	return err
}
