// Package evidence wertet die Abnahmekriterien eines Tickets aus: Welche
// Kriterien hat der Mensch festgelegt, welcher Prüflauf belegt sie, gilt der
// Beleg für den aktuellen HEAD? Die Kriterien liegen im Ticket (`criteria`),
// die Belege sind die bestehenden Pipeline-Läufe (`pipeline_runs`,
// `pipeline_steps`) und manuelle Bestätigungen. Der Zustand eines Kriteriums
// wird nie gespeichert, sondern bei jedem Lesen abgeleitet.
package evidence

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Schema ist die Kennung des Evidence-Formats in `show --json`.
const Schema = "heddle.evidence/1"

// Zustände eines Kriteriums.
const (
	Open   = "open"
	Met    = "met"
	Missed = "missed"
	Stale  = "stale"
)

// EditableStatuses sind die Status, in denen Kriterien ohne --unlock
// geändert werden dürfen. Ab `doing` sind sie eingefroren.
var EditableStatuses = []string{"draft", "todo"}

// Confirmation ist die manuelle Bestätigung eines Kriteriums.
type Confirmation struct {
	By   string
	Head string
	At   int64
	Note string
	Rev  int64
}

// Criterion ist ein Abnahmekriterium, wie es im Ticket steht.
type Criterion struct {
	ID        string
	Text      string
	Step      string // Name des Pipeline-Schritts; leer bei manuellen Kriterien
	Command   string // Kommando des Schritts beim Festlegen (Schnappschuss)
	Manual    bool
	Rev       int64
	By        string
	At        int64
	Confirmed *Confirmation
}

// Criteria liest die Kriterien eines Tickets in ihrer Reihenfolge.
func Criteria(ticket *jsonv.Object) []Criterion {
	raw, _ := ticket.Get("criteria")
	items, _ := raw.(jsonv.Array)
	out := make([]Criterion, 0, len(items))
	for _, item := range items {
		object, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		criterion := Criterion{
			ID:      text(object, "id"),
			Text:    text(object, "text"),
			Step:    text(object, "step"),
			Command: text(object, "command"),
			Manual:  flag(object, "manual"),
			Rev:     number(object, "rev"),
			By:      text(object, "by"),
			At:      number(object, "at"),
		}
		if criterion.ID == "" {
			continue
		}
		if confirmed, ok := field(object, "confirmed").(*jsonv.Object); ok {
			criterion.Confirmed = &Confirmation{
				By:   text(confirmed, "by"),
				Head: text(confirmed, "head"),
				At:   number(confirmed, "at"),
				Note: text(confirmed, "note"),
				Rev:  number(confirmed, "rev"),
			}
		}
		out = append(out, criterion)
	}
	return out
}

// SetCriteria schreibt die Kriterien zurück ins Ticket.
func SetCriteria(ticket *jsonv.Object, criteria []Criterion) {
	items := make(jsonv.Array, 0, len(criteria))
	for _, criterion := range criteria {
		items = append(items, criterion.Object())
	}
	ticket.Set("criteria", items)
}

// Object ist die Ablageform eines Kriteriums.
func (c Criterion) Object() *jsonv.Object {
	object := jsonv.New().
		Set("id", c.ID).
		Set("text", c.Text).
		Set("step", nullable(c.Step)).
		Set("command", nullable(c.Command)).
		Set("manual", c.Manual).
		Set("rev", c.Rev).
		Set("by", c.By).
		Set("at", c.At)
	if c.Confirmed != nil {
		object.Set("confirmed", jsonv.New().
			Set("by", c.Confirmed.By).
			Set("head", c.Confirmed.Head).
			Set("at", c.Confirmed.At).
			Set("note", c.Confirmed.Note).
			Set("rev", c.Confirmed.Rev))
	}
	return object
}

// NextID liefert die nächste freie Kennung `AC-n`.
func NextID(criteria []Criterion) string {
	highest := 0
	for _, criterion := range criteria {
		if number, ok := strings.CutPrefix(criterion.ID, "AC-"); ok {
			if value, err := strconv.Atoi(number); err == nil && value > highest {
				highest = value
			}
		}
	}
	return fmt.Sprintf("AC-%d", highest+1)
}

// NormalizeCriterionID macht aus `ac-2`, `AC-2` oder `2` die Kennung `AC-2`.
func NormalizeCriterionID(raw string) (string, bool) {
	text := strings.ToUpper(strings.TrimSpace(raw))
	text = strings.TrimPrefix(text, "AC-")
	value, err := strconv.Atoi(text)
	if err != nil || value < 1 {
		return "", false
	}
	return fmt.Sprintf("AC-%d", value), true
}

