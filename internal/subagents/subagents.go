// Package subagents liest die internen Subagenten laufender Agenten-Sessions
// aus den Protokollen von omp und Claude Code. Es wird nichts geschrieben; die
// Protokolle bleiben unangetastet.
//
// Eine Session ist ein laufendes hc-Terminal, das heddle über Ticket-Worktree
// oder Team-Orchestrator zuordnen kann. Die Subagenten liegen bei omp unter
// <session>/<Name>.jsonl (verschachtelt in <Name>/<Name>.<Kind>.jsonl), bei
// Claude unter <session>/subagents/agent-*.jsonl.
package subagents

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

const (
	// RunningWindowMS: ein Subagent ohne Ergebnis gilt so lange als laufend.
	RunningWindowMS = 10 * 60 * 1000
	// KeepFinishedMS: ältere erledigte Subagenten fallen aus der Ansicht.
	KeepFinishedMS = 24 * 60 * 60 * 1000
	// MaxNodes begrenzt die Knoten je Session.
	MaxNodes = 50
	// SummaryLimit begrenzt die Zusammenfassung in Zeichen.
	SummaryLimit = 120
)

// Statuswerte eines Knotens.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusUnknown = "unknown"
)

// Node ist ein Subagent samt seiner Kinder.
type Node struct {
	ID        string
	Name      string
	Status    string
	StartedAt int64
	UpdatedAt int64
	EndedAt   *int64
	Summary   *string
	Children  []*Node
}

// Entry ist eine laufende Session mit ihren Subagenten.
type Entry struct {
	Ticket    *string
	Team      string
	Agent     string
	Session   string
	Program   string
	Subagents []*Node
	// Address ist die hc-Terminaladresse; sie dient nur der Zuordnung.
	Address string
}

// JSON baut die Vertragsform eines Eintrags.
func (e Entry) JSON() *jsonv.Object {
	ticket := any(nil)
	if e.Ticket != nil {
		ticket = *e.Ticket
	}
	return jsonv.New().
		Set("ticket", ticket).
		Set("team", e.Team).
		Set("agent", e.Agent).
		Set("session", e.Session).
		Set("program", e.Program).
		Set("subagents", NodesJSON(e.Subagents))
}

// JSON baut die Vertragsform eines Knotens.
func (n *Node) JSON() *jsonv.Object {
	var ended any
	if n.EndedAt != nil {
		ended = *n.EndedAt
	}
	var summary any
	if n.Summary != nil {
		summary = *n.Summary
	}
	return jsonv.New().
		Set("id", n.ID).
		Set("name", n.Name).
		Set("status", n.Status).
		Set("started_at", n.StartedAt).
		Set("updated_at", n.UpdatedAt).
		Set("ended_at", ended).
		Set("summary", summary).
		Set("children", NodesJSON(n.Children))
}

// NodesJSON wandelt eine Knotenliste in JSON-Objekte.
func NodesJSON(nodes []*Node) jsonv.Array {
	out := make(jsonv.Array, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, node.JSON())
	}
	return out
}

// EntriesJSON wandelt Einträge in JSON-Objekte.
func EntriesJSON(entries []Entry) jsonv.Array {
	out := make(jsonv.Array, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.JSON())
	}
	return out
}

// List liefert je laufender Session einen Eintrag. filter begrenzt auf ein
// Ticket (leer = alle). now ist die Prüfzeit in Millisekunden.
func List(db *store.DB, now int64, filter string) ([]Entry, error) {
	rows, err := hc.Ls(false)
	if err != nil {
		return nil, err
	}
	tickets, err := ticketRows(db)
	if err != nil {
		return nil, err
	}
	stored, err := storedSessions(db)
	if err != nil {
		return nil, err
	}
	info := rosterInfoFor(db)
	byWorktree := map[string]*ticketRow{}
	for position := range tickets {
		ticket := &tickets[position]
		if ticket.Worktree == "" {
			continue
		}
		for _, path := range pathForms(ticket.Worktree) {
			byWorktree[path] = ticket
		}
	}
	byTerminal := map[string]storedSession{}
	for _, session := range stored {
		if session.Terminal != "" {
			byTerminal[session.Terminal] = newerStored(byTerminal[session.Terminal], session)
		}
	}
	byName := map[string]storedSession{}
	for _, session := range stored {
		if session.Name != "" {
			byName[session.Name] = newerStored(byName[session.Name], session)
		}
	}

	entries := make([]Entry, 0, len(rows))
	for _, row := range rows {
		live, ok := liveRow(row)
		if !ok {
			continue
		}
		entry, ok := entryFor(live, info, byWorktree, byTerminal, byName, now)
		if !ok {
			continue
		}
		if filter != "" && (entry.Ticket == nil || *entry.Ticket != filter) {
			continue
		}
		entries = append(entries, entry)
	}
	sortEntries(entries)
	return entries, nil
}

