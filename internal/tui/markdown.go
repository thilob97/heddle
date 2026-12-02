// Markdown für das Ticketdetail: goldmark liest den AST, Lip Gloss malt ihn.
// Bewusst leicht: keine Syntaxhervorhebung, keine Bildausgabe, keine
// HTML-Wiedergabe – nur die Formen, die in Tickets wirklich vorkommen.
package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// renderMarkdown rendert Markdown in der Breite; color steuert die Farbwelt.
func renderMarkdown(body string, width int, color bool) string {
	return renderMarkdownThemed(body, width, NewTheme(color))
}

// renderMarkdownThemed rendert Markdown mit einer vorhandenen Farbwelt.
func renderMarkdownThemed(body string, width int, theme Theme) string {
	if width <= 0 {
		width = 20
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if strings.TrimSpace(body) == "" {
		return ""
	}
	source := []byte(body)
	parser := goldmark.New(goldmark.WithExtensions(extension.GFM))
	document := parser.Parser().Parse(text.NewReader(source))
	renderer := &mdRenderer{source: source, width: width, theme: theme}
	renderer.blocks(document, 0)
	for len(renderer.lines) > 0 && strings.TrimSpace(renderer.lines[len(renderer.lines)-1]) == "" {
		renderer.lines = renderer.lines[:len(renderer.lines)-1]
	}
	out := strings.Join(renderer.lines, "\n")
	if !theme.Enabled {
		out = ansi.Strip(out)
	}
	return out
}

// mdWord ist ein Wort mit Stil; br erzwingt einen Zeilenumbruch.
type mdWord struct {
	text  string
	style lipgloss.Style
	br    bool
}

type mdRenderer struct {
	source []byte
	width  int
	theme  Theme
	lines  []string
}

func (r *mdRenderer) blocks(parent ast.Node, indent int) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		r.block(child, indent)
	}
}

func (r *mdRenderer) block(node ast.Node, indent int) {
	switch n := node.(type) {
	case *ast.Heading:
		r.addBlank()
		style := r.theme.Strong()
		if n.Level <= 2 {
			style = r.theme.Accented().Bold(true)
		}
		lines := r.wrapWords(r.inlineWords(n, style), maxInt(1, r.width-indent))
		for _, line := range lines {
			r.lines = append(r.lines, strings.Repeat(" ", indent)+line)
		}
		r.addBlank()

	case *ast.Paragraph:
		lines := r.wrapWords(r.inlineWords(n, r.theme.Base()), maxInt(1, r.width-indent))
		for _, line := range lines {
			r.lines = append(r.lines, strings.Repeat(" ", indent)+line)
		}
		r.addBlank()

	case *ast.TextBlock:
		lines := r.wrapWords(r.inlineWords(n, r.theme.Base()), maxInt(1, r.width-indent))
		for _, line := range lines {
			r.lines = append(r.lines, strings.Repeat(" ", indent)+line)
		}

	case *ast.List:
		r.addBlank()
		number := n.Start
		if number == 0 {
			number = 1
		}
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			prefix := "• "
			if n.IsOrdered() {
				prefix = strconv.Itoa(number) + ". "
				number++
			}
			r.listItem(item, indent, prefix)
			if !n.IsTight {
				r.addBlank()
			}
		}
		r.addBlank()

	case *ast.Blockquote:
		r.addBlank()
		inner := &mdRenderer{
			source: r.source,
			width:  maxInt(4, r.width-indent-2),
			theme:  r.theme,
		}
		inner.blocks(n, 0)
		for _, line := range inner.lines {
			r.lines = append(r.lines, strings.Repeat(" ", indent)+
				r.theme.Dim().Render("│ ")+line)
		}
		r.addBlank()

	case *ast.FencedCodeBlock:
		r.codeBlock(n, n.Lines(), indent)
	case *ast.CodeBlock:
		r.codeBlock(n, n.Lines(), indent)

	case *ast.ThematicBreak:
		r.addBlank()
		width := maxInt(1, minInt(r.width-indent, 40))
		r.lines = append(r.lines, strings.Repeat(" ", indent)+
			r.theme.Dim().Render(strings.Repeat("─", width)))
		r.addBlank()

	case *east.Table:
		r.table(n, indent)

	case *ast.HTMLBlock:
		// Roh-HTML aus Tickets wird nicht wiedergegeben.
	default:
		r.blocks(node, indent)
	}
}