// Find liefert die Position eines Kriteriums oder -1.
func Find(criteria []Criterion, id string) int {
	for index, criterion := range criteria {
		if criterion.ID == id {
			return index
		}
	}
	return -1
}

// Editable meldet, ob Kriterien im Status ohne --unlock änderbar sind.
func Editable(status string) bool {
	for _, name := range EditableStatuses {
		if name == status {
			return true
		}
	}
	return false
}

// Run ist ein abgeschlossener Pipeline-Lauf mit seinen Schritten.
type Run struct {
	ID        int64
	Head      string
	State     string
	StartedAt int64
	Steps     []store.Step
}

// Input ist alles, was die Auswertung braucht. Die Aufrufer lesen HEAD,
// Arbeitsbaum und Läufe; die Auswertung selbst ist rein.
type Input struct {
	Criteria []Criterion
	Head     string
	Dirty    bool
	// NoWorktree heißt: Das Ticket hat (noch) keinen Worktree.
	NoWorktree bool
	// Runs sind die abgeschlossenen `verify`-Läufe des Tickets, älteste zuerst.
	Runs []Run
}

// Result ist der ausgewertete Zustand eines Kriteriums.
type Result struct {
	Criterion  Criterion
	State      string
	Reason     string
	RunID      int64
	RunHead    string
	StepState  string
	ExitCode   *int64
	DurationMS *int64
}

// Block ist ein Grund, warum die Abnahme blockiert ist.
type Block struct {
	Reason    string // criterion | tree_dirty | head_unknown
	Criterion string
	State     string
	Text      string
}

// Card ist die ausgewertete Entscheidungskarte eines Tickets.
type Card struct {
	Head       string
	Dirty      bool
	NoWorktree bool
	// Closed heißt: Das Ticket ist done oder dropped; es blockiert nichts
	// mehr, und die Karte entfällt in `show`.
	Closed  bool
	Results []Result
}

// Evaluate wertet alle Kriterien aus.
func Evaluate(in Input) Card {
	card := Card{Head: in.Head, Dirty: in.Dirty, NoWorktree: in.NoWorktree}
	runs := append([]Run(nil), in.Runs...)
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].ID < runs[j].ID })
	for _, criterion := range in.Criteria {
		card.Results = append(card.Results, evaluate(criterion, in, runs))
	}
	return card
}

func evaluate(criterion Criterion, in Input, runs []Run) Result {
	result := Result{Criterion: criterion, State: Open}
	if criterion.Manual {
		confirmed := criterion.Confirmed
		switch {
		case confirmed == nil:
			result.Reason = "nicht bestätigt"
		case confirmed.Rev != criterion.Rev:
			result.Reason = "Bestätigung gilt für eine frühere Fassung"
		case in.Head == "" || confirmed.Head != in.Head:
			result.State = Stale
			result.RunHead = confirmed.Head
			result.Reason = "bestätigt auf anderem HEAD"
		case in.Dirty:
			result.State = Stale
			result.RunHead = confirmed.Head
			result.Reason = "Worktree hat uncommittete Änderungen"
		default:
			result.State = Met
			result.RunHead = confirmed.Head
			result.Reason = "bestätigt: " + confirmed.By
		}
		return result
	}
	// Der jüngste Lauf nach dem Festlegen der aktuellen Fassung zählt.
	var latest *Run
	for index := len(runs) - 1; index >= 0; index-- {
		if runs[index].StartedAt >= criterion.At {
			latest = &runs[index]
			break
		}
	}
	if latest == nil {
		result.Reason = "noch kein Prüflauf"
		return result
	}
	result.RunID = latest.ID
	result.RunHead = latest.Head
	var step *store.Step
	for index := range latest.Steps {
		if latest.Steps[index].Name.String == criterion.Step {
			step = &latest.Steps[index]
			break
		}
	}
	if step == nil {
		result.State = Missed
		result.Reason = fmt.Sprintf("Schritt %s fehlt im Lauf", criterion.Step)
		return result
	}
	result.StepState = step.State.String
	if step.ExitCode.Valid {
		value := step.ExitCode.Int64
		result.ExitCode = &value
	}
	if step.DurationMS.Valid {
		value := step.DurationMS.Int64
		result.DurationMS = &value
	}
	switch {
	case step.Command.String != criterion.Command:
		result.State = Missed
		result.Reason = "Prüfkommando weicht vom festgelegten ab"
	case step.State.String == "skipped":
		result.State = Open
		result.Reason = "Schritt übersprungen"
	case step.State.String != "pass":
		result.State = Missed
		result.Reason = "Schritt rot"
	case in.Head == "" || latest.Head != in.Head:
		result.State = Stale
		result.Reason = "Lauf auf anderem HEAD"
	case in.Dirty:
		result.State = Stale
		result.Reason = "Worktree hat uncommittete Änderungen"
	default:
		result.State = Met
		result.Reason = "Schritt grün"
	}
	return result
}

