// Agenten- und Orchestratorstarts: `hc run` im Worktree oder im
// Orchestrator-Ordner, dazu Herdrs Seitenleiste und Claudes Vertrauensmarke.
package wake

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// StartResult ist das Ergebnis eines Agentenstarts.
type StartResult struct {
	Result   string
	Terminal *string
	Name     *string
	Error    string
	Warning  string
}

// OrchestratorStart ist das Ergebnis eines Orchestratorstarts.
type OrchestratorStart struct {
	Terminal *string
	Name     string
	Warning  string
}

// startFailed ist der Startzustand, wenn ein Start scheitert.
const startFailed = "unterdrückt: start fehlgeschlagen"

// objectAddress liest das Feld `address` aus der Antwort.
func objectAddress(answer jsonv.Value) *string {
	if !answer.IsObject() {
		return nil
	}
	value := answer.Obj.GetOr("address")
	if !value.IsTruthy() {
		return nil
	}
	text, err := value.ScalarText()
	if err != nil {
		return nil
	}
	return &text
}

// rowAddress liest `address` aus der Zeile, sonst `target`.
func rowAddress(row jsonv.Value, target string) string {
	if row.IsObject() {
		address := row.Obj.GetOr("address")
		if address.IsTruthy() {
			if text, err := address.ScalarText(); err == nil {
				return text
			}
		}
	}
	return target
}

// startVisible startet ein Terminal mit Prompt und Labels und platziert es in
// Herdrs Seitenleiste.
func startVisible(db *store.DB, tx *store.Tx, name, cwd string, argv []string,
	prompt *string, labels [][2]string, tabName string) (jsonv.Value, string, error) {
	warning := ""
	var place *hc.Placement
	placement := func() (hc.Placement, error) {
		if tx != nil {
			return hc.PlacementFor(db, tx)
		}
		var found hc.Placement
		err := db.Locked(func(inner *store.Tx) error {
			value, err := hc.PlacementFor(db, inner)
			if err != nil {
				return err
			}
			found = value
			return nil
		})
		return found, err
	}
	if placement, err := placement(); err != nil {
		warning = "Herdr-Seitenleiste: " + err.Error()
	} else {
		place = &placement
		labels = append(append([][2]string{}, labels...), hc.Labels(placement)...)
	}
	answer, err := hc.Run(name, cwd, argv, prompt, labels, true)
	if err != nil {
		return jsonv.Value{}, warning, err
	}
	if place != nil {
		if err := hc.Finish(*place, tabName); err != nil {
			warning = "Herdr-Seitenleiste: " + err.Error()
		}
	}
	return answer, warning, nil
}

// StartAgent startet einen Agenten an einem Ticket oder weckt ihn, wenn er
// schon läuft.
func StartAgent(db *store.DB, tx *store.Tx, data *roster.Data,
	ticket *jsonv.Object, agentName string) (StartResult, error) {
	team, err := TeamForTicketStrict(data, ticket)
	if err != nil {
		return StartResult{}, err
	}
	entry, err := AgentInTeam(team, agentName)
	if err != nil {
		return StartResult{}, err
	}
	live, err := hc.Live()
	if err != nil {
		live = map[string]jsonv.Value{}
	}
	id, err := ticketTextValue(ticket, "id")
	if err != nil {
		return StartResult{}, err
	}
	name := hc.TerminalName(agentName, id, &team.Name)
	legacy := hc.TerminalName(agentName, id, nil)
	targets := []string{name}
	legacyTeam, err := LegacyTeamName(data)
	if err != nil {
		return StartResult{}, err
	}
	if team.Name == legacyTeam {
		targets = append(targets, legacy)
	}
	for _, target := range targets {
		if row, ok := live[target]; ok {
			return StartResult{
				Result:   "geweckt",
				Terminal: new(rowAddress(row, target)),
				Name:     new(target),
			}, nil
		}
	}
	limit, err := AtLimit(db, data, live, team)
	if err != nil {
		return StartResult{}, err
	}
	if limit {
		return StartResult{Result: "unterdrückt: voll"}, nil
	}
	worktree, err := ticketOptional(ticket, "worktree")
	if err != nil {
		return StartResult{}, err
	}
	if worktree == "" {
		return StartResult{}, &roster.Error{Msg: id + ": Worktree fehlt (kein Pfad); " +
			"heddle dispatch legt ihn an"}
	}
	info, err := os.Stat(worktree)
	if err != nil || !info.IsDir() {
		return StartResult{}, &roster.Error{Msg: id + ": Worktree fehlt (" + worktree + "); " +
			"heddle dispatch legt ihn an"}
	}
	if len(entry.Argv) == 0 {
		return StartResult{
			Result: startFailed,
			Name:   new(name),
			Error:  "Agent " + agentName + " hat kein argv im Roster",
		}, nil
	}
	if isClaude(entry.Argv) {
		ensureTrust(worktree)
	}
	var reviewer *string
	if team.ReviewerSet {
		reviewer = &team.Reviewer
	}
	prompt, err := startPrompt(db, data, ticket, entry, reviewer)
	if err != nil {
		return StartResult{Result: startFailed, Name: new(name), Error: err.Error()}, nil
	}
	answer, warning, err := startVisible(db, tx, name, worktree, entry.Argv,
		&prompt, [][2]string{
			{"heddle.agent", agentName},
			{"heddle.ticket", id},
			{"heddle.team", team.Name},
		}, id)
	if err != nil {
		return StartResult{Result: startFailed, Name: new(name), Error: err.Error()}, nil
	}
	return StartResult{
		Result:   "gestartet",
		Terminal: objectAddress(answer),
		Name:     new(name),
		Warning:  warning,
	}, nil
}

