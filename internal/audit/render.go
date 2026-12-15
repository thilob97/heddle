package audit

import (
	"fmt"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/evidence"
)

// Markdown ist der Export als lesbarer Bericht.
func (r Report) Markdown() string {
	return strings.Join(r.lines(true), "\n") + "\n"
}

// Text ist der Bericht ohne Markdown-Auszeichnung (Grundlage für PDF).
func (r Report) Text() []string {
	return r.lines(false)
}

func (r Report) lines(md bool) []string {
	h := func(level int, text string) string {
		if md {
			return strings.Repeat("#", level) + " " + text
		}
		return text
	}
	code := func(text string) string {
		if md {
			return "`" + text + "`"
		}
		return text
	}
	var out []string
	add := func(lines ...string) { out = append(out, lines...) }
	add(h(1, "Audit-Bericht heddle"), "")
	add(fmt.Sprintf("Erstellt: %s · %s", stamp(r.Options.GeneratedAt), r.Options.Generator))
	if r.Options.Since > 0 {
		add(fmt.Sprintf("Zeitraum: Tickets mit Aktivität ab %s", stamp(r.Options.Since)))
	}
	add(fmt.Sprintf("Ledger: %d Ereignisse, letztes #%d, Kettenkopf %s", r.Total, r.LastID, code(r.Head)), "")
	add(h(2, "Übersicht"), "")
	add(fmt.Sprintf("- Tickets im Bericht: %d", len(r.Tickets)))
	add(fmt.Sprintf("- abgenommen: %d, davon mit Abnahmekriterien und ohne Erzwingen: %d", r.Accepted, r.Evidenced))
	add(fmt.Sprintf("- erzwungene Abnahmen: %d", r.Forced), "")
	for _, ticket := range r.Tickets {
		add(h(2, fmt.Sprintf("%s · %s", ticket.ID, ticket.Title)), "")
		add(fmt.Sprintf("Status: %s", ticket.Status), "")
		if len(ticket.Criteria) == 0 {
			add("Keine Abnahmekriterien hinterlegt.", "")
		} else {
			add(h(3, "Abnahmekriterien"), "")
			states := map[string]evidence.Result{}
			if !ticket.Card.Closed {
				for _, result := range ticket.Card.Results {
					states[result.Criterion.ID] = result
				}
			}
			for _, criterion := range ticket.Criteria {
				how := "manuell"
				if !criterion.Manual {
					how = "Schritt " + code(criterion.Step)
				}
				line := fmt.Sprintf("- %s %s (%s, Fassung %d, von %s)", criterion.ID, criterion.Text, how, criterion.Rev, criterion.By)
				if result, ok := states[criterion.ID]; ok {
					line += " – " + evidence.StateLabel(result.State)
				}
				add(line)
				if c := criterion.Confirmed; c != nil {
					add(fmt.Sprintf("  bestätigt von %s am %s auf %s: %s", c.By, stamp(c.At), code(short(c.Head)), c.Note))
				}
			}
			add("")
		}
		for _, event := range ticket.Events {
			if event.Kind.String != "accept_forced" {
				continue
			}
			add(fmt.Sprintf("Erzwungene Abnahme (#%d, %s, %s): %s – Grund: %s",
				event.ID, stamp(event.At.Int64), event.Actor.String, event.Text.String, event.Reason.String), "")
		}
		add(h(3, "Verlauf"), "")
		for _, event := range ticket.Events {
			text := oneLine(event.Text.String, 110)
			line := fmt.Sprintf("- #%d %s %s %s", event.ID, stamp(event.At.Int64), event.Kind.String, event.Actor.String)
			if text != "" {
				line += ": " + text
			}
			add(line + " " + code(short(event.Hash)))
		}
		add("")
	}
	add(h(2, "Prüfung"), "")
	add("Jedes Ereignis trägt das Kettenglied sha256(Vorgänger + \"\\n\" + kanonische Form).")
	add(fmt.Sprintf("Prüfen gegen die Ablage: %s", code("heddle audit verify DATEI.json")))
	add(fmt.Sprintf("Prüfen ohne Ablage: %s", code("heddle-evidence validate DATEI.json")))
	return out
}

func stamp(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04 UTC")
}

func short(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

func oneLine(text string, width int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > width {
		return string(runes[:width-1]) + "…"
	}
	return text
}