// Blocks liefert die Gründe gegen eine Abnahme. Mit `stepsOnly` zählen nur
// Kriterien mit Pipeline-Schritt (für die Übergabe an den Menschen, der die
// manuellen Kriterien erst danach bestätigt).
func (card Card) Blocks(stepsOnly bool) []Block {
	if len(card.Results) == 0 || card.Closed {
		return nil
	}
	blocks := []Block{}
	switch {
	case card.NoWorktree:
		blocks = append(blocks, Block{Reason: "no_worktree", Text: "noch kein Worktree"})
	case card.Head == "":
		blocks = append(blocks, Block{Reason: "head_unknown", Text: "HEAD des Worktrees ist nicht lesbar"})
	}
	if card.Dirty {
		blocks = append(blocks, Block{Reason: "tree_dirty", Text: "Worktree hat uncommittete Änderungen"})
	}
	for _, result := range card.Results {
		if stepsOnly && result.Criterion.Manual {
			continue
		}
		if result.State == Met {
			continue
		}
		blocks = append(blocks, Block{
			Reason:    "criterion",
			Criterion: result.Criterion.ID,
			State:     result.State,
			Text:      fmt.Sprintf("%s %s (%s)", result.Criterion.ID, StateLabel(result.State), result.Reason),
		})
	}
	return blocks
}

// Summary fasst Blockaden in einem Satz zusammen.
func Summary(blocks []Block) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Reason == "criterion" {
			parts = append(parts, block.Criterion+" "+StateLabel(block.State))
			continue
		}
		parts = append(parts, block.Text)
	}
	return strings.Join(parts, ", ")
}

// StateLabel ist die deutsche Bezeichnung eines Zustands.
func StateLabel(state string) string {
	switch state {
	case Met:
		return "erfüllt"
	case Missed:
		return "verfehlt"
	case Stale:
		return "veraltet"
	default:
		return "offen"
	}
}

func stateMark(state string) string {
	switch state {
	case Met:
		return "✓"
	case Stale:
		return "~"
	default:
		return "✗"
	}
}

// JSON ist die maschinenlesbare Karte für `show --json`.
func (card Card) JSON(ticketID, status string) *jsonv.Object {
	criteria := jsonv.Array{}
	for _, result := range card.Results {
		item := jsonv.New().
			Set("id", result.Criterion.ID).
			Set("text", result.Criterion.Text).
			Set("kind", kind(result.Criterion)).
			Set("step", nullable(result.Criterion.Step)).
			Set("command", nullable(result.Criterion.Command)).
			Set("rev", result.Criterion.Rev).
			Set("state", result.State).
			Set("reason", result.Reason)
		evidence := jsonv.New()
		if result.Criterion.Manual {
			if confirmed := result.Criterion.Confirmed; confirmed != nil {
				evidence.Set("confirmed_by", confirmed.By).
					Set("head", confirmed.Head).
					Set("at", confirmed.At).
					Set("note", confirmed.Note)
			}
		} else if result.RunID != 0 {
			evidence.Set("run", result.RunID).
				Set("head", result.RunHead).
				Set("step_state", nullable(result.StepState)).
				Set("exit", intOrNil(result.ExitCode)).
				Set("duration_ms", intOrNil(result.DurationMS))
		}
		if evidence.Len() == 0 {
			item.Set("evidence", nil)
		} else {
			item.Set("evidence", evidence)
		}
		criteria = append(criteria, item)
	}
	blocked := jsonv.Array{}
	blocks := card.Blocks(false)
	for _, block := range blocks {
		entry := jsonv.New().Set("reason", block.Reason)
		if block.Criterion != "" {
			entry.Set("criterion", block.Criterion).Set("state", block.State)
		}
		entry.Set("text", block.Text)
		blocked = append(blocked, entry)
	}
	return jsonv.New().
		Set("schema", Schema).
		Set("ticket", ticketID).
		Set("status", status).
		Set("head", nullable(card.Head)).
		Set("tree_dirty", card.Dirty).
		Set("closed", card.Closed).
		Set("acceptable", len(blocks) == 0).
		Set("blocked_by", blocked).
		Set("criteria", criteria)
}