// StartOrchestrator startet den Orchestrator eines Teams.
func StartOrchestrator(db *store.DB, tx *store.Tx, data *roster.Data, teamName string) (OrchestratorStart, error) {
	var team Team
	var ok bool
	var err error
	if teamName != "" {
		team, err = TeamByName(data, teamName)
	} else {
		team, ok, err = FirstTeam(data)
		if err == nil && !ok {
			return OrchestratorStart{}, &roster.Error{Msg: "Kein Team im Roster; heddle team add …"}
		}
	}
	if err != nil {
		return OrchestratorStart{}, err
	}
	if team.Name == "" {
		return OrchestratorStart{}, &roster.Error{Msg: "Kein Team im Roster; heddle team add …"}
	}
	folder, err := orchestratorDir(team.Name)
	if err != nil {
		return OrchestratorStart{}, err
	}
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return OrchestratorStart{}, err
	}
	text, err := orchestratorPrompt(db, data, team)
	if err != nil {
		return OrchestratorStart{}, err
	}
	if err := os.WriteFile(filepath.Join(folder, "AGENTS.md"), []byte(text), 0o666); err != nil {
		return OrchestratorStart{}, err
	}
	if len(team.OrchestratorArgv) == 0 {
		return OrchestratorStart{}, &roster.Error{Msg: "Team " + team.Name +
			": Orchestrator hat kein argv im Roster"}
	}
	if isClaude(team.OrchestratorArgv) {
		ensureTrust(folder)
	}
	name := hc.OrchestratorName(team.Name)
	prompt := "Du bist der Fabric-Orchestrator für Team " + team.Name +
		". Lies AGENTS.md und dann heddle inbox --team " + team.Name +
		" und heddle list --team " + team.Name + "."
	answer, warning, err := startVisible(db, tx, name, folder, team.OrchestratorArgv,
		&prompt, [][2]string{
			{"heddle.role", "orchestrator"},
			{"heddle.team", team.Name},
		}, "Orchestrator")
	if err != nil {
		return OrchestratorStart{}, err
	}
	return OrchestratorStart{Terminal: objectAddress(answer), Name: name, Warning: warning}, nil
}

// RememberSession trägt eine Session im Ticket ein oder aktualisiert sie.
func RememberSession(ticket *jsonv.Object, agent, name string, terminal *string) error {
	raw, _ := ticket.Get("sessions")
	sessions := arrayOf(raw)
	found := false
	for _, value := range sessions {
		session := objectOf(value)
		if session == nil {
			continue
		}
		stored, _ := session.Get("name")
		text, ok := stored.(string)
		if !ok || text != name {
			continue
		}
		found = true
		if terminal != nil {
			current, _ := session.Get("terminal")
			same := false
			if text, ok := current.(string); ok && text == *terminal {
				same = true
			}
			if !same {
				session.Set("terminal", *terminal)
				session = deleteKey(session, "seen_live")
				replaceSession(sessions, name, session)
			}
			session = deleteKey(session, "ended")
			replaceSession(sessions, name, session)
			sessions = arrayOfMust(ticket, "sessions")
		}
		break
	}
	if found {
		return nil
	}
	at, err := nowMS()
	if err != nil {
		return err
	}
	var terminalValue any
	if terminal != nil {
		terminalValue = *terminal
	}
	session := jsonv.New().
		Set("agent", agent).
		Set("terminal", terminalValue).
		Set("name", name).
		Set("started_at", at)
	sessions = append(sessions, session)
	ticket.Set("sessions", jsonv.Array(sessions))
	return nil
}

// replaceSession tauscht eine Session im Ticket aus.
func replaceSession(sessions []any, name string, fresh *jsonv.Object) {
	for index, value := range sessions {
		session := objectOf(value)
		if session == nil {
			continue
		}
		stored, _ := session.Get("name")
		if text, ok := stored.(string); ok && text == name {
			sessions[index] = fresh
			return
		}
	}
}

