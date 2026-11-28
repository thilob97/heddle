package cli

// `context`: Prompt-Kontext aus Steckbrief und Team-Brief wie cmd_context.

import (
	"fmt"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
)

func init() { register("context", cmdContext) }

func cmdContext(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}, values: []string{"--team"}})
	if err != nil || len(p.rest) > 1 {
		return errDelegate
	}
	id := ""
	if len(p.rest) == 1 {
		id = p.rest[0]
	}
	team, hasTeam := p.values["--team"]
	if id != "" && hasTeam {
		return UserError{"Bitte ID oder --team NAME, nicht beides"}
	}
	if id == "" && !hasTeam {
		return UserError{"Fehlt: ID oder --team NAME"}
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
	options := reports.ContextOptions{Roster: data, Report: true}
	if id != "" {
		row, err := db.TicketData(id)
		if err != nil {
			return asUserError(err)
		}
		ticket, err := index.Ticket(row)
		if err != nil {
			return err
		}
		repo := ""
		if value, ok := ticket.Get("repo"); ok {
			if text, ok := value.(string); ok {
				repo = text
			}
		}
		entry, err := data.TeamForRepo(repo)
		if err != nil {
			return errDelegate
		}
		if repo != "" {
			options.Repos = []string{repo}
		}
		if entry.IsObject() {
			briefValue := entry.Obj.GetOr("brief")
			if briefValue.Truthy() {
				brief, err := briefValue.PyStr()
				if err != nil {
					return errDelegate
				}
				options.Brief = brief
			}
		}
	} else {
		entry, found, err := data.TeamEntry(team)
		if err != nil {
			return rosterUserError(err)
		}
		if !found {
			return errDelegate
		}
		repos, brief, err := teamPaths(entry)
		if err != nil {
			return err
		}
		options.Repos = repos
		options.Brief = brief
	}
	report, err := reports.BuildContext(options)
	if err != nil {
		return reportsUserError(err)
	}
	limit := reports.Limit(data)
	if p.switches["--json"] {
		var idValue, teamValue any
		if id != "" {
			idValue = id
		}
		if hasTeam {
			teamValue = team
		}
		scope := "ticket"
		if hasTeam {
			scope = "team"
		}
		payload := pyjson.New().
			Set("text", report.Text).
			Set("chars", utf8.RuneCountInString(report.Text)).
			Set("limit", limit).
			Set("clipped", report.Clipped).
			Set("scope", scope).
			Set("id", idValue).
			Set("team", teamValue)
		text, err := pyjson.MarshalString(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	if report.Text != "" {
		fmt.Fprintln(env.Stdout, report.Text)
	}
	return nil
}

// teamPaths liest Repos und Brief eines Team-Eintrags wie context.for_entry.
func teamPaths(entry roster.Value) ([]string, string, error) {
	repos := []string{}
	for _, item := range entry.Obj.GetOr("repos").ItemsOrNil() {
		text, err := item.PyStr()
		if err != nil {
			return nil, "", errDelegate
		}
		repos = append(repos, text)
	}
	briefValue := entry.Obj.GetOr("brief")
	if !briefValue.Truthy() {
		return repos, "", nil
	}
	brief, err := briefValue.PyStr()
	if err != nil {
		return nil, "", errDelegate
	}
	return repos, brief, nil
}