func (r *mdRenderer) listItem(item ast.Node, indent int, prefix string) {
	prefixWidth := textWidth(prefix)
	first := true
	for child := item.FirstChild(); child != nil; child = child.NextSibling() {
		switch c := child.(type) {
		case *ast.TextBlock, *ast.Paragraph:
			lines := r.wrapWords(r.inlineWords(c, r.theme.Base()),
				maxInt(1, r.width-indent-prefixWidth))
			for index, line := range lines {
				switch {
				case first && index == 0:
					r.lines = append(r.lines, strings.Repeat(" ", indent)+
						r.theme.Dim().Render(prefix)+line)
				default:
					r.lines = append(r.lines, strings.Repeat(" ", indent+prefixWidth)+line)
				}
			}
			first = false
		case *ast.List:
			r.blocks(c, indent+prefixWidth)
		default:
			r.blocks(child, indent+prefixWidth)
		}
	}
	if first {
		r.lines = append(r.lines, strings.Repeat(" ", indent)+r.theme.Dim().Render(prefix))
	}
}

func (r *mdRenderer) codeBlock(node ast.Node, segment *text.Segments, indent int) {
	r.addBlank()
	prefix := strings.Repeat(" ", indent) + "  "
	lineWidth := maxInt(1, r.width-indent-2)
	if segment == nil || segment.Len() == 0 {
		r.lines = append(r.lines, strings.TrimRight(prefix, " "))
	} else {
		for index := range segment.Len() {
			part := segment.At(index)
			line := string(part.Value(r.source))
			line = strings.TrimRight(line, "\r\n")
			line = runewidth.Truncate(line, lineWidth, "…")
			if strings.TrimSpace(line) == "" {
				r.lines = append(r.lines, "")
				continue
			}
			r.lines = append(r.lines, prefix+line)
		}
	}
	r.addBlank()
}

func (r *mdRenderer) table(node *east.Table, indent int) {
	r.addBlank()
	rows := make([][]string, 0, 8)
	header := false
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		cells := make([]string, 0, 4)
		for cell := child.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, strings.TrimSpace(r.plainInline(cell)))
		}
		if _, ok := child.(*east.TableHeader); ok {
			header = true
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return
	}
	columns := 0
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	widths := make([]int, columns)
	for _, row := range rows {
		for index, cell := range row {
			if width := textWidth(cell); width > widths[index] {
				widths[index] = width
			}
		}
	}
	available := maxInt(columns, r.width-indent-2*(columns-1))
	shrinkWidths(widths, available)
	plain := make([]string, columns)
	for index := range widths {
		plain[index] = strings.Repeat("─", widths[index])
	}
	padRow := func(style lipgloss.Style) string {
		parts := make([]string, 0, columns)
		for index, width := range widths {
			cell := ""
			if index < len(plain) {
				cell = plain[index]
			}
			parts = append(parts, style.Render(pad(cell, width)))
		}
		return truncateStyled(strings.Repeat(" ", indent)+strings.Join(parts, "  "), r.width)
	}
	for index, row := range rows {
		for column := range widths {
			plain[column] = ""
			if column < len(row) {
				plain[column] = runewidth.Truncate(row[column], widths[column], "…")
			}
		}
		isHeader := header && index == 0
		style := r.theme.Base()
		if isHeader {
			style = r.theme.Accented().Bold(true)
		}
		r.lines = append(r.lines, padRow(style))
		if isHeader {
			r.lines = append(r.lines, padRow(r.theme.Dim()))
		}
	}
	r.addBlank()
}

// shrinkWidths verkleinert die breitesten Spalten, bis die Zeile passt.
func shrinkWidths(widths []int, available int) {
	total := 2 * (len(widths) - 1)
	for _, width := range widths {
		total += width
	}
	for total > available {
		widest := -1
		for index, width := range widths {
			if width > 3 && (widest < 0 || width > widths[widest]) {
				widest = index
			}
		}
		if widest < 0 {
			return
		}
		widths[widest]--
		total--
	}
}

