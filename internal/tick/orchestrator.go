// Start, Schlaflücke und Leerlauf eines Team-Orchestrators.
package tick

import (
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

// tickOrchestrator prüft Start, Schlaflücke und Leerlauf eines
// Team-Orchestrators und meldet, ob etwas geschrieben bzw. neu gestartet wurde.
func tickOrchestrator(db *store.DB, tx *store.Tx, data *roster.Data, team wake.Team,
	live map[string]jsonv.Value, result *Result, dry bool) (bool, error) {
	teamName := team.Name
	row := jsonv.Nil()
	hasRow := false
	if data != nil {
		for _, target := range data.OrchestratorTargets(teamName) {
			if value, exists := live[target]; exists {
				row = value
				hasRow = true
				break
			}
		}
	}
	state, err := wake.StartState(db, team)
	if err != nil {
		return false, err
	}
	if state.IsObject() {
		now, err := clock.NowMS()
		if err != nil {
			return false, err
		}
		action, err := wake.StartAction(db, data, team, row, state, &now)
		if err != nil {
			return false, err
		}
		switch action {
		case "answered":
			if !dry {
				gap, err := wake.SleepGap(db, &now)
				if err != nil {
					return false, err
				}
				if gap {
					if _, err := wake.ResetIdle(db, tx, team, &now); err != nil {
						return false, err
					}
				}
				if err := wake.ClearStart(db, tx, team); err != nil {
					return false, err
				}
			}
			result.add(teamName + ": Orchestrator antwortet wieder")
			return false, nil
		}
		// state.state == "pending" und eine Schlaflücke: Frist beginnt neu.
		if state.Obj.GetOr("state").Kind == jsonv.StringKind &&
			state.Obj.GetOr("state").Text == "pending" {
			gap, err := wake.SleepGap(db, &now)
			if err != nil {
				return false, err
			}
			if gap {
				if dry {
					result.add(teamName + ": geplant: Schlafzeit – Startfrist beginnt neu")
					return false, nil
				}
				if _, err := wake.RenewStart(db, tx, team, &now); err != nil {
					return false, err
				}
				if _, err := wake.ResetIdle(db, tx, team, &now); err != nil {
					return false, err
				}
				result.add(teamName + ": Schlafzeit seit dem letzten tick – " +
					"Startfrist beginnt neu")
				return true, nil
			}
		}
		switch action {
		case "wait":
			return false, nil
		case "retry":
			reason := "Start ohne Antwort: zweiter Versuch"
			if dry {
				result.add(teamName + ": geplant: Orchestrator neu starten – " + reason)
				return false, nil
			}
			if _, err := wake.RestartDeferred(db, tx, data, team, reason, "tick", 2); err != nil {
				return false, err
			}
			result.add(teamName + ": Orchestrator neu gestartet – " + reason)
			return true, nil
		case "fail":
			if dry {
				result.add(teamName + ": geplant: Start ohne Antwort – " +
					"zwei Versuche ohne Turn")
				return false, nil
			}
			if _, err := wake.MarkStartFailed(db, tx, team); err != nil {
				return false, err
			}
			if err := db.AppendEvent(tx, "orchestrator", "", "tick", teamName,
				"Start ohne Antwort",
				"zwei Startversuche ohne heddle-Aufruf oder Arbeits-Status"); err != nil {
				return false, err
			}
			result.add(teamName + ": Start ohne Antwort – zwei Versuche ohne Turn")
			return true, nil
		case "failed":
			return false, nil
		}
	}
	if !hasRow {
		return false, nil
	}
	now, err := clock.NowMS()
	if err != nil {
		return false, err
	}
	gap, err := wake.SleepGap(db, &now)
	if err != nil {
		return false, err
	}
	if gap {
		if dry {
			result.add(teamName + ": geplant: Schlafzeit – Leerlauf beginnt neu")
			return false, nil
		}
		if _, err := wake.ResetIdle(db, tx, team, &now); err != nil {
			return false, err
		}
		result.add(teamName + ": Schlafzeit seit dem letzten tick – " +
			"Leerlauf beginnt neu")
		return true, nil
	}
	due, reason, err := wake.IdleDue(db, data, team, row, &now)
	if err != nil {
		return false, err
	}
	if !due {
		return false, nil
	}
	tickets, err := wake.WaitingTickets(db, data, teamName, nil)
	if err != nil {
		return false, err
	}
	if len(tickets) > 0 {
		result.add(teamName + ": Orchestrator bleibt – wartet auf " +
			strings.Join(tickets, ", "))
		return false, nil
	}
	if dry {
		result.add(teamName + ": geplant: Orchestrator neu starten – " + reason)
		return false, nil
	}
	if _, err := wake.RestartDeferred(db, tx, data, team, reason, "tick", 1); err != nil {
		return false, err
	}
	result.add(teamName + ": Orchestrator neu gestartet – " + reason)
	return true, nil
}