// TreesBySession liefert die Subagenten laufender Sessions, nach hc-Name und
// Terminaladresse. Ein leeres Ergebnis ist kein Fehler.
func TreesBySession(db *store.DB, now int64, filter string) (map[string][]*Node, error) {
	entries, err := List(db, now, filter)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]*Node, len(entries)*2)
	for _, entry := range entries {
		out[entry.Session] = entry.Subagents
		if entry.Address != "" {
			out[entry.Address] = entry.Subagents
		}
	}
	return out, nil
}

// AttachSessions hängt laufenden Ticket-Sessions das Feld subagents an. Ein
// nicht erreichbares hc lässt das Ticket unverändert.
func AttachSessions(db *store.DB, ticket *jsonv.Object, now int64) {
	ticketID := textOf(ticket, "id")
	if ticketID == "" {
		return
	}
	trees, err := TreesBySession(db, now, ticketID)
	if err != nil {
		return
	}
	raw, ok := ticket.Get("sessions")
	if !ok {
		return
	}
	sessions, ok := raw.(jsonv.Array)
	if !ok {
		return
	}
	for _, value := range sessions {
		session, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		for _, key := range []string{"name", "terminal"} {
			label := textOf(session, key)
			if label == "" {
				continue
			}
			if nodes, found := trees[label]; found {
				session.Set("subagents", NodesJSON(nodes))
				break
			}
		}
	}
}

// ------------------------------------------------------------------ Live

type live struct {
	Terminal string
	Name     string
	Address  string
	Cwd      string
	Agent    string
}

// liveRow liest eine laufende Terminalzeile; leere oder beendete fallen weg.
func liveRow(value jsonv.Value) (live, bool) {
	if !value.IsObject() {
		return live{}, false
	}
	if valueText(value.Obj.GetOr("state")) != "live" {
		return live{}, false
	}
	row := live{
		Name:    valueText(value.Obj.GetOr("name")),
		Address: valueText(value.Obj.GetOr("address")),
		Cwd:     valueText(value.Obj.GetOr("cwd")),
		Agent:   valueText(value.Obj.GetOr("agent")),
	}
	row.Terminal = row.Name
	if row.Terminal == "" {
		row.Terminal = row.Address
	}
	return row, row.Terminal != ""
}

// entryFor baut den Eintrag einer Live-Session.
func entryFor(row live, info rosterInfo, byWorktree map[string]*ticketRow,
	byTerminal, byName map[string]storedSession, now int64) (Entry, bool) {
	entry := Entry{Session: row.Terminal, Address: row.Address}
	var ticket *ticketRow
	if team, ok := info.orchestratorTeam(row.Name, row.Cwd); ok {
		entry.Team = team
		entry.Agent = "orchestrator"
		if row.Cwd == "" {
			row.Cwd = orchestratorDir(team)
		}
	} else {
		ticket = byWorktreeFor(byWorktree, row.Cwd)
		stored := newerStored(byTerminal[row.Address], byName[row.Name])
		if ticket == nil && stored.Ticket != "" {
			ticket = ticketByID(byWorktree, stored.Ticket)
		}
		if ticket == nil {
			return Entry{}, false
		}
		// Nur echte Agentenprogramme; eine Shell im selben Worktree ist
		// keine Ticket-Session.
		if programWord(row.Agent) == "" {
			return Entry{}, false
		}
		entry.Ticket = &ticket.ID
		entry.Team = info.teamForTicket(ticket)
		entry.Agent = stored.Agent
		if entry.Agent == "" {
			entry.Agent = agentFromName(row.Terminal, entry.Team)
		}
		if entry.Agent == "" {
			entry.Agent = ticket.Assignee
		}
		if row.Cwd == "" {
			row.Cwd = ticket.Worktree
		}
	}

	program, sessionPath := chooseTranscript(row.Agent, row.Cwd)
	entry.Program = program
	if sessionPath != "" {
		switch program {
		case "omp":
			entry.Subagents = readOmpTree(sessionPath, now)
		case "claude":
			entry.Subagents = readClaudeTree(sessionPath, now)
		}
	}
	return entry, true
}

// agentFromName liest den Agenten aus einem heddle-Terminalnamen.
func agentFromName(name, team string) string {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return ""
	}
	for _, prefix := range []string{"heddle-", "fab-"} {
		rest := strings.TrimPrefix(clean, prefix)
		if rest == clean {
			continue
		}
		if team != "" {
			rest = strings.TrimPrefix(rest, team+"-")
		}
		if position := strings.Index(rest, "-t-"); position > 0 {
			return rest[:position]
		}
		parts := strings.Split(rest, "-")
		if len(parts) >= 3 && parts[len(parts)-2] == "t" {
			return parts[len(parts)-3]
		}
	}
	return ""
}

