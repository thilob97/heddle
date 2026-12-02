// Lesemodelle der Oberfläche: dieselben JSON-Werte, die auch die
// Herdr-Mods lesen (`read_models.index` und `read_models["ticket:<id>"]`).
// Die Typen sind bewusst flach und tolerant: unbekannte Felder bleiben
// unberührt, fehlende Werte werden zu ihren Nullwerten.
package tui

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// Index ist das Lesemodell `index`.
type Index struct {
	Version     int             `json:"version"`
	GeneratedAt int64           `json:"generated_at"`
	Paused      bool            `json:"paused"`
	Tick        json.RawMessage `json:"tick,omitempty"`
	Alarm       json.RawMessage `json:"alarm,omitempty"`
	Tickets     []TicketEntry   `json:"tickets"`
	Inbox       []InboxEntry    `json:"inbox"`
	Roster      []RosterAgent   `json:"roster"`
	Teams       []Team          `json:"teams"`
	Fabrics     []string        `json:"fabrics"`
	Events      json.RawMessage `json:"events,omitempty"`
}

// TicketEntry ist eine Zeile aus `index.tickets`.
type TicketEntry struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	Parent       string    `json:"parent"`
	Assignee     string    `json:"assignee"`
	Repo         string    `json:"repo"`
	Branch       string    `json:"branch"`
	UpdatedAt    int64     `json:"updated_at"`
	CommentCount int       `json:"comment_count"`
	Waiting      []string  `json:"waiting"`
	BlockedBy    []string  `json:"blocked_by"`
	Checks       string    `json:"checks"`
	Verdict      string    `json:"verdict"`
	Stall        *Stall    `json:"stall"`
	LastComment  *Comment  `json:"last_comment"`
	Sessions     []Session `json:"sessions"`
	Team         string    `json:"team"`
	Fabric       string    `json:"fabric"`
	MaxCost      *float64  `json:"max_cost"`
	Cost         *Cost     `json:"cost"`
	Waits        *Waits    `json:"waits"`
}

// InboxEntry ist ein Eintrag aus `index.inbox`.
type InboxEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Ticket   string `json:"ticket"`
	At       int64  `json:"at"`
	From     string `json:"from"`
	Text     string `json:"text"`
	Agent    string `json:"agent"`
	Reason   string `json:"reason"`
	Proposal string `json:"proposal"`
	Repo     string `json:"repo"`
	Run      string `json:"run"`
	Alarm    string `json:"alarm"`
	Since    int64  `json:"since"`
}

// Comment ist ein Kommentar im Ticketmodell und im Index.
type Comment struct {
	N        int      `json:"n"`
	At       int64    `json:"at"`
	Author   string   `json:"author"`
	Text     string   `json:"text"`
	Mentions []string `json:"mentions"`
}

// Session ist eine Agentensitzung eines Tickets.
type Session struct {
	Agent     string  `json:"agent"`
	Name      string  `json:"name"`
	Terminal  string  `json:"terminal"`
	Status    string  `json:"status"`
	StartedAt int64   `json:"started_at"`
	Cost      float64 `json:"cost"`
	Source    string  `json:"source"`
}

// Stall beschreibt erkannten Stillstand.
type Stall struct {
	Rule      string `json:"rule"`
	Since     int64  `json:"since"`
	Attempts  int    `json:"attempts"`
	Attention bool   `json:"attention"`
	Reason    string `json:"reason"`
}

// Cost ist die Kostenzusammenfassung eines Tickets.
type Cost struct {
	Currency string             `json:"currency"`
	Total    float64            `json:"total"`
	Today    float64            `json:"today"`
	Agents   map[string]float64 `json:"agents"`
}

// Waits sind die Liegezeiten je Stufe.
type Waits struct {
	TotalMS int64       `json:"total_ms"`
	Stages  []WaitStage `json:"stages"`
}

// WaitStage ist eine Stufe der Liegezeiten.
type WaitStage struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	MS    int64  `json:"ms"`
	Open  bool   `json:"open"`
}

// RosterAgent ist eine Zeile aus `index.roster`.
type RosterAgent struct {
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	Color   string   `json:"color"`
	Program string   `json:"program"`
	Model   string   `json:"model"`
	Teams   []string `json:"teams"`
}

// Team ist eine Zeile aus `index.teams`.
type Team struct {
	Name         string          `json:"name"`
	Fabric       string          `json:"fabric"`
	Repos        []string        `json:"repos"`
	Reviewer     string          `json:"reviewer"`
	MaxSessions  json.RawMessage `json:"max_sessions,omitempty"`
	Orchestrator json.RawMessage `json:"orchestrator,omitempty"`
}

// TicketDetail ist das Lesemodell `ticket:<id>`.
type TicketDetail struct {
	ID                string       `json:"id"`
	Title             string       `json:"title"`
	Status            string       `json:"status"`
	Body              string       `json:"body"`
	Parent            string       `json:"parent"`
	Repo              string       `json:"repo"`
	Base              string       `json:"base"`
	Branch            string       `json:"branch"`
	Worktree          string       `json:"worktree"`
	Assignee          string       `json:"assignee"`
	BlockedBy         []string     `json:"blocked_by"`
	Waiting           []string     `json:"waiting"`
	CreatedAt         int64        `json:"created_at"`
	UpdatedAt         int64        `json:"updated_at"`
	CreatedBy         string       `json:"created_by"`
	Comments          []Comment    `json:"comments"`
	Sessions          []Session    `json:"sessions"`
	Checks            *CheckRun    `json:"checks"`
	Verdict           *Verdict     `json:"verdict"`
	Issue             *int64       `json:"issue"`
	MaxCost           *float64     `json:"max_cost"`
	PR                *PullRequest `json:"pr"`
	Attachments       []Attachment `json:"attachments"`
	LessonProposals   []Proposal   `json:"lesson_proposals"`
	DecisionProposals []Proposal   `json:"decision_proposals"`
	Waits             *Waits       `json:"waits"`
	Stall             *Stall       `json:"stall"`
}

