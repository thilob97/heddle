package argparse

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	regexpOpen  = regexp.MustCompile(`([\[(]) `)
	regexpClose = regexp.MustCompile(` ([\])])`)
	regexpEmpty = regexp.MustCompile(`([\[(]) *([\])])`)
	spaceRun    = regexp.MustCompile(`[ \t\n\v\f\r]+`)
)

func runeLen(text string) int { return utf8.RuneCountInString(text) }

// collapseSpace entspricht argparse._whitespace_matcher.sub(' ', text).strip()
// (`\s+` mit re.ASCII).
func collapseSpace(text string) string {
	return strings.TrimSpace(spaceRun.ReplaceAllString(text, " "))
}

// wrapText entspricht textwrap.wrap(text, width) mit den Standardwerten.
func wrapText(text string, width int) []string {
	return wrapParagraph(text, width, "", "")
}

// fillText entspricht textwrap.fill mit initialer und folgender Einrückung.
func fillText(text string, width int, indent string) string {
	return strings.Join(wrapParagraph(collapseSpace(text), width, indent, indent), "\n")
}

// wrapParagraph entspricht TextWrapper._wrap_chunks.
func wrapParagraph(text string, width int, initialIndent, subsequentIndent string) []string {
	chunks := splitChunks(text)
	reverse(chunks)
	var lines []string
	for len(chunks) > 0 {
		var current []string
		currentLength := 0
		indent := initialIndent
		if len(lines) > 0 {
			indent = subsequentIndent
		}
		lineWidth := width - runeLen(indent)
		if len(lines) > 0 && strings.TrimSpace(chunks[len(chunks)-1]) == "" {
			chunks = chunks[:len(chunks)-1]
		}
		for len(chunks) > 0 {
			length := runeLen(chunks[len(chunks)-1])
			if currentLength+length > lineWidth {
				break
			}
			current = append(current, chunks[len(chunks)-1])
			chunks = chunks[:len(chunks)-1]
			currentLength += length
		}
		if len(chunks) > 0 && runeLen(chunks[len(chunks)-1]) > lineWidth {
			current, chunks, currentLength = breakLongWord(chunks, current, currentLength, lineWidth)
		}
		if len(current) > 0 && strings.TrimSpace(current[len(current)-1]) == "" {
			currentLength -= runeLen(current[len(current)-1])
			current = current[:len(current)-1]
		}
		if len(current) > 0 {
			lines = append(lines, indent+strings.Join(current, ""))
		}
		_ = currentLength
	}
	return lines
}

// breakLongWord entspricht TextWrapper._handle_long_word (break_long_words
// und break_on_hyphens sind an).
func breakLongWord(chunks, current []string, currentLength, width int) ([]string, []string, int) {
	spaceLeft := 1
	if width >= 1 {
		spaceLeft = width - currentLength
	}
	chunk := chunks[len(chunks)-1]
	runes := []rune(chunk)
	end := spaceLeft
	if end > len(runes) {
		end = len(runes)
	}
	if len(runes) > spaceLeft {
		limit := spaceLeft
		if limit > len(runes) {
			limit = len(runes)
		}
		hyphen := -1
		for i := limit - 1; i >= 0; i-- {
			if runes[i] == '-' {
				hyphen = i
				break
			}
		}
		nonHyphen := false
		if hyphen > 0 {
			for _, r := range runes[:hyphen] {
				if r != '-' {
					nonHyphen = true
					break
				}
			}
		}
		if hyphen > 0 && nonHyphen {
			end = hyphen + 1
		}
	}
	if end <= 0 {
		end = 1
	}
	if end > len(runes) {
		end = len(runes)
	}
	current = append(current, string(runes[:end]))
	chunks[len(chunks)-1] = string(runes[end:])
	total := 0
	for _, part := range current {
		total += runeLen(part)
	}
	return current, chunks, total
}

// splitChunks entspricht TextWrapper._split: Leerraumläufe und Wörter,
// Wörter an Bindestrichen zerlegbar.
func splitChunks(text string) []string {
	var chunks []string
	for index := 0; index < len(text); {
		if text[index] == ' ' {
			end := index
			for end < len(text) && text[end] == ' ' {
				end++
			}
			chunks = append(chunks, text[index:end])
			index = end
			continue
		}
		end := index
		for end < len(text) && text[end] != ' ' {
			end++
		}
		chunks = append(chunks, splitHyphens(text[index:end])...)
		index = end
	}
	return chunks
}

// splitHyphens zerlegt ein Wort an Bindestrichen, hinter denen es weitergeht
// (textwrap.wordsep_re: mindestens zwei Buchstaben davor, ein Buchstabe
// danach, optional mit weiterem Bindestrich).
func splitHyphens(word string) []string {
	runes := []rune(word)
	var chunks []string
	start := 0
	for i := 1; i < len(runes); i++ {
		if runes[i] != '-' {
			continue
		}
		letters := 0
		for _, r := range runes[start:i] {
			if isLetter(r) {
				letters++
			}
		}
		next := i + 1
		if next < len(runes) && runes[next] == '-' {
			next++
		}
		if letters < 2 || isLetter(runes[i-1]) == false {
			continue
		}
		if next < len(runes) && isLetter(runes[next]) {
			chunks = append(chunks, string(runes[start:i+1]))
			start = i + 1
		}
	}
	if start == 0 {
		return []string{word}
	}
	chunks = append(chunks, string(runes[start:]))
	return chunks
}

func isLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
		r == 'ä' || r == 'ö' || r == 'ü' || r == 'Ä' || r == 'Ö' || r == 'Ü' || r == 'ß'
}

func reverse(values []string) {
	for i, j := 0, len(values)-1; i < j; i, j = i+1, j-1 {
		values[i], values[j] = values[j], values[i]
	}
}
