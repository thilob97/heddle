// Kleine Texthelfer: Breite, Kürzen, Auffüllen, Zeitangaben und Zeilenrahmen.
package tui

import (
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

// textWidth zählt Anzeigezeichen, nicht Bytes.
func textWidth(text string) int { return runewidth.StringWidth(text) }

// oneLine ersetzt Zeilenumbrüche und Tabs durch Leerzeichen.
func oneLine(text string) string {
	replacer := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")
	return strings.Join(strings.Fields(replacer.Replace(text)), " ")
}

// truncate kürzt auf eine Anzeigebreite; ohne Platz bleibt "".
func truncate(text string, width int) string {
	text = oneLine(text)
	if width <= 0 {
		return ""
	}
	if textWidth(text) <= width {
		return text
	}
	return runewidth.Truncate(text, width, "…")
}

// pad füllt rechts mit Leerzeichen auf; zu breiter Text wird gekürzt.
func pad(text string, width int) string {
	text = truncate(text, width)
	if missing := width - textWidth(text); missing > 0 {
		return text + strings.Repeat(" ", missing)
	}
	return text
}

// padLeft füllt links auf.
func padLeft(text string, width int) string {
	text = truncate(text, width)
	if missing := width - textWidth(text); missing > 0 {
		return strings.Repeat(" ", missing) + text
	}
	return text
}

// gutter liefert den Auswahlbalken vor einer Zeile.
func gutter(selected bool) string {
	if selected {
		return "▸ "
	}
	return "  "
}

// wordWrap bricht Text an Leerzeichen; höchstens maxLines Zeilen.
func wordWrap(text string, width, maxLines int) []string {
	if width <= 0 {
		return nil
	}
	words := strings.Fields(oneLine(text))
	lines := make([]string, 0, maxLines)
	current := ""
	for _, word := range words {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if textWidth(candidate) <= width {
			current = candidate
			continue
		}
		if current != "" {
			lines = append(lines, current)
			if maxLines > 0 && len(lines) >= maxLines {
				return clipLastLine(lines, word, width, maxLines)
			}
		}
		current = truncate(word, width)
	}
	if current != "" {
		lines = append(lines, current)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return lines
}

func clipLastLine(lines []string, rest string, width, maxLines int) []string {
	if maxLines <= 0 || len(lines) < maxLines {
		return append(lines, truncate(rest, width))
	}
	last := lines[len(lines)-1]
	lines[len(lines)-1] = truncate(last+" "+rest, width)
	return lines
}

// frame schneidet auf height Zeilen und füllt auf.
func frame(content string, height int) string {
	if height <= 0 {
		return ""
	}
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// ageText beschreibt einen Zeitpunkt knapp auf Deutsch.
func ageText(at int64, now time.Time) string {
	if at <= 0 {
		return "—"
	}
	delta := now.Sub(time.UnixMilli(at))
	switch {
	case delta < time.Minute:
		return "gerade"
	case delta < time.Hour:
		minutes := int(delta.Minutes())
		if minutes == 1 {
			return "vor 1 Min"
		}
		return "vor " + itoa(minutes) + " Min"
	case delta < 24*time.Hour:
		hours := int(delta.Hours())
		if hours == 1 {
			return "vor 1 Std"
		}
		return "vor " + itoa(hours) + " Std"
	case delta < 7*24*time.Hour:
		days := int(delta.Hours() / 24)
		if days == 1 {
			return "vor 1 Tag"
		}
		return "vor " + itoa(days) + " Tagen"
	default:
		return time.UnixMilli(at).In(time.Local).Format("02.01.")
	}
}

// timeText formatiert einen Zeitpunkt.
func timeText(at int64) string {
	if at <= 0 {
		return "—"
	}
	return time.UnixMilli(at).In(time.Local).Format("02.01. 15:04")
}

// itoa formatiert eine Zahl für kurze Zeitangaben.
func itoa(value int) string { return strconv.Itoa(value) }
