// Teams anlegen, ändern und entfernen.
package config

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// AddTeam legt ein Team an.
func AddTeam(db *store.DB, actor, name string, repos []string, membersJSON string, orchestratorArgvJSON, orchestratorPrompt, reviewer, maxSessions, fabric *string) (roster.Value, error) {
	var entry roster.Value
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		checked, err := roster.CheckName(name)
		if err != nil {
			return "", err
		}
		name = checked
		fabricName, err := teamFabric(data, fabric)
		if err != nil {
			return "", err
		}
		if len(repos) == 0 {
			return "", failf("Fehlt: --repo PFAD")
		}
		normalized := make([]string, len(repos))
		for index, repo := range repos {
			normalized[index], err = roster.NormalizeRepo(repo)
			if err != nil {
				return "", err
			}
		}
		members, err := roster.ParseMembers(membersJSON, "--members-json")
		if err != nil {
			return "", err
		}
		if reviewer == nil || strings.TrimSpace(*reviewer) == "" {
			return "", failf("Fehlt: --reviewer NAME")
		}
		reviewerName := strings.TrimSpace(*reviewer)
		limit := roster.DefaultMaxSessions
		if maxSessions != nil && strings.TrimSpace(*maxSessions) != "" {
			limit, err = roster.CheckSessionsText(*maxSessions, "max_sessions")
			if err != nil {
				return "", err
			}
		}
		teams, err := teamEntries(data)
		if err != nil {
			return "", err
		}
		for _, existing := range teams {
			if existing.IsObject() && equalName(existing.Obj, name) {
				return "", failf("Team „%s“ gibt es schon; wähle einen anderen Namen", name)
			}
		}
		defaults := rootOrchestrator(data)
		var argv []string
		if orchestratorArgvJSON != nil {
			argv, err = roster.ParseArgv(*orchestratorArgvJSON, "--orchestrator-argv-json")
			if err != nil {
				return "", err
			}
		} else {
			argv, err = argvOf(defaults)
			if err != nil {
				return "", err
			}
			if len(argv) == 0 {
				return "", failf("--orchestrator-argv-json fehlt: Team braucht ein Orchestrator-Programm")
			}
		}
		explicitPrompt := ""
		if orchestratorPrompt != nil {
			explicitPrompt = strings.TrimSpace(*orchestratorPrompt)
		}
		prompt := ""
		template := ""
		if explicitPrompt != "" {
			prompt = *orchestratorPrompt
		} else {
			prompt = "prompts/orchestrator-" + name + ".md"
			if defaults != nil {
				template, err = stringValue(defaults.GetOr("prompt"))
				if err != nil {
					return "", err
				}
			}
			if template == "" {
				template = roster.DefaultOrchestratorPrompt
			}
		}
		if err := roster.ValidateTeam(data, name, normalized, members, reviewerName, limit, ""); err != nil {
			return "", err
		}
		if template != "" {
			_, found, err := db.PromptGet(prompt)
			if err != nil {
				return "", err
			}
			if !found {
				raw, exists, err := db.PromptGet(template)
				if err != nil {
					return "", err
				}
				if !exists {
					return "", failf("Orchestrator-Vorlage fehlt: %s; lege sie an oder gib --orchestrator-prompt PFAD an", template)
				}
				if err := db.PromptSet(tx, prompt, raw); err != nil {
					return "", err
				}
			}
		}
		entry = roster.Fields(
			"name", roster.String(name),
			"fabric", roster.String(fabricName),
			"repos", roster.StringList(normalized),
			"orchestrator", roster.Fields(
				"argv", roster.StringList(argv),
				"prompt", roster.String(prompt),
			),
			"members", roster.List(members),
			"reviewer", roster.String(reviewerName),
			"max_sessions", roster.Integer(limit),
		)
		teams = append(teams, entry)
		setList(data.Root(), "teams", teams)
		if err := syncDerived(data); err != nil {
			return "", err
		}
		descriptions, err := roster.MemberDescriptions(members)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(
			"Team %s angelegt: %d Repo(s), Mitglieder %s, Prüfer %s, max_sessions %d, Fabric %s",
			name, len(normalized), strings.Join(descriptions, ", "), reviewerName, limit, fabricName), nil
	})
	return entry, err
}