// arrayOfMust liest ein Listenfeld erneut als `any`-Liste.
func arrayOfMust(ticket *jsonv.Object, key string) []any {
	raw, _ := ticket.Get(key)
	return arrayOf(raw)
}

// isClaude meldet, ob das Programm Claude ist, auch als Pfad.
func isClaude(argv []string) bool {
	return len(argv) > 0 && filepath.Base(argv[0]) == "claude"
}

// claudePath liefert den Pfad zu Claudes Konfigurationsdatei.
func claudePath() string {
	raw := envconfig.Get("HEDDLE_CLAUDE_JSON")
	if raw == "" {
		raw = "~/.claude.json"
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			raw = filepath.Join(home, raw[1:])
		}
	}
	absolute, err := filepath.Abs(raw)
	if err != nil {
		return raw
	}
	return absolute
}

// claudeWarn gibt eine Warnung auf stderr aus.
func claudeWarn(text string) {
	fmt.Fprintf(os.Stderr, "Warnung: %s\n", text)
}

// ensureTrust markiert den Ordner in Claudes Konfiguration als vertrauenswürdig
// und ersetzt dabei nur diesen Schlüssel atomar.
func ensureTrust(folder string) bool {
	if folder == "" {
		return false
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return false
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err == nil {
		folder = resolved
	}
	path := claudePath()
	for attempt := 0; attempt < 3; attempt++ {
		stat, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				claudeWarn(path + " fehlt; Claude fragt beim Start nach dem Vertrauen")
				return false
			}
			claudeWarn(path + " ist nicht lesbar (" + err.Error() + "); Claude fragt nach dem Vertrauen")
			return false
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			claudeWarn(path + " ist nicht lesbar (" + err.Error() + "); Claude fragt nach dem Vertrauen")
			return false
		}
		parsed, err := jsonv.Parse(raw)
		data, ok := parsed.(*jsonv.Object)
		if err != nil || !ok {
			detail := "kein JSON-Objekt"
			if err != nil {
				detail = err.Error()
			}
			claudeWarn(path + " ist kein gültiges JSON (" + detail + "); Datei bleibt unverändert")
			return false
		}
		if claudeTrusted(data, folder) {
			return true
		}
		markTrusted(data, folder)
		encoded, err := jsonv.Marshal(data)
		if err != nil {
			claudeWarn(path + " ist kein gültiges JSON (" + err.Error() + "); Datei bleibt unverändert")
			return false
		}
		text := string(encoded) + "\n"
		handle, err := os.CreateTemp(filepath.Dir(path), ".claude-*.json")
		if err != nil {
			claudeWarn(path + ": kein temporärer Ordner zum Schreiben (" + err.Error() + ")")
			return false
		}
		temp := handle.Name()
		_, writeErr := handle.WriteString(text)
		closeErr := handle.Close()
		if writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			os.Remove(temp)
			claudeWarn(path + " konnte nicht geschrieben werden (" + writeErr.Error() + "); Claude fragt nach dem Vertrauen")
			return false
		}
		if err := os.Chmod(temp, stat.Mode().Perm()); err != nil {
			os.Remove(temp)
			claudeWarn(path + " konnte nicht geschrieben werden (" + err.Error() + "); Claude fragt nach dem Vertrauen")
			return false
		}
		fresh, err := os.ReadFile(path)
		if err != nil || string(fresh) != string(raw) {
			os.Remove(temp)
			continue
		}
		if err := os.Rename(temp, path); err != nil {
			os.Remove(temp)
			claudeWarn(path + " konnte nicht geschrieben werden (" + err.Error() + "); Claude fragt nach dem Vertrauen")
			return false
		}
		return true
	}
	claudeWarn(path + " hat sich 3-mal während des Schreibens geändert; Datei bleibt unverändert")
	return false
}

// claudeTrusted meldet, ob der Ordner in Claudes Konfiguration vertraut ist.
func claudeTrusted(data *jsonv.Object, folder string) bool {
	projects, _ := data.Get("projects")
	object := objectOf(projects)
	if object == nil {
		return false
	}
	entryValue, _ := object.Get(folder)
	entry := objectOf(entryValue)
	if entry == nil {
		return false
	}
	value, ok := entry.Get("hasTrustDialogAccepted")
	return ok && value == true
}

// markTrusted setzt die Vertrauensmarke für den Ordner.
func markTrusted(data *jsonv.Object, folder string) {
	projectsValue, _ := data.Get("projects")
	projects := objectOf(projectsValue)
	if projects == nil {
		projects = jsonv.New()
		data.Set("projects", projects)
	}
	entryValue, _ := projects.Get(folder)
	entry := objectOf(entryValue)
	if entry == nil {
		entry = jsonv.New()
		projects.Set(folder, entry)
	}
	entry.Set("hasTrustDialogAccepted", true)
}
