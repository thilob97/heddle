package cli

// `stats`: Kosten je Team, frisch aus den Session-Protokollen.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("stats", cmdStats) }

// optionalRoster entspricht agents.load(required=False): fehlt der Roster,
// gibt es keinen; muss ihn die Python-CLI erst migrieren, übernimmt sie.
// Ein unlesbarer Roster geht ebenfalls dorthin.
func optionalRoster(db *store.DB) (*roster.Data, error) {
	data, err := roster.Load(db)
	if err == nil {
		return data, nil
	}
	if errors.Is(err, store.ErrDelegate) {
		return nil, err
	}
	var reported *roster.Error
	if errors.As(err, &reported) && strings.HasPrefix(reported.Msg, "Roster fehlt:") {
		return nil, nil
	}
	return nil, errDelegate
}

// allTicketObjects liefert alle Tickets als Lesemodell, nach Nummer.
func allTicketObjects(db *store.DB) ([]*pyjson.Object, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	tickets := make([]*pyjson.Object, 0, len(rows))
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		tickets = append(tickets, ticket)
	}
	return tickets, nil
}

// rosterTeam prüft `--team` wie cmd_stats: ohne Roster ein Hinweis, sonst
// muss das Team existieren.
func rosterTeam(data *roster.Data, team *string, missing string) error {
	if team == nil {
		return nil
	}
	if data == nil {
		return UserError{missing}
	}
	return checkTeam(data, *team)
}

func cmdStats(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json", "--today"},
		values: []string{"--team"}})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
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
	var team *string
	if value, ok := p.values["--team"]; ok {
		team = &value
	}
	if err := rosterTeam(data, team, "Kein Team im Roster; fab team add …"); err != nil {
		return err
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	tickets, err := allTicketObjects(db)
	if err != nil {
		return err
	}
	payload, err := reports.Stats(tickets, data, team, p.switches["--today"], now)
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
	teams, _ := payload.Get("teams")
	rows, _ := teams.(pyjson.Array)
	var out strings.Builder
	fmt.Fprintf(&out, "%s%s%s%s\n", padRune("Team", 16), leftPad("Summe", 10),
		leftPad("Heute", 10), leftPad("Tickets", 9))
	var counts int64
	var total, today float64
	for _, value := range rows {
		row, ok := value.(*pyjson.Object)
		if !ok {
			continue
		}
		name := stringField(row, "name")
		if name == "" {
			name = "—"
		}
		count := intField(row, "tickets")
		rowTotal := floatField(row, "total")
		rowToday := floatField(row, "today")
		fmt.Fprintf(&out, "%s%s%s%s\n",
			padRune(name, 16),
			leftPad(index.FormatCost(rowTotal), 10),
			leftPad(index.FormatCost(rowToday), 10),
			leftPad(fmt.Sprint(count), 9))
		counts += count
		total += rowTotal
		today += rowToday
	}
	fmt.Fprintf(&out, "%s%s%s%s\n", padRune("Gesamt", 16), leftPad(index.FormatCost(total), 10),
		leftPad(index.FormatCost(today), 10),
		leftPad(fmt.Sprint(counts), 9))
	_, err = fmt.Fprint(env.Stdout, out.String())
	return err
}

// stringField entspricht `row[key]` für Textfelder.
func stringField(row *pyjson.Object, key string) string {
	value, _ := row.Get(key)
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

// intField entspricht `row[key]` für ganze Zahlen.
func intField(row *pyjson.Object, key string) int64 {
	value, _ := row.Get(key)
	number, _ := value.(int64)
	return number
}

// floatField entspricht `row[key]` für Kosten.
func floatField(row *pyjson.Object, key string) float64 {
	value, _ := row.Get(key)
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	}
	return 0
}