func (r *mdRenderer) inlineWords(node ast.Node, base lipgloss.Style) []mdWord {
	words := make([]mdWord, 0, 16)
	var walk func(ast.Node, lipgloss.Style)
	walk = func(parent ast.Node, style lipgloss.Style) {
		for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
			switch n := child.(type) {
			case *ast.Text:
				for _, word := range strings.Fields(string(n.Text(r.source))) {
					words = append(words, mdWord{text: word, style: style})
				}
			case *ast.String:
				for _, word := range strings.Fields(string(n.Value)) {
					words = append(words, mdWord{text: word, style: style})
				}
			case *ast.Emphasis:
				next := style
				if n.Level == 1 {
					next = next.Italic(true)
				} else {
					next = next.Bold(true)
				}
				walk(n, next)
			case *ast.CodeSpan:
				text := strings.Join(strings.Fields(string(n.Text(r.source))), " ")
				if text != "" {
					words = append(words, mdWord{text: text, style: r.theme.Accented()})
				}
			case *ast.Link:
				label := strings.TrimSpace(r.plainInline(n))
				linkStyle := style.Foreground(r.theme.Accent).Underline(true)
				walk(n, linkStyle)
				destination := string(n.Destination)
				if destination != "" && destination != label {
					words = append(words, mdWord{text: "(" + destination + ")", style: r.theme.Dim()})
				}
			case *ast.AutoLink:
				url := string(n.URL(r.source))
				if url != "" {
					words = append(words, mdWord{
						text:  url,
						style: style.Foreground(r.theme.Accent).Underline(true),
					})
				}
			case *ast.Image:
				label := strings.TrimSpace(r.plainInline(n))
				if label != "" {
					words = append(words, mdWord{text: label, style: r.theme.Dim()})
				}
				if destination := string(n.Destination); destination != "" {
					words = append(words, mdWord{text: "(" + destination + ")", style: r.theme.Dim()})
				}
			case *east.TaskCheckBox:
				style := r.theme.Dim()
				text := "[ ]"
				if n.IsChecked {
					style = r.theme.Good()
					text = "[x]"
				}
				words = append(words, mdWord{text: text, style: style})
			case *ast.RawHTML:
				// HTML-Tags bleiben außen vor.
			default:
				walk(child, style)
			}
		}
	}
	walk(node, base)
	return words
}

// plainInline sammelt den sichtbaren Text ohne Auszeichnung.
func (r *mdRenderer) plainInline(node ast.Node) string {
	var builder strings.Builder
	var walk func(ast.Node)
	walk = func(parent ast.Node) {
		for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
			switch n := child.(type) {
			case *ast.Text:
				builder.Write(n.Text(r.source))
			case *ast.String:
				builder.Write(n.Value)
			case *ast.CodeSpan:
				builder.WriteString(strings.Join(strings.Fields(string(n.Text(r.source))), " "))
			case *ast.AutoLink:
				builder.Write(n.URL(r.source))
			case *east.TaskCheckBox:
				if n.IsChecked {
					builder.WriteString("[x] ")
				} else {
					builder.WriteString("[ ] ")
				}
			case *ast.RawHTML:
			default:
				walk(child)
			}
		}
	}
	walk(node)
	return builder.String()
}

func (r *mdRenderer) wrapWords(words []mdWord, width int) []string {
	if width < 1 {
		width = 1
	}
	lines := make([]string, 0, 8)
	current := make([]mdWord, 0, 12)
	currentWidth := 0
	flush := func() {
		lines = append(lines, renderWords(current))
		current = current[:0]
		currentWidth = 0
	}
	for _, word := range words {
		if word.br {
			flush()
			continue
		}
		wordWidth := textWidth(word.text)
		if wordWidth > width {
			if currentWidth > 0 {
				flush()
			}
			chunks := splitWord(word.text, width)
			for index, chunk := range chunks {
				if index == len(chunks)-1 {
					current = append(current, mdWord{text: chunk, style: word.style})
					currentWidth = textWidth(chunk)
					continue
				}
				lines = append(lines, word.style.Render(chunk))
			}
			continue
		}
		need := wordWidth
		if currentWidth > 0 {
			need++
		}
		if currentWidth+need > width {
			flush()
			need = wordWidth
		}
		current = append(current, word)
		currentWidth += need
	}
	if len(current) > 0 {
		flush()
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

func renderWords(words []mdWord) string {
	var builder strings.Builder
	for index, word := range words {
		if index > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(word.style.Render(word.text))
	}
	return builder.String()
}

// splitWord zerlegt ein überlanges Wort an Anzeigebreite.
func splitWord(word string, width int) []string {
	if width < 1 {
		width = 1
	}
	chunks := make([]string, 0, 2)
	var builder strings.Builder
	current := 0
	for _, runeValue := range word {
		runes := runewidth.RuneWidth(runeValue)
		if current > 0 && current+runes > width {
			chunks = append(chunks, builder.String())
			builder.Reset()
			current = 0
		}
		builder.WriteRune(runeValue)
		current += runes
	}
	if builder.Len() > 0 {
		chunks = append(chunks, builder.String())
	}
	return chunks
}

func (r *mdRenderer) addBlank() {
	if len(r.lines) == 0 || r.lines[len(r.lines)-1] == "" {
		return
	}
	r.lines = append(r.lines, "")
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