// newerStored nimmt die jüngere gespeicherte Session.
func newerStored(current, candidate storedSession) storedSession {
	if candidate.StartedAt >= current.StartedAt {
		return candidate
	}
	return current
}

// sortEntries ordnet nach Ticket, dann Session; Orchestratoren zuletzt.
func sortEntries(entries []Entry) {
	sort.SliceStable(entries, func(left, right int) bool {
		a, b := entries[left], entries[right]
		if (a.Ticket == nil) != (b.Ticket == nil) {
			return b.Ticket == nil
		}
		if a.Ticket != nil && *a.Ticket != *b.Ticket {
			return *a.Ticket < *b.Ticket
		}
		return a.Session < b.Session
	})
}

// ------------------------------------------------------------------ Ablage

type ticketRow struct {
	ID       string
	Worktree string
	Repo     string
	Assignee string
}

// ticketRows liefert die Ticket-Zuordnung aller Tickets.
func ticketRows(db *store.DB) ([]ticketRow, error) {
	rows, err := db.SQL.Query(`SELECT id, COALESCE(worktree,''), COALESCE(repo,''),
		COALESCE(assignee,'') FROM tickets ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ticketRow
	for rows.Next() {
		var row ticketRow
		if err := rows.Scan(&row.ID, &row.Worktree, &row.Repo, &row.Assignee); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

type storedSession struct {
	Ticket    string
	Agent     string
	Terminal  string
	Name      string
	StartedAt int64
}

// storedSessions liest die gespeicherten Sessions aller Tickets.
func storedSessions(db *store.DB) ([]storedSession, error) {
	rows, err := db.SQL.Query(`SELECT s.ticket, s.data FROM sessions s
		JOIN tickets t ON t.id = s.ticket ORDER BY t.number, s.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedSession
	for rows.Next() {
		var ticket, data string
		if err := rows.Scan(&ticket, &data); err != nil {
			return nil, err
		}
		parsed, err := jsonv.Parse([]byte(data))
		if err != nil {
			continue
		}
		object, ok := parsed.(*jsonv.Object)
		if !ok {
			continue
		}
		out = append(out, storedSession{
			Ticket:    ticket,
			Agent:     textOf(object, "agent"),
			Terminal:  textOf(object, "terminal"),
			Name:      textOf(object, "name"),
			StartedAt: intOf(object, "started_at"),
		})
	}
	return out, rows.Err()
}

// byWorktreeFor findet das Ticket zu einem Arbeitsordner.
func byWorktreeFor(byWorktree map[string]*ticketRow, cwd string) *ticketRow {
	for _, path := range pathForms(cwd) {
		if ticket, ok := byWorktree[path]; ok {
			return ticket
		}
	}
	return nil
}

// ticketByID findet ein Ticket im Index über seine ID.
func ticketByID(byWorktree map[string]*ticketRow, id string) *ticketRow {
	for _, ticket := range byWorktree {
		if ticket.ID == id {
			return ticket
		}
	}
	return nil
}

// pathForms liefert einen Pfad roh und aufgelöst.
func pathForms(path string) []string {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return nil
	}
	out := []string{clean}
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		real = filepath.Clean(real)
		if real != clean {
			out = append(out, real)
		}
	}
	return out
}

// ------------------------------------------------------------------ Roster

type rosterInfo struct {
	repoTeam     map[string]string
	teams        map[string]bool
	orchestrator map[string]string
}

// rosterInfoFor liest Team- und Orchestratorzuordnung; fehlt der Roster,
// bleibt die Zuordnung leer.
func rosterInfoFor(db *store.DB) rosterInfo {
	info := rosterInfo{
		repoTeam:     map[string]string{},
		teams:        map[string]bool{},
		orchestrator: map[string]string{},
	}
	data, err := roster.Load(db)
	if err != nil {
		return info
	}
	rows, err := data.TeamRows()
	if err != nil {
		return info
	}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name := valueText(row.Obj.GetOr("name"))
		if name == "" {
			continue
		}
		info.teams[name] = true
		for _, repo := range valueStringList(row.Obj.GetOr("repos")) {
			for _, path := range pathForms(repo) {
				info.repoTeam[path] = name
			}
		}
		for _, alias := range append([]string{name}, data.TeamAliases(name)...) {
			info.orchestrator[roster.OrchestratorName(alias)] = name
		}
	}
	info.orchestrator[roster.LegacyOrchestrator] = ""
	return info
}

// teamForRepo liefert das Team eines Repos.
func (info rosterInfo) teamForRepo(repo string) string {
	for _, path := range pathForms(repo) {
		if team, ok := info.repoTeam[path]; ok {
			return team
		}
	}
	return ""
}

