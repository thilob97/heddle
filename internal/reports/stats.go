// Kosten je Team: frisch aus den Session-Protokollen, sonst aus dem
// gespeicherten Schnappschuss.
package reports

import (
	"sort"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
)

// teamName liefert das Team eines Tickets; ohne Roster oder Repo leer.
func teamName(rosterData *roster.Data, ticket *jsonv.Object) (string, error) {
	if rosterData == nil || !isTruthy(field(ticket, "repo")) {
		return "", nil
	}
	repo := fieldText(field(ticket, "repo"))
	entry, err := rosterData.TeamForRepo(repo)
	if err != nil {
		return "", failf("%v", err)
	}
	if !entry.IsObject() {
		return "", nil
	}
	name := entry.Obj.GetOr("name")
	if !name.IsTruthy() {
		return "", nil
	}
	return name.ScalarText()
}

// Stats berechnet die Kosten je Team.
func Stats(tickets []*jsonv.Object, rosterData *roster.Data, team *string, today bool, now int64) (*jsonv.Object, error) {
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
		snapshot, _ := field(ticket, "cost").(*jsonv.Object)
		var total, day float64
		if isTruthy(field(ticket, "worktree")) && isTruthy(field(ticket, "sessions")) {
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
	rows := jsonv.Array{}
	for _, name := range names {
		entry := buckets[name]
		rows = append(rows, jsonv.New().
			Set("name", name).
			Set("total", roundPy(entry.total, 6)).
			Set("today", roundPy(entry.today, 6)).
			Set("tickets", entry.tickets))
	}
	// Die Zeilenwerte werden gerundet in Namensreihenfolge summiert.
	var totalSum, todaySum float64
	for _, value := range rows {
		row := value.(*jsonv.Object)
		if today {
			totalSum += floatOf(field(row, "today"))
		} else {
			totalSum += floatOf(field(row, "total"))
		}
		todaySum += floatOf(field(row, "today"))
	}
	return jsonv.New().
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