// EditTeam ändert ein Team.
func EditTeam(db *store.DB, actor, name string, rename *string, repos []string, membersJSON, orchestratorArgvJSON, orchestratorPrompt, reviewer, maxSessions, brief, fabric *string) (string, error) {
	message := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		entry, err := data.TeamObject(roster.String(name))
		if err != nil {
			return "", err
		}
		target := name
		if rename != nil {
			candidate := strings.TrimSpace(*rename)
			if candidate == "" {
				return "", failf("Der neue Name ist leer")
			}
			if candidate != name {
				target, err = roster.CheckName(candidate)
				if err != nil {
					return "", err
				}
				teams, err := teamEntries(data)
				if err != nil {
					return "", err
				}
				for _, item := range teams {
					if item.IsObject() && equalName(item.Obj, target) {
						return "", failf("Team „%s“ gibt es schon; wähle einen anderen Namen", target)
					}
				}
				live, err := roster.TeamLive(db, data, name)
				if err != nil {
					return "", err
				}
				if len(live) > 0 {
					return "", failf("Team „%s“ lässt sich nicht umbenennen: %s.", name, strings.Join(liveBlockers(live, name), "; "))
				}
			}
		}

		oldRepos, err := roster.TeamRepos(roster.ObjectValue(entry))
		if err != nil {
			return "", err
		}
		finalRepos := oldRepos
		if repos != nil {
			if len(repos) == 0 {
				return "", failf("Fehlt: --repo PFAD")
			}
			finalRepos = make([]string, len(repos))
			for index, repo := range repos {
				finalRepos[index], err = roster.NormalizeRepo(repo)
				if err != nil {
					return "", err
				}
			}
		}

		oldMembers := []roster.Value{}
		for _, member := range entry.GetOr("members").ItemsOrNil() {
			if member.IsObject() {
				oldMembers = append(oldMembers, roster.ObjectValue(member.Obj.Clone()))
			}
		}
		finalMembers := oldMembers
		if membersJSON != nil {
			finalMembers, err = roster.ParseMembers(*membersJSON, "--members-json")
			if err != nil {
				return "", err
			}
		}

		oldReviewer, err := stringValue(entry.GetOr("reviewer"))
		if err != nil {
			return "", err
		}
		finalReviewer := oldReviewer
		if reviewer != nil {
			finalReviewer = strings.TrimSpace(*reviewer)
			if finalReviewer == "" {
				return "", failf("Fehlt: --reviewer NAME")
			}
		}

		oldLimit := entry.GetOr("max_sessions")
		oldLimitValue := roster.DefaultMaxSessions
		if oldLimit.Kind != roster.NullKind {
			oldLimitValue, err = roster.CheckSessionsText(oldLimit.Text, "max_sessions")
			if err != nil {
				return "", err
			}
		}
		finalLimit := oldLimitValue
		if maxSessions != nil {
			finalLimit, err = roster.CheckSessionsText(*maxSessions, "max_sessions")
			if err != nil {
				return "", err
			}
		}

		orchestrator := roster.TeamOrchestrator(entry)
		oldArgv, err := argvOf(orchestrator)
		if err != nil {
			return "", err
		}
		finalArgv := oldArgv
		if orchestratorArgvJSON != nil {
			finalArgv, err = roster.ParseArgv(*orchestratorArgvJSON, "--orchestrator-argv-json")
			if err != nil {
				return "", err
			}
		}
		oldPrompt := roster.DefaultOrchestratorPrompt
		if rawPrompt := orchestrator.GetOr("prompt"); rawPrompt.IsTruthy() {
			oldPrompt, err = rawPrompt.ScalarText()
			if err != nil {
				return "", err
			}
		}
		finalPrompt := oldPrompt
		if orchestratorPrompt != nil {
			finalPrompt = *orchestratorPrompt
		}

		oldBrief, err := stringValue(entry.GetOr("brief"))
		if err != nil {
			return "", err
		}
		finalBrief := oldBrief
		if brief != nil {
			finalBrief = strings.TrimSpace(*brief)
		}

		oldFabric := roster.FabricOfTeam(roster.ObjectValue(entry))
		finalFabric := oldFabric
		if fabric != nil {
			finalFabric, err = teamFabric(data, fabric)
			if err != nil {
				return "", err
			}
		}

		if err := roster.ValidateTeam(data, target, finalRepos, finalMembers, finalReviewer, finalLimit, name); err != nil {
			return "", err
		}

		changes := []string{}
		if target != name {
			changes = append(changes, "Name "+name+" → "+target)
		}
		if !sameStrings(finalRepos, oldRepos) {
			changes = append(changes, "Repos "+dashJoin(oldRepos)+" → "+strings.Join(finalRepos, ", "))
		}
		if !sameValues(finalMembers, oldMembers) {
			oldDescriptions, err := roster.MemberDescriptions(oldMembers)
			if err != nil {
				return "", err
			}
			newDescriptions, err := roster.MemberDescriptions(finalMembers)
			if err != nil {
				return "", err
			}
			changes = append(changes, "Mitglieder "+dashJoin(oldDescriptions)+" → "+strings.Join(newDescriptions, ", "))
		}
		if finalReviewer != oldReviewer {
			oldText := oldReviewer
			if oldText == "" {
				oldText = "—"
			}
			changes = append(changes, "Prüfer "+oldText+" → "+finalReviewer)
		}
		if finalLimit != oldLimitValue {
			changes = append(changes, fmt.Sprintf("max_sessions %d → %d", oldLimitValue, finalLimit))
		}
		if !sameStrings(finalArgv, oldArgv) {
			changes = append(changes, "orchestrator argv "+strings.Join(finalArgv, " "))
		}
		if finalPrompt != oldPrompt {
			changes = append(changes, "orchestrator_prompt "+finalPrompt)
		}
		if finalBrief != oldBrief {
			changes = append(changes, fmt.Sprintf("Brief %d → %d Zeichen",
				utf8.RuneCountInString(oldBrief), utf8.RuneCountInString(finalBrief)))
		}
		if finalFabric != oldFabric {
			changes = append(changes, "Fabric "+oldFabric+" → "+finalFabric)
		}
		if len(changes) == 0 {
			return "", failf("Nichts zu ändern: nutze --rename, --repo, --members-json, --reviewer, --max-sessions, --orchestrator-argv-json, --orchestrator-prompt, --brief/--brief-file oder --fabric")
		}

		entry.Set("name", roster.String(target))
		if target != name {
			previous := []string{}
			for _, item := range entry.GetOr("previous_names").ItemsOrNil() {
				if item.Kind == roster.StringKind && strings.TrimSpace(item.Text) != "" {
					previous = append(previous, strings.TrimSpace(item.Text))
				}
			}
			previous = append(previous, name)
			deduped := []string{}
			seen := map[string]bool{}
			for _, alias := range previous {
				if seen[alias] || alias == target {
					continue
				}
				seen[alias] = true
				deduped = append(deduped, alias)
			}
			entry.Set("previous_names", roster.StringList(deduped))
		}
		entry.Set("repos", roster.StringList(finalRepos))
		entry.Set("members", roster.List(finalMembers))
		entry.Set("reviewer", roster.String(finalReviewer))
		entry.Set("max_sessions", roster.Integer(finalLimit))
		entry.Set("brief", roster.String(finalBrief))
		entry.Set("fabric", roster.String(finalFabric))
		orchestrator.Set("argv", roster.StringList(finalArgv))
		orchestrator.Set("prompt", roster.String(finalPrompt))
		if err := syncDerived(data); err != nil {
			return "", err
		}
		message = "Team " + name + " geändert: " + joinChanges(changes)
		return message, nil
	})
	return message, err
}

