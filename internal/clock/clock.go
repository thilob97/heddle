// Package clock ist die zentrale Uhr wie fablib.clock: die echte Zeit oder
// die mit HEDDLE_NOW eingefrorene Zeit (Millisekunden seit der Epoche oder eine
// ISO-Zeit). Eine ISO-Zeit ohne Zone gilt lokal, mit `Z` oder Offset gilt die
// angegebene Zone.
package clock

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/pyjson"
)

// NowMS liefert die aktuelle Zeit in Millisekunden.
func NowMS() (int64, error) {
	raw := strings.TrimSpace(os.Getenv("HEDDLE_NOW"))
	if raw == "" {
		return time.Now().UnixMilli(), nil
	}
	return Parse(raw)
}

// Parse liest HEDDLE_NOW: Millisekunden oder ISO-Zeit.
func Parse(raw string) (int64, error) {
	if isDigits(strings.TrimLeft(raw, "+-")) {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return value, nil
		}
	}
	parsed, _, err := parseISO(raw)
	if err != nil {
		return 0, fmt.Errorf("HEDDLE_NOW ist keine ISO-Zeit und keine Millisekunden: %s", pyjson.Repr(raw))
	}
	// Python rechnet `parsed.timestamp() * 1000` als Fließkommazahl und
	// schneidet ab; der Umweg über float64 hält das Ergebnis gleich.
	seconds := float64(parsed.Unix()) + float64(parsed.Nanosecond())/1e9
	return int64(seconds * 1000), nil
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, runeValue := range text {
		if runeValue < '0' || runeValue > '9' {
			return false
		}
	}
	return true
}

var isoRE = regexp.MustCompile(
	`^(\d{4})-(\d{2})-(\d{2})` +
		`(?:[T ](\d{2})(?::(\d{2})(?::(\d{2})(?:[.,](\d+))?)?)?)?` +
		`(Z|[+-]\d{2}(?::?\d{2})?(?::?\d{2}(?:[.,]\d+)?)?)?$`)

// parseISO bildet die von Pythons datetime.fromisoformat akzeptierten Formen
// ab, soweit HEDDLE_NOW sie braucht.
func parseISO(raw string) (time.Time, bool, error) {
	match := isoRE.FindStringSubmatch(raw)
	if match == nil {
		return time.Time{}, false, fmt.Errorf("keine ISO-Zeit")
	}
	number := func(text string) int {
		value, _ := strconv.Atoi(text)
		return value
	}
	year, month, day := number(match[1]), number(match[2]), number(match[3])
	hour, minute, second := 0, 0, 0
	if match[4] != "" {
		hour = number(match[4])
	}
	if match[5] != "" {
		minute = number(match[5])
	}
	if match[6] != "" {
		second = number(match[6])
	}
	nanos := 0
	if fraction := match[7]; fraction != "" {
		if len(fraction) > 9 {
			fraction = fraction[:9]
		}
		fraction += strings.Repeat("0", 9-len(fraction))
		nanos, _ = strconv.Atoi(fraction)
	}
	location := time.Local
	hasZone := false
	if zone := match[8]; zone != "" {
		hasZone = true
		if zone == "Z" {
			location = time.UTC
		} else {
			location = parseZone(zone)
		}
	}
	value := time.Date(year, time.Month(month), day, hour, minute, second, nanos, location)
	if value.Year() != year || int(value.Month()) != month || value.Day() != day {
		return time.Time{}, false, fmt.Errorf("ungültige ISO-Zeit")
	}
	return value, hasZone, nil
}

// ISOUTCMillis liest eine ISO-Zeit für Session-Protokolle: ohne Zone gilt
// UTC. Der zweite Wert ist false, wenn der Text keine ISO-Zeit ist.
func ISOUTCMillis(raw string) (int64, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false
	}
	parsed, hasZone, err := parseISO(text)
	if err != nil {
		return 0, false
	}
	if !hasZone {
		parsed = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), parsed.Hour(),
			parsed.Minute(), parsed.Second(), parsed.Nanosecond(), time.UTC)
	}
	seconds := float64(parsed.Unix()) + float64(parsed.Nanosecond())/1e9
	return int64(seconds * 1000), true
}

func parseZone(text string) *time.Location {
	sign := 1
	if strings.HasPrefix(text, "-") {
		sign = -1
	}
	text = strings.TrimLeft(text, "+-")
	parts := strings.FieldsFunc(text, func(runeValue rune) bool {
		return runeValue == ':' || runeValue == '.'
	})
	numbers := make([]int, 0, 3)
	for _, part := range parts {
		value, _ := strconv.Atoi(part)
		numbers = append(numbers, value)
	}
	offset := 0
	if len(numbers) > 0 {
		offset = numbers[0] * 3600
	}
	if len(numbers) > 1 {
		offset += numbers[1] * 60
	}
	if len(numbers) > 2 {
		offset += numbers[2]
	}
	return time.FixedZone("", sign*offset)
}
