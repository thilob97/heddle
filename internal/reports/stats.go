// Kosten je Team wie fablib.costs.stats: frisch aus den Session-Protokollen,
// sonst aus dem gespeicherten Schnappschuss.
package reports

import (
	"errors"
	"sort"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// teamName entspricht costs.team_name: ohne Roster oder Repo kein Team.
func teamName(rosterData *roster.Data, ticket *pyjson.Object) (string, error) {
	if rosterData == nil || !truthy(field(ticket, "repo")) {
		return "", nil
	}
	repo := fieldText(field(ticket, "repo"))
	entry, err := rosterData.TeamForRepo(repo)
	if err != nil {
		if errors.Is(err, store.ErrDelegate) {
			return "", err
		}
		return "", failf("%v", err)
	}
	if !entry.IsObject() {
		return "", nil
	}
	name := entry.Obj.GetOr("name")
	if !name.Truthy() {
		return "", nil
	}
	return name.PyStr()
}

// Stats entspricht costs.stats.
func Stats(tickets []*pyjson.Object, rosterData *roster.Data, team *string, today bool, now int64) (*pyjson.Object, error) {
	type bucket struct {
		total   float64
		today   float64
		tickets int64
	}
	buckets := map[string]*bucket{}
	for _, ticket := range tickets {
		name, err := teamName(rosterData, ticket)
		if err != nil {
			return nil, err
		}
		if team != nil && name != *team {
			continue
		}
		snapshot, _ := field(ticket, "cost").(*pyjson.Object)
		var total, day float64
		if truthy(field(ticket, "worktree")) && truthy(field(ticket, "sessions")) {
			fresh := index.Collect(ticket, now)
			total = floatOf(field(fresh, "total"))
			day = floatOf(field(fresh, "today"))
		} else {
			total = costOrZero(field(snapshot, "total"))
			day = costOrZero(field(snapshot, "today"))
		}
		current, ok := buckets[name]
		if !ok {
			current = &bucket{}
			buckets[name] = current
		}
		current.total += total
		current.today += day
		emphasized := total
		if today {
			emphasized = day
		}
		if emphasized != 0 {
			current.tickets++
		}
	}
	names := make([]string, 0, len(buckets))
	for name := range buckets {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := pyjson.Array{}
	for _, name := range names {
		entry := buckets[name]
		rows = append(rows, pyjson.New().
			Set("name", name).
			Set("total", roundPy(entry.total, 6)).
			Set("today", roundPy(entry.today, 6)).
			Set("tickets", entry.tickets))
	}
	// Python summiert die gerundeten Zeilenwerte in Namensreihenfolge.
	var totalSum, todaySum float64
	for _, value := range rows {
		row := value.(*pyjson.Object)
		if today {
			totalSum += floatOf(field(row, "today"))
		} else {
			totalSum += floatOf(field(row, "total"))
		}
		todaySum += floatOf(field(row, "today"))
	}
	return pyjson.New().
		Set("generated_at", now).
		Set("currency", "USD").
		Set("teams", rows).
		Set("total", roundPy(totalSum, 6)).
		Set("today", roundPy(todaySum, 6)), nil
}

func floatOf(value any) float64 {
	parsed, _ := number(value)
	return parsed
}

func costOrZero(value any) float64 {
	if parsed, ok := number(value); ok {
		return parsed
	}
	return 0
}