// RemoveTeam entfernt ein Team.
func RemoveTeam(db *store.DB, actor, name string) (string, error) {
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		entry, err := data.TeamObject(roster.String(name))
		if err != nil {
			return "", err
		}
		repos, err := roster.TeamRepos(roster.ObjectValue(entry))
		if err != nil {
			return "", err
		}
		blockers := []string{}
		tickets, err := openTicketsForRepos(db, repos)
		if err != nil {
			return "", err
		}
		if len(tickets) > 0 {
			blockers = append(blockers, "offene Tickets "+strings.Join(tickets, ", "))
		}
		live, err := roster.TeamLive(db, data, name)
		if err != nil {
			return "", err
		}
		blockers = append(blockers, liveBlockers(live, name)...)
		if len(blockers) > 0 {
			return "", failf("Team „%s“ lässt sich nicht löschen: %s.", name, strings.Join(blockers, "; "))
		}
		teams, err := teamEntries(data)
		if err != nil {
			return "", err
		}
		kept := []roster.Value{}
		for _, item := range teams {
			if item.IsObject() && item.Obj == entry {
				continue
			}
			kept = append(kept, item)
		}
		setList(data.Root(), "teams", kept)
		if len(kept) > 0 {
			if err := syncDerived(data); err != nil {
				return "", err
			}
		} else {
			// Ohne Team darf die Spiegelung keine Agenten wiederbeleben.
			data.Root().Set("agents", roster.List(nil))
			data.Root().Set("reviewer", roster.String(""))
		}
		return "Team " + name + " entfernt", nil
	})
	return name, err
}

