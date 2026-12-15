package audit

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PDF setzt den Bericht als schlichtes PDF (A4, Helvetica 9 pt) ohne
// Abhängigkeiten. Zeichen außerhalb von Windows-1252 werden ersetzt.
func (r Report) PDF() []byte {
	const (
		width, height = 595, 842
		margin        = 48
		size          = 9.0
		leading       = 12.0
		columns       = 105
	)
	var lines []string
	for _, line := range r.Text() {
		lines = append(lines, wrap(line, columns)...)
	}
	perPage := (height - 2*margin) / int(leading)
	var pages [][]string
	for len(lines) > 0 {
		n := min(perPage, len(lines))
		pages = append(pages, lines[:n])
		lines = lines[n:]
	}
	if len(pages) == 0 {
		pages = [][]string{{""}}
	}

	var objects []string
	add := func(body string) int {
		objects = append(objects, body)
		return len(objects)
	}
	catalog := add("") // 1, später gefüllt
	pagesID := add("") // 2
	font := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	bold := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	var kids []string
	for number, page := range pages {
		var content bytes.Buffer
		content.WriteString("BT\n")
		y := float64(height - margin)
		for _, line := range page {
			face := "F1"
			if isHeading(line, r) {
				face = "F2"
			}
			fmt.Fprintf(&content, "/%s %.1f Tf 1 0 0 1 %d %.1f Tm (%s) Tj\n", face, size, margin, y, pdfString(line))
			y -= leading
		}
		fmt.Fprintf(&content, "/F1 7 Tf 1 0 0 1 %d %d Tm (%s) Tj\n", margin, margin/2,
			pdfString(fmt.Sprintf("heddle Audit · Seite %d/%d · Kettenkopf %s", number+1, len(pages), short(r.Head))))
		content.WriteString("ET\n")
		stream := add(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()))
		pageID := add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> /Contents %d 0 R >>",
			pagesID, width, height, font, bold, stream))
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
	}
	objects[catalog-1] = fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)
	objects[pagesID-1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, catalog, xref)
	return out.Bytes()
}

func isHeading(line string, r Report) bool {
	if line == "Audit-Bericht heddle" || line == "Übersicht" || line == "Prüfung" ||
		line == "Abnahmekriterien" || line == "Verlauf" {
		return true
	}
	for _, ticket := range r.Tickets {
		if strings.HasPrefix(line, ticket.ID+" · ") {
			return true
		}
	}
	return false
}

func wrap(line string, columns int) []string {
	if utf8.RuneCountInString(line) <= columns {
		return []string{line}
	}
	indent := ""
	if strings.HasPrefix(line, "- ") {
		indent = "  "
	}
	var out []string
	current := ""
	for _, word := range strings.Fields(line) {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if utf8.RuneCountInString(candidate) > columns && current != "" {
			out = append(out, current)
			current = indent + word
			continue
		}
		current = candidate
	}
	if current != "" {
		out = append(out, current)
	}
	return out
}

// cp1252 bildet die Zeichen ab, die WinAnsiEncoding über Latin-1 hinaus kennt.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '‘': 0x91, '’': 0x92,
	'“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
}

func pdfString(text string) string {
	var b strings.Builder
	for _, r := range text {
		var c byte
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
			continue
		case r < 0x20:
			c = ' '
		case r < 0x80:
			c = byte(r)
		case r >= 0xa0 && r <= 0xff:
			c = byte(r)
		default:
			mapped, ok := cp1252[r]
			if !ok {
				mapped = '?'
				switch r {
				case '✓':
					mapped = '+'
				case '✗':
					mapped = 'x'
				}
			}
			c = mapped
		}
		if c >= 0x80 {
			fmt.Fprintf(&b, "\\%03o", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