// teamForTicket findet das Team eines Tickets; neben dem Repo-Pfad zählen
// der Repo-Name und der Repo-Ordner im Worktree (ältere Tickets zeigen noch
// auf umgezogene Repos).
func (info rosterInfo) teamForTicket(ticket *ticketRow) string {
	if team := info.teamForRepo(ticket.Repo); team != "" {
		return team
	}
	if team := filepath.Base(filepath.Clean(ticket.Repo)); info.teams[team] {
		return team
	}
	if team := worktreeRepo(ticket.Worktree); info.teams[team] {
		return team
	}
	return ""
}

// worktreeRepo liest den Repo-Ordner aus ~/.herdr/worktrees/<repo>/<branch>.
func worktreeRepo(path string) string {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for position := 0; position+1 < len(parts); position++ {
		if parts[position] == "worktrees" {
			return parts[position+1]
		}
	}
	return ""
}

// orchestratorTeam erkennt einen Team-Orchestrator an Name oder Arbeitsordner.
func (info rosterInfo) orchestratorTeam(name, cwd string) (string, bool) {
	if name != "" {
		if team, ok := info.orchestrator[name]; ok {
			return team, true
		}
	}
	base, err := orchestratorBase()
	if err != nil {
		return "", false
	}
	for _, path := range pathForms(cwd) {
		relative, err := filepath.Rel(base, path)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
			continue
		}
		if relative == "." {
			return "", true
		}
		team := strings.Split(relative, string(os.PathSeparator))[0]
		if info.teams[team] || team != "" {
			return team, true
		}
	}
	return "", false
}

// orchestratorBase liefert den Ordner der Team-Orchestratoren.
func orchestratorBase() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".herdr", "fabric-orchestrator"), nil
}

// orchestratorDir liefert den Arbeitsordner eines Teams.
func orchestratorDir(team string) string {
	base, err := orchestratorBase()
	if err != nil {
		return ""
	}
	if team == "" {
		return base
	}
	return filepath.Join(base, team)
}

// ------------------------------------------------------------------ Protokoll

// chooseTranscript wählt Programm und Hauptprotokoll einer Session.
func chooseTranscript(agent, cwd string) (string, string) {
	if cwd == "" {
		return programWord(agent), ""
	}
	candidates := []string{}
	if program := programWord(agent); program != "" {
		candidates = append(candidates, program)
	}
	for _, program := range []string{"omp", "claude"} {
		if !containsString(candidates, program) {
			candidates = append(candidates, program)
		}
	}
	for _, program := range candidates {
		if path := newestTranscript(program, cwd); path != "" {
			return program, path
		}
	}
	return programWord(agent), ""
}

// programWord normiert das Programm eines hc-Terminals.
func programWord(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "omp":
		return "omp"
	case "claude", "claude-code":
		return "claude"
	}
	return ""
}

// newestTranscript liefert das jüngste Hauptprotokoll im Projektordner.
func newestTranscript(program, cwd string) string {
	directory := transcriptDir(program, cwd)
	if directory == "" {
		return ""
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return ""
	}
	best := ""
	var bestTime int64
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		stamp := info.ModTime().UnixMilli()
		if stamp > bestTime || best == "" {
			best = filepath.Join(directory, name)
			bestTime = stamp
		}
	}
	return best
}

// transcriptDir liefert den Projektordner einer Session.
func transcriptDir(program, cwd string) string {
	switch program {
	case "omp":
		return filepath.Join(index.OmpSessionsRoot(), index.OmpSessionKey(cwd))
	case "claude":
		return filepath.Join(index.ClaudeProjectsRoot(), index.ClaudeProjectKey(cwd))
	}
	return ""
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ Helfer

// valueText liest den skalaren Text eines Werts.
func valueText(value jsonv.Value) string {
	text, err := value.ScalarText()
	if err != nil {
		return ""
	}
	return text
}

// valueStringList liest eine Liste skalarer Werte.
func valueStringList(value jsonv.Value) []string {
	items := value.ItemsOrNil()
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := valueText(item); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// textOf liest ein Textfeld; andere Typen ergeben "".
func textOf(object *jsonv.Object, key string) string {
	value, ok := object.Get(key)
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

// intOf liest eine Zahl als Millisekunden.
func intOf(object *jsonv.Object, key string) int64 {
	value, ok := object.Get(key)
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case int64:
		return typed
	case float64:
		return int64(typed)
	}
	return 0
}

// objectOf liest ein verschachteltes Objekt.
func objectOf(object *jsonv.Object, key string) *jsonv.Object {
	value, ok := object.Get(key)
	if !ok {
		return nil
	}
	nested, ok := value.(*jsonv.Object)
	if !ok {
		return nil
	}
	return nested
}
