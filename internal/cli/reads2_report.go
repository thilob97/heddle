package cli

// `report`: Statistik über Durchsatz, Kosten, Prüfungen, Läufe und
// Liegezeiten wie cli.cmd_report.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("report", cmdReport) }

func cmdReport(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"},
		values: []string{"--days", "--team", "--fabric"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	team, hasTeam := p.values["--team"]
	fabric, hasFabric := p.values["--fabric"]
	if hasTeam && hasFabric {
		return errDelegate // argparse: nicht beides
	}
	days := 14
	if raw, ok := p.values["--days"]; ok {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return errDelegate // argparse meldet den ungültigen Wert
		}
		days = parsed
	}
	if days < 1 || days > 365 {
		return UserError{"--days muss zwischen 1 und 365 liegen"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := optionalRoster(db)
	if err != nil {
		return err
	}
	var teamPtr, fabricPtr *string
	if hasTeam {
		teamPtr = &team
		if err := rosterTeam(data, teamPtr, "Kein Team im Roster; fab team add …"); err != nil {
			return err
		}
	} else if hasFabric {
		fabricPtr = &fabric
		if data == nil {
			return UserError{"Kein Fabric im Roster; fab fabric add …"}
		}
		if err := checkFabric(db, fabric); err != nil {
			return err
		}
	}
	reviewer, err := reviewerName(data)
	if err != nil {
		return err
	}
	tickets, err := allTicketObjects(db)
	if err != nil {
		return err
	}
	events, err := db.EventRows()
	if err != nil {
		return err
	}
	runs, err := db.PipelineRunList(nil)
	if err != nil {
		return err
	}
	teamSpecs, err := reports.LoadTeams(db)
	if err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	payload, err := reports.Report(reports.ReportOptions{
		Tickets:  tickets,
		Events:   events,
		Runs:     runs,
		Reviewer: reviewer,
		Days:     days,
		Now:      now,
		Roster:   data,
		Teams:    teamSpecs,
		Team:     teamPtr,
		Fabric:   fabricPtr,
	})
	if err != nil {
		return reportsUserError(err)
	}
	if p.switches["--json"] {
		text, err := pyjson.MarshalString(payload)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	return reportText(env, payload, team, hasTeam, fabric, hasFabric)
}

// checkFabric entspricht `teams.fabric(roster, name)`.
func checkFabric(db *store.DB, name string) error {
	names, err := reports.FabricNames(db)
	if err != nil {
		return err
	}
	for _, candidate := range names {
		if candidate == name {
			return nil
		}
	}
	known := strings.Join(names, ", ")
	if known == "" {
		known = "leer"
	}
	return UserError{fmt.Sprintf("Unbekanntes Fabric: %s (vorhanden: %s)", name, known)}
}

// reviewerName entspricht cli._reviewer.
func reviewerName(data *roster.Data) (string, error) {
	if data == nil {
		return "ada", nil
	}
	expansion, err := data.Expansion()
	if err != nil {
		return "", errDelegate
	}
	if expansion.Reviewer == "" {
		return "ada", nil
	}
	return expansion.Reviewer, nil
}

func reportText(env Env, payload *pyjson.Object, team string, hasTeam bool,
	fabric string, hasFabric bool) error {
	days := intField(payload, "days")
	scope := "Fabric"
	if hasTeam {
		scope = "Team " + team
	} else if hasFabric {
		scope = "Fabric " + fabric
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Statistik %s, letzte %d Tage\n", scope, days)
	if rows, ok := fieldValue(payload, "teams").(pyjson.Array); ok {
		for _, value := range rows {
			row, ok := value.(*pyjson.Object)
			if !ok {
				continue
			}
			name := stringField(row, "name")
			if name == "" {
				name = "ohne Team"
			}
			fmt.Fprintf(&out, "  %s%s  %d neu, %d fertig, %d offen\n",
				padRune(name, 14),
				leftPad(index.FormatCost(floatField(row, "cost_range")), 10),
				intField(row, "created"), intField(row, "done"), intField(row, "open"))
		}
	}
	overview, _ := fieldValue(payload, "overview").(*pyjson.Object)
	fmt.Fprintf(&out, "  Tickets: %d neu, %d fertig, Durchlauf Median %s\n",
		intField(overview, "created"), intField(overview, "done"),
		durationText(intField(overview, "cycle_median_ms")))
	fmt.Fprintf(&out, "  Kosten: %s (gesamt %s)\n",
		index.FormatCost(floatField(overview, "cost_range")),
		index.FormatCost(floatField(overview, "cost_total")))
	costs, _ := fieldValue(payload, "costs").(*pyjson.Object)
	if agentValues, ok := fieldValue(costs, "agents").(pyjson.Array); ok {
		for _, value := range agentValues {
			agent, ok := value.(*pyjson.Object)
			if !ok {
				continue
			}
			agentRange := floatField(agent, "range")
			if agentRange <= 0 {
				continue
			}
			share := pyRound(floatField(agent, "share") * 100)
			fmt.Fprintf(&out, "    %s%s%s %%  %d Sessions\n",
				padRune(stringField(agent, "name"), 12),
				leftPad(index.FormatCost(agentRange), 10),
				leftPad(fmt.Sprint(share), 5),
				intField(agent, "sessions"))
		}
	}
	reviews, _ := fieldValue(payload, "reviews").(*pyjson.Object)
	verdicts, _ := fieldValue(reviews, "verdicts").(*pyjson.Object)
	fmt.Fprintf(&out, "  Prüfungen: %d pass, %d fail, %s je Ticket, %d verworfen\n",
		intField(verdicts, "pass"), intField(verdicts, "fail"),
		pyjson.Float(floatField(reviews, "rounds_avg")), intField(reviews, "stale_verdicts"))
	pipelines, _ := fieldValue(payload, "pipelines").(*pyjson.Object)
	counts, _ := fieldValue(pipelines, "counts").(*pyjson.Object)
	line := fmt.Sprintf("  Läufe: %d grün, %d rot, %d abgebrochen",
		intField(counts, "pass"), intField(counts, "fail"), intField(counts, "aborted"))
	if rate := fieldValue(overview, "pass_rate"); rate != nil {
		line += fmt.Sprintf(", %d %% grün", pyRound(floatValue(rate)*100))
	}
	out.WriteString(line + "\n")
	waits, _ := fieldValue(payload, "waits").(*pyjson.Object)
	if intField(waits, "tickets") != 0 {
		var stages []string
		if stageValues, ok := fieldValue(waits, "stages").(pyjson.Array); ok {
			for _, value := range stageValues {
				stage, ok := value.(*pyjson.Object)
				if !ok {
					continue
				}
				stages = append(stages, stringField(stage, "label")+" "+
					durationText(intField(stage, "avg_ms")))
			}
		}
		fmt.Fprintf(&out, "  Liegezeit Ø %s: %s\n",
			durationText(intField(waits, "avg_total_ms")), strings.Join(stages, ", "))
	}
	_, err := fmt.Fprint(env.Stdout, out.String())
	return err
}

// durationText entspricht cli._duration.
func durationText(ms int64) string {
	minutes := ms / 60000
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	hours := minutes / 60
	rest := minutes % 60
	if hours < 48 {
		if rest != 0 {
			return fmt.Sprintf("%d h %d min", hours, rest)
		}
		return fmt.Sprintf("%d h", hours)
	}
	return fmt.Sprintf("%d d %d h", hours/24, hours%24)
}

func fieldValue(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// pyRound entspricht Pythons round(wert) ohne Stellen: kaufmännisch auf die
// gerade Zahl.
func pyRound(value float64) int64 {
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 0, 64), 64)
	if err != nil {
		return int64(value)
	}
	return int64(rounded)
}

func floatValue(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	}
	return 0
}