// CheckRun ist der letzte Prüflauf.
type CheckRun struct {
	State string `json:"state"`
	Head  string `json:"head"`
	Tail  string `json:"tail"`
	At    int64  `json:"at"`
	RunID int64  `json:"run_id"`
}

// Verdict ist das letzte Urteil.
type Verdict struct {
	State   string `json:"state"`
	By      string `json:"by"`
	Head    string `json:"head"`
	Summary string `json:"summary"`
	At      int64  `json:"at"`
}

// PullRequest ist der GitHub-Bezug eines Tickets.
type PullRequest struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

// Attachment ist ein Anhang.
type Attachment struct {
	Name string `json:"name"`
	Path string `json:"path"`
	At   int64  `json:"at"`
}

// Proposal ist eine offene Lehre oder Entscheidung.
type Proposal struct {
	ID     string `json:"id"`
	At     int64  `json:"at"`
	By     string `json:"by"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// StatusOrder ist die feste Reihenfolge der Statusspalten.
var StatusOrder = []string{"draft", "todo", "doing", "review", "done", "dropped"}

// StatusLabel liefert den deutschen Namen eines Status.
func StatusLabel(status string) string {
	switch status {
	case "draft":
		return "Entwurf"
	case "todo":
		return "Offen"
	case "doing":
		return "In Arbeit"
	case "review":
		return "Prüfung"
	case "done":
		return "Fertig"
	case "dropped":
		return "Verworfen"
	}
	return status
}

// InboxKindLabel liefert den Gruppentitel eines Inbox-Eintrags.
func InboxKindLabel(kind string) string {
	switch kind {
	case "review":
		return "Prüfung"
	case "question":
		return "Frage"
	case "attention":
		return "Hinweis"
	case "approval":
		return "Freigabe"
	case "lesson":
		return "Lehre"
	case "decision":
		return "Entscheidung"
	}
	return kind
}

// InboxKindOrder ist die Reihenfolge der Gruppen im Posteingang.
var InboxKindOrder = []string{"review", "question", "attention", "approval", "lesson", "decision"}

// SortTickets sortiert nach Ticketnummer, dann Kennung.
func SortTickets(tickets []TicketEntry) {
	sort.SliceStable(tickets, func(left, right int) bool {
		a, b := ticketNumber(tickets[left].ID), ticketNumber(tickets[right].ID)
		if a != b {
			return a < b
		}
		return tickets[left].ID < tickets[right].ID
	})
}

// SortInbox sortiert Einträge neueste zuerst.
func SortInbox(entries []InboxEntry) {
	sort.SliceStable(entries, func(left, right int) bool {
		return entries[left].At > entries[right].At
	})
}

// GroupInbox liefert die Einträge in Gruppenreihenfolge samt Gruppenstart.
func GroupInbox(entries []InboxEntry) ([]InboxEntry, []InboxGroup) {
	byKind := map[string][]InboxEntry{}
	for _, entry := range entries {
		byKind[entry.Kind] = append(byKind[entry.Kind], entry)
	}
	for kind := range byKind {
		SortInbox(byKind[kind])
	}
	out := make([]InboxEntry, 0, len(entries))
	groups := make([]InboxGroup, 0, len(InboxKindOrder))
	for _, kind := range InboxKindOrder {
		items := byKind[kind]
		if len(items) == 0 {
			continue
		}
		groups = append(groups, InboxGroup{Kind: kind, Start: len(out), Count: len(items)})
		out = append(out, items...)
	}
	return out, groups
}

// InboxGroup beschreibt eine Gruppe im Posteingang.
type InboxGroup struct {
	Kind  string
	Start int
	Count int
}

// ticketNumber liest die Zahl aus T-12; fremde Kennungen ergeben 0.
func ticketNumber(id string) int64 {
	text := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(id)), "T-")
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0
	}
	return number
}

// FilterValues sind die wählbaren Filterwerte eines Index.
type FilterValues struct {
	Fabrics   []string
	Teams     []string
	Repos     []string
	Assignees []string
}

// Values sammelt die Filterwerte aus allen Tickets.
func (index Index) Values() FilterValues {
	fabrics := map[string]bool{}
	teams := map[string]bool{}
	repos := map[string]bool{}
	assignees := map[string]bool{}
	for _, ticket := range index.Tickets {
		if value := strings.TrimSpace(ticket.Fabric); value != "" {
			fabrics[value] = true
		}
		if value := strings.TrimSpace(ticket.Team); value != "" {
			teams[value] = true
		}
		if value := strings.TrimSpace(ticket.Repo); value != "" {
			repos[value] = true
		}
		if value := strings.TrimSpace(ticket.Assignee); value != "" {
			assignees[value] = true
		}
	}
	return FilterValues{
		Fabrics:   sortedKeys(fabrics),
		Teams:     sortedKeys(teams),
		Repos:     sortedKeys(repos),
		Assignees: sortedKeys(assignees),
	}
}

func sortedKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