// teamFabric löst den Fabric-Namen auf; ohne Angabe gilt der Standard.
func teamFabric(data *roster.Data, raw *string) (string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return roster.DefaultFabric, nil
	}
	name, err := roster.CheckFabricName(*raw)
	if err != nil {
		return "", err
	}
	known := data.FabricNames()
	for _, candidate := range known {
		if candidate == name {
			return name, nil
		}
	}
	return "", failf("Unbekanntes Fabric: %s (vorhanden: %s)", name, strings.Join(known, ", "))
}

// argvOf liest die Programmargumente eines Orchestrator-Objekts.
func argvOf(entry *roster.Object) ([]string, error) {
	if entry == nil {
		return nil, nil
	}
	raw := entry.GetOr("argv")
	if !raw.IsTruthy() {
		return nil, nil
	}
	if !raw.IsList() {
		return nil, failf("argv muss eine JSON-Liste sein")
	}
	argv := make([]string, len(raw.Items))
	for index, item := range raw.Items {
		text, err := item.ScalarText()
		if err != nil {
			return nil, err
		}
		argv[index] = text
	}
	return argv, nil
}

// liveBlockers sammelt laufende Orchestratoren und Sessions eines Teams.
func liveBlockers(live map[string]roster.Value, name string) []string {
	orchestrators := []string{}
	sessions := []string{}
	for terminal := range live {
		if roster.IsOrchestrator(terminal) {
			orchestrators = append(orchestrators, terminal)
			continue
		}
		sessions = append(sessions, terminal)
	}
	sort.Strings(orchestrators)
	sort.Strings(sessions)
	blockers := []string{}
	if len(orchestrators) > 0 {
		blockers = append(blockers, fmt.Sprintf(
			"Orchestrator %s läuft (stoppe ihn zuerst mit heddle orchestrator stop %s)",
			strings.Join(orchestrators, ", "), name))
	}
	if len(sessions) > 0 {
		blockers = append(blockers, "laufende Sessions "+strings.Join(sessions, ", ")+
			" (beende sie zuerst mit hc kill <terminal>)")
	}
	return blockers
}

// checkedLive liest die laufenden Terminals; ein Fehler von `hc` wird zur
// Meldung.
func checkedLive() (map[string]roster.Value, error) {
	live, err := roster.Live()
	if err != nil {
		var hcError *roster.HcError
		if errors.As(err, &hcError) {
			return nil, failf("Laufende Sessions sind nicht prüfbar: %s", hcError.Msg)
		}
		return nil, err
	}
	return live, nil
}

// busyReasons sammelt offene Tickets und laufende Sessions eines Agenten.
func busyReasons(db *store.DB, data *roster.Data, name string, live map[string]roster.Value) ([]string, error) {
	reasons := []string{}
	tickets, err := openTicketsByName(db, name)
	if err != nil {
		return nil, err
	}
	if len(tickets) > 0 {
		reasons = append(reasons, "offene Tickets: "+strings.Join(tickets, ", "))
	}
	running := runningSessions(name, live)
	if len(running) > 0 {
		reasons = append(reasons, "laufende Sessions: "+strings.Join(running, ", "))
	}
	return reasons, nil
}