// Text ist die menschliche Karte für `show`. Keine Zeile ist breiter als
// 100 Zeichen; Farben braucht sie nicht.
func (card Card) Text() string {
	if len(card.Results) == 0 || card.Closed {
		return ""
	}
	var out strings.Builder
	tree := "sauber"
	if card.Dirty {
		tree = "uncommittete Änderungen"
	}
	header := fmt.Sprintf("Abnahme · HEAD %s · %s", shortHead(card.Head), tree)
	if card.NoWorktree {
		header = "Abnahme · noch kein Worktree"
	}
	out.WriteString(header + "\n")
	out.WriteString(strings.Repeat("─", 72) + "\n")
	for _, result := range card.Results {
		title := result.Criterion.Text
		if result.Criterion.Manual {
			title += " (manuell)"
		}
		if result.Criterion.Rev > 1 {
			title += fmt.Sprintf(" (geändert, rev %d)", result.Criterion.Rev)
		}
		line := fmt.Sprintf("%-5s %s  %s %-8s  %s",
			result.Criterion.ID, pad(clip(title, 38), 38),
			stateMark(result.State), StateLabel(result.State), proof(result))
		out.WriteString(clip(strings.TrimRight(line, " "), 100) + "\n")
	}
	out.WriteString(strings.Repeat("─", 72) + "\n")
	if blocks := card.Blocks(false); len(blocks) > 0 {
		out.WriteString(clip("Abnahme blockiert: "+Summary(blocks)+".", 100) + "\n")
	} else {
		out.WriteString("Abnahme möglich: alle Kriterien belegt.\n")
	}
	return out.String()
}

func proof(result Result) string {
	if result.Criterion.Manual {
		if confirmed := result.Criterion.Confirmed; confirmed != nil && result.State != Open {
			text := "bestätigt: " + confirmed.By
			if result.State == Stale {
				text += " @ " + shortHead(confirmed.Head)
			}
			return text
		}
		return "—"
	}
	if result.RunID == 0 {
		return "—"
	}
	text := fmt.Sprintf("Lauf #%d", result.RunID)
	if result.ExitCode != nil {
		text += fmt.Sprintf(" · exit %d", *result.ExitCode)
	}
	if result.State == Stale {
		text += " @ " + shortHead(result.RunHead)
	}
	if result.State == Missed || result.State == Open {
		text += " · " + shortReason(result.Reason)
	}
	return text
}

// shortReason kürzt die Begründung für die Karte; `--json` behält den
// vollen Text.
func shortReason(reason string) string {
	switch {
	case reason == "Prüfkommando weicht vom festgelegten ab":
		return "Kommando geändert"
	case strings.HasPrefix(reason, "Schritt ") && strings.HasSuffix(reason, " fehlt im Lauf"):
		return "fehlt im Lauf"
	case reason == "Schritt übersprungen":
		return "übersprungen"
	}
	return reason
}

func kind(criterion Criterion) string {
	if criterion.Manual {
		return "manual"
	}
	return "step"
}

func shortHead(head string) string {
	if head == "" {
		return "—"
	}
	if len(head) > 7 {
		return head[:7]
	}
	return head
}

// clip kürzt auf width Zeichen (Runen) mit Auslassungszeichen.
func clip(text string, width int) string {
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	return string(runes[:width-1]) + "…"
}

func pad(text string, width int) string {
	count := len([]rune(text))
	if count >= width {
		return text
	}
	return text + strings.Repeat(" ", width-count)
}

func field(object *jsonv.Object, key string) any {
	value, _ := object.Get(key)
	return value
}

func text(object *jsonv.Object, key string) string {
	value, _ := field(object, key).(string)
	return value
}

func flag(object *jsonv.Object, key string) bool {
	value, _ := field(object, key).(bool)
	return value
}

func number(object *jsonv.Object, key string) int64 {
	switch value := field(object, key).(type) {
	case int64:
		return value
	case int:
		return int64(value)
	case float64:
		return int64(value)
	case jsonv.RawNumber:
		parsed, _ := strconv.ParseInt(string(value), 10, 64)
		return parsed
	}
	return 0
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func intOrNil(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}
