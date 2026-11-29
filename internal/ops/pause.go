// `pause` und `resume` wie cli.cmd_pause/cmd_resume: Wächter aus/an,
// Autopilot und Orchestratoren, Agenten-Sessions beenden bzw. unterdrückte
// Weckrufe nachholen.
package ops

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

// teamNames entspricht cli._team_entries für die Reihenfolge der Teams.
func teamNames(data *roster.Data) ([]string, error) {
	if data == nil {
		return nil, nil
	}
	rows, err := data.TeamRows()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name, err := row.Obj.GetOr("name").PyStr()
		if err != nil {
			return nil, err
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// Pause entspricht cmd_pause. Rückgabe: die Ausgabezeilen in ihrer
// Reihenfolge.
func Pause(db *store.DB, actor string) ([]string, error) {
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return nil, err
	}
	lines := []string{}
	if _, _, _, err := Uninstall(db, true); err != nil {
		return nil, err
	}
	lines = append(lines, "Wächter aus (kein heddle tick, kein Wecken)")
	live, err := hc.Live()
	if err != nil {
		return nil, err
	}
	if _, ok := live[AutopilotTerminal]; ok {
		if err := Stop(db); err != nil {
			return nil, err
		}
		lines = append(lines, "Autopilot gestoppt")
	}
	names, err := teamNames(data)
	if err != nil {
		return nil, err
	}
	for _, teamName := range names {
		teamLive, err := hc.Live()
		if err != nil {
			teamLive = map[string]pyjson.Value{}
		}
		liveName, _, ok := wake.LiveOrchestrator(data, teamName, teamLive)
		if !ok || liveName == "" {
			continue
		}
		hc.Kill(liveName)
		team, err := wake.TeamByName(data, teamName)
		if err != nil {
			return nil, err
		}
		if err := db.Locked(func(tx *store.Tx) error {
			return wake.ClearStart(db, tx, team)
		}); err != nil {
			return nil, err
		}
		lines = append(lines, "Orchestrator "+teamName+" beendet")
	}
	ended := []string{}
	err = db.Locked(func(tx *store.Tx) error {
		rows, err := db.AllTicketData()
		if err != nil {
			return err
		}
		dirty := []string{}
		for _, row := range rows {
			ticket, err := index.Ticket(row)
			if err != nil {
				return err
			}
			status, _ := ticket.Get("status")
			if text := pyText(status); text == "done" || text == "dropped" {
				continue
			}
			names, err := EndSessions(db, ticket)
			if err != nil {
				return err
			}
			if len(names) == 0 {
				continue
			}
			ended = append(ended, names...)
			if err := lifecycle.SaveTicket(db, tx, ticket, false); err != nil {
				return err
			}
			dirty = append(dirty, row.ID)
		}
		if err := db.AppendEvent(tx, "config", "", actor, "", "Fabric pausiert", ""); err != nil {
			return err
		}
		reviewer, err := index.Reviewer(db)
		if err != nil {
			return err
		}
		for _, tid := range dirty {
			if err := lifecycle.WriteTicketModel(db, tx, tid, reviewer); err != nil {
				return err
			}
		}
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		return nil, err
	}
	if len(ended) > 0 {
		lines = append(lines, fmt.Sprintf("%d Agenten-Session(s) beendet", len(ended)))
	}
	return lines, nil
}

// ResumeFabric entspricht cmd_resume. Die Zeilen erscheinen wie in Python
// sofort; Rückgabe sind die Weckergebnisse.
func ResumeFabric(db *store.DB, actor string, emit func(string)) ([]wake.Result, error) {
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return nil, err
	}
	if err := metaDelete(db, "tick_off"); err != nil {
		return nil, err
	}
	emit("Wächter an")
	path, ok, detail, err := Install(db)
	if err != nil {
		return nil, err
	}
	if path == "" {
		emit("Hinweis: " + WatcherName() + " nicht angelegt: " + detail)
	} else if !ok {
		emit("Hinweis: " + WatcherActivateHint() + ": " + detail)
	}
	names, err := teamNames(data)
	if err != nil {
		return nil, err
	}
	for _, teamName := range names {
		live, err := hc.Live()
		if err != nil {
			live = map[string]pyjson.Value{}
		}
		if liveName, _, ok := wake.LiveOrchestrator(data, teamName, live); ok && liveName != "" {
			continue
		}
		var started wake.OrchestratorStart
		err = db.Locked(func(tx *store.Tx) error {
			var startErr error
			started, startErr = wake.StartOrchestrator(db, tx, data, teamName)
			return startErr
		})
		if err != nil {
			return nil, err
		}
		if err := appendEvent(db, "orchestrator", "", "heddle", teamName, "gestartet", ""); err != nil {
			return nil, err
		}
		emit("Orchestrator " + teamName + " gestartet (" + started.Name + ")")
	}
	var caught []wake.Result
	err = db.Locked(func(tx *store.Tx) error {
		var catchErr error
		var dirty []string
		caught, dirty, catchErr = catchUpPausedWakes(db, tx, data)
		if catchErr != nil {
			return catchErr
		}
		if err := db.AppendEvent(tx, "config", "", actor, "", "Fabric fortgesetzt", ""); err != nil {
			return err
		}
		reviewer, err := index.Reviewer(db)
		if err != nil {
			return err
		}
		for _, tid := range dirty {
			if err := lifecycle.WriteTicketModel(db, tx, tid, reviewer); err != nil {
				return err
			}
		}
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		return nil, err
	}
	return caught, nil
}

// catchUpPausedWakes entspricht cli._catch_up_paused_wakes: je offenem Ticket
// und Ziel genau einmal, mit dem letzten Kommentar des Absenders als Text.
func catchUpPausedWakes(db *store.DB, tx *store.Tx, data *roster.Data) ([]wake.Result, []string, error) {
	rows, err := db.EventRows()
	if err != nil {
		return nil, nil, err
	}
	pausedAt := int64(0)
	resumed := false
	for _, row := range rows {
		if !row.Kind.Valid || row.Kind.String != "config" {
			continue
		}
		text := ""
		if row.Text.Valid {
			text = row.Text.String
		}
		if text == "Fabric pausiert" {
			pausedAt = eventAtValue(row)
			resumed = false
		} else if text == "Fabric fortgesetzt" {
			resumed = true
		}
	}
	if resumed || pausedAt == 0 {
		return nil, nil, nil
	}
	type key struct{ ticket, target string }
	order := []key{}
	authors := map[key]string{}
	for _, row := range rows {
		if !row.Kind.Valid || row.Kind.String != "wake" {
			continue
		}
		if !row.Text.Valid || row.Text.String != "unterdrückt: pausiert" {
			continue
		}
		if eventAtValue(row) < pausedAt {
			continue
		}
		ticketID := ""
		if row.Ticket.Valid {
			ticketID = row.Ticket.String
		}
		target := ""
		if row.Target.Valid {
			target = row.Target.String
		}
		author := "heddle"
		if row.Actor.Valid && row.Actor.String != "" {
			author = row.Actor.String
		}
		item := key{ticketID, target}
		if _, seen := authors[item]; !seen {
			order = append(order, item)
		}
		authors[item] = author
	}
	results := []wake.Result{}
	dirty := []string{}
	for _, item := range order {
		author := authors[item]
		row, err := db.TicketData(item.ticket)
		if err != nil {
			var user store.UserError
			if errors.As(err, &user) {
				continue
			}
			return nil, nil, err
		}
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, nil, err
		}
		status, _ := ticket.Get("status")
		if text := pyText(status); text == "done" || text == "dropped" || item.target == "" {
			continue
		}
		text := ""
		if comments, ok := ticket.Get("comments"); ok {
			if array, ok := comments.(pyjson.Array); ok {
				for index := len(array) - 1; index >= 0; index-- {
					comment, ok := array[index].(*pyjson.Object)
					if !ok {
						continue
					}
					if stored, ok := comment.Get("author"); !ok || pyText(stored) != author {
						continue
					}
					if at, ok := comment.Get("at"); !ok || intValue(at) < pausedAt {
						continue
					}
					if stored, ok := comment.Get("text"); ok {
						text = pyText(stored)
					}
					break
				}
			}
		}
		if text == "" {
			text = "Während der Pause wurdest du in " + item.ticket + " erwähnt."
		}
		printed, err := wake.Process(db, tx, ticket, []string{item.target}, author, text, data, wake.Options{})
		if err != nil {
			return nil, nil, err
		}
		results = append(results, printed...)
		if err := lifecycle.SaveTicket(db, tx, ticket, false); err != nil {
			return nil, nil, err
		}
		dirty = append(dirty, row.ID)
	}
	return results, dirty, nil
}

func eventAtValue(row store.Event) int64 {
	if !row.At.Valid {
		return 0
	}
	return row.At.Int64
}

func intValue(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	case string:
		parsed, _ := strconv.ParseInt(typed, 10, 64)
		return parsed
	}
	return 0
}
