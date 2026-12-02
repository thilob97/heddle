// Ruhige Farbwelt der Terminal-Oberfläche. Die sechs Agentenfarben
// entsprechen den Rollen c1…c6 aus dem Roster, damit Board und Agenten in
// allen Oberflächen gleich aussehen.
package tui

import (
	"hash/fnv"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme bündelt Farben und Grundstile. Enabled folgt NO_COLOR und TERM.
type Theme struct {
	Enabled bool

	Text    lipgloss.TerminalColor
	Muted   lipgloss.TerminalColor
	Accent  lipgloss.TerminalColor
	Border  lipgloss.TerminalColor
	Success lipgloss.TerminalColor
	Warning lipgloss.TerminalColor
	Danger  lipgloss.TerminalColor

	AgentColors []lipgloss.TerminalColor
}

// NewTheme baut die Farbwelt; enabled=false liefert reine Textstile.
func NewTheme(enabled bool) Theme {
	adaptive := func(light, dark string) lipgloss.TerminalColor {
		return lipgloss.AdaptiveColor{Light: light, Dark: dark}
	}
	return Theme{
		Enabled: enabled,
		Text:    adaptive("#24273A", "#CAD3F5"),
		Muted:   adaptive("#6E738D", "#939AB7"),
		Accent:  adaptive("#5B4FC4", "#B7BDF8"),
		Border:  adaptive("#A5ADCB", "#494D64"),
		Success: adaptive("#2E7D5B", "#A6DA95"),
		Warning: adaptive("#8A5A12", "#EED49F"),
		Danger:  adaptive("#B33A3A", "#ED8796"),
		AgentColors: []lipgloss.TerminalColor{
			adaptive("#6559C9", "#B7BDF8"), // c1 violett
			adaptive("#2E7D5B", "#A6DA95"), // c2 grün
			adaptive("#9A6414", "#EED49F"), // c3 bernstein
			adaptive("#2F6FA8", "#8AADF4"), // c4 blau
			adaptive("#9C4F86", "#F5BDE6"), // c5 magenta
			adaptive("#2F7C87", "#8BD5CA"), // c6 türkis
		},
	}
}

// ThemeFromEnv respektiert NO_COLOR und dumme Terminals.
func ThemeFromEnv() Theme {
	enabled := os.Getenv("NO_COLOR") == "" &&
		!strings.EqualFold(os.Getenv("TERM"), "dumb")
	return NewTheme(enabled)
}

// Style liefert einen Stil mit Vordergrundfarbe; ohne Farbe bleibt er neutral.
func (t Theme) Style(color lipgloss.TerminalColor) lipgloss.Style {
	style := lipgloss.NewStyle()
	if t.Enabled && color != nil {
		style = style.Foreground(color)
	}
	return style
}

// Base ist der normale Text.
func (t Theme) Base() lipgloss.Style { return t.Style(t.Text) }

// Dim ist gedämpfter Text.
func (t Theme) Dim() lipgloss.Style { return t.Style(t.Muted) }

// Strong ist betonter Text.
func (t Theme) Strong() lipgloss.Style { return t.Style(t.Text).Bold(true) }

// Accented ist die Akzentfarbe.
func (t Theme) Accented() lipgloss.Style { return t.Style(t.Accent) }

// Good, Warn und Bad färben Zustände.
func (t Theme) Good() lipgloss.Style { return t.Style(t.Success) }
func (t Theme) Warn() lipgloss.Style { return t.Style(t.Warning) }
func (t Theme) Bad() lipgloss.Style  { return t.Style(t.Danger) }

// StatusColor liefert die Farbe eines Ticketstatus.
func (t Theme) StatusColor(status string) lipgloss.TerminalColor {
	switch status {
	case "todo":
		return t.AgentColors[3]
	case "doing":
		return t.Warning
	case "review":
		return t.Accent
	case "done":
		return t.Success
	case "dropped":
		return t.Danger
	default:
		return t.Muted
	}
}

// StatusStyle färbt einen Status.
func (t Theme) StatusStyle(status string) lipgloss.Style {
	return t.Style(t.StatusColor(status))
}

// AgentColor liefert die Rolle c1…c6 eines Agenten. Der Roster entscheidet;
// unbekannte Namen bekommen eine stabile Farbe aus ihrem Namen.
func (t Theme) AgentColor(index *Index, name string) lipgloss.TerminalColor {
	name = strings.TrimSpace(name)
	if name == "" {
		return t.Muted
	}
	if name == "mensch" {
		return t.Accent
	}
	if index != nil {
		for _, agent := range index.Roster {
			if agent.Name != name {
				continue
			}
			if position := colorIndex(agent.Color); position >= 0 {
				return t.AgentColors[position]
			}
		}
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(name))
	return t.AgentColors[int(hash.Sum32())%len(t.AgentColors)]
}

// AgentStyle färbt einen Agentennamen.
func (t Theme) AgentStyle(index *Index, name string) lipgloss.Style {
	return t.Style(t.AgentColor(index, name)).Bold(true)
}

// colorIndex liest c1…c6.
func colorIndex(color string) int {
	color = strings.TrimSpace(strings.ToLower(color))
	if len(color) != 2 || color[0] != 'c' || color[1] < '1' || color[1] > '6' {
		return -1
	}
	return int(color[1] - '1')
}

// CheckColor färbt pass/fail/unbekannt.
func (t Theme) CheckColor(state string) lipgloss.TerminalColor {
	switch state {
	case "pass":
		return t.Success
	case "fail":
		return t.Danger
	default:
		return t.Muted
	}
}

// Tab rendert eine Ansicht in der Kopfzeile.
func (t Theme) Tab(label string, active bool) string {
	if !t.Enabled {
		if active {
			return "[" + label + "]"
		}
		return " " + label + " "
	}
	if active {
		return lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#181825")).
			Background(t.Accent).
			Padding(0, 1).
			Render(label)
	}
	return lipgloss.NewStyle().Foreground(t.Muted).Padding(0, 1).Render(label)
}
