package evidence

import (
	"fmt"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/jsonv"
)

// Meta sind die Angaben, die ein exportiertes Belegdokument über die Karte
// aus `show --json` hinaus trägt.
type Meta struct {
	Ticket      string
	Status      string
	Title       string
	Branch      string
	Base        string
	Generator   string
	GeneratedAt int64
}

// Document ist das eigenständige Belegdokument (`heddle.evidence/1`), wie es
// `evidence export` schreibt und der GitHub-Check von heddle-evidence liest.
// Es ist die Karte aus `show --json` plus Titel, Branch, Basis und Herkunft;
// lokale Pfade enthält es nicht.
func Document(card Card, meta Meta) *jsonv.Object {
	doc := card.JSON(meta.Ticket, meta.Status)
	doc.Set("title", meta.Title).
		Set("branch", nullable(meta.Branch)).
		Set("base", nullable(meta.Base)).
		Set("generator", meta.Generator).
		Set("generated_at", meta.GeneratedAt)
	return doc
}

// Markdown ist das Belegdokument als Markdown, etwa für einen PR-Kommentar.
func Markdown(card Card, meta Meta) string {
	var b strings.Builder
	blocks := card.Blocks(false)
	verdict := "✅ abnehmbar"
	if len(blocks) > 0 {
		verdict = "⛔ blockiert"
	}
	fmt.Fprintf(&b, "### Abnahme %s · %s\n\n", meta.Ticket, verdict)
	if meta.Title != "" {
		fmt.Fprintf(&b, "**%s**\n\n", escapeCell(meta.Title))
	}
	head := "—"
	if card.Head != "" {
		head = "`" + shortHead(card.Head) + "`"
	}
	tree := "sauber"
	if card.Dirty {
		tree = "uncommittete Änderungen"
	}
	fmt.Fprintf(&b, "HEAD %s · %s", head, tree)
	if meta.GeneratedAt > 0 {
		fmt.Fprintf(&b, " · erstellt %s", time.UnixMilli(meta.GeneratedAt).UTC().Format("2006-01-02 15:04 UTC"))
	}
	b.WriteString("\n\n")
	if len(card.Results) == 0 {
		b.WriteString("Keine Abnahmekriterien hinterlegt.\n")
		return b.String()
	}
	b.WriteString("| | Kriterium | Zustand | Beleg |\n|---|---|---|---|\n")
	for _, result := range card.Results {
		label := escapeCell(result.Criterion.Text)
		if result.Criterion.Manual {
			label += " _(manuell)_"
		} else if result.Criterion.Step != "" {
			label += " · `" + escapeCell(result.Criterion.Step) + "`"
		}
		state := StateLabel(result.State)
		if result.Reason != "" && result.State != Met && (result.Criterion.Manual || result.RunID == 0) {
			state += " – " + escapeCell(shortReason(result.Reason))
		}
		fmt.Fprintf(&b, "| %s | **%s** %s | %s | %s |\n",
			stateMark(result.State), result.Criterion.ID, label, state, escapeCell(proof(result)))
	}
	if len(blocks) > 0 {
		fmt.Fprintf(&b, "\n%s\n", Summary(blocks))
	}
	return b.String()
}

func escapeCell(text string) string {
	text = strings.ReplaceAll(text, "|", "\\|")
	return strings.ReplaceAll(text, "\n", " ")
}