// openTicketsByName liefert die offenen Ticket-IDs eines Agenten.
func openTicketsByName(db *store.DB, name string) ([]string, error) {
	rows, err := db.SQL.Query(
		"SELECT id, COALESCE(status,''), COALESCE(assignee,'') " +
			"FROM tickets ORDER BY number")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id, status, assignee string
		if err := rows.Scan(&id, &status, &assignee); err != nil {
			return nil, err
		}
		if assignee != name || status == "done" || status == "dropped" {
			continue
		}
		out = append(out, id+" ("+status+")")
	}
	return out, rows.Err()
}

// openTicketsForRepos entspricht dem Ticket-Filter von remove_team.
func openTicketsForRepos(db *store.DB, repos []string) ([]string, error) {
	rows, err := db.SQL.Query(
		"SELECT id, COALESCE(status,''), COALESCE(repo,'') FROM tickets ORDER BY number")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id, status, repo string
		if err := rows.Scan(&id, &status, &repo); err != nil {
			return nil, err
		}
		if status != "todo" && status != "doing" && status != "review" {
			continue
		}
		if repo == "" {
			continue
		}
		normalized, err := roster.NormalizeRepo(repo)
		if err != nil {
			continue
		}
		if contains(repos, normalized) {
			out = append(out, id+" ("+status+")")
		}
	}
	return out, rows.Err()
}

// runningSessions liefert die Terminals, die zu einem Agenten gehören.
func runningSessions(name string, live map[string]roster.Value) []string {
	prefix := "heddle-" + strings.ToLower(name) + "-"
	out := []string{}
	for terminal, row := range live {
		if strings.HasPrefix(terminal, prefix) || agentOf(row) == name {
			out = append(out, terminal)
		}
	}
	sort.Strings(out)
	return out
}

// agentOf liest den Agentennamen aus den Labels einer Terminalzeile.
func agentOf(row roster.Value) string {
	if !row.IsObject() {
		return ""
	}
	labels := row.Obj.GetOr("labels")
	if !labels.IsObject() {
		return ""
	}
	value := labels.Obj.GetOr("heddle.agent")
	if !value.IsTruthy() {
		return ""
	}
	text, err := value.ScalarText()
	if err != nil {
		return ""
	}
	return text
}

// dashJoin entspricht ", ".join(liste) or "—".
func dashJoin(items []string) string {
	if len(items) == 0 {
		return "—"
	}
	return strings.Join(items, ", ")
}

// sameStrings vergleicht zwei String-Listen elementweise.
func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// sameValues vergleicht zwei JSON-Werte elementweise.
func sameValues(left, right []roster.Value) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !equalJSON(left[index], right[index]) {
			return false
		}
	}
	return true
}

// equalJSON vergleicht JSON-Werte (Zahlen über ihren Wert).
func equalJSON(left, right roster.Value) bool {
	if left.Kind != right.Kind {
		return false
	}
	switch left.Kind {
	case roster.NullKind:
		return true
	case roster.BoolKind:
		return left.Flag == right.Flag
	case roster.NumberKind:
		return numericEqual(left.Text, right.Text)
	case roster.StringKind:
		return left.Text == right.Text
	case roster.ArrayKind:
		if len(left.Items) != len(right.Items) {
			return false
		}
		for index := range left.Items {
			if !equalJSON(left.Items[index], right.Items[index]) {
				return false
			}
		}
		return true
	case roster.ObjectKind:
		if left.Obj.Len() != right.Obj.Len() {
			return false
		}
		for _, key := range left.Obj.Keys() {
			other, ok := right.Obj.Get(key)
			if !ok {
				return false
			}
			value, _ := left.Obj.Get(key)
			if !equalJSON(value, other) {
				return false
			}
		}
		return true
	}
	return false
}

// numericEqual vergleicht zwei JSON-Zahlen über ihren Wert.
func numericEqual(left, right string) bool {
	if left == right {
		return true
	}
	leftFloat, leftErr := strconv.ParseFloat(left, 64)
	rightFloat, rightErr := strconv.ParseFloat(right, 64)
	return leftErr == nil && rightErr == nil && leftFloat == rightFloat
}

// contains meldet, ob die Liste den Wert enthält.
func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
