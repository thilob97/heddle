package sessions

import (
	"strings"
	"testing"
)

// Die Fälle aus der früheren Python-Testsuite (ClipTests).
func TestClipWiePython(t *testing.T) {
	lines := make([]string, 40)
	for index := range lines {
		lines[index] = "z" + two(index)
	}
	out := Clip(strings.Join(lines, "\n"))
	if !strings.Contains(out, "letzte 20 Zeilen") || strings.Contains(out, "Zeichen") ||
		!strings.Contains(out, "z39") || strings.Contains(out, "z00") {
		t.Fatalf("nur Zeilen: %q", out)
	}

	out = Clip(strings.Repeat("a", 1500) + "\n" + strings.Repeat("b", 1500))
	if !strings.Contains(out, "letzte 2000 Zeichen") || strings.Contains(out, "Zeilen") {
		t.Fatalf("nur Zeichen: %q", out)
	}
	first := strings.Split(out, "\n")[0]
	if len(first) != 499 {
		t.Fatalf("erste Zeile = %d Zeichen", len(first))
	}

	long := make([]string, 30)
	for index := range long {
		long[index] = strings.Repeat("x", 120)
	}
	out = Clip(strings.Join(long, "\n"))
	if !strings.Contains(out, "letzte 20 Zeilen") || !strings.Contains(out, "letzte 2000 Zeichen") {
		t.Fatalf("beides: %q", out)
	}
}

// two füllt eine Zahl auf zwei Stellen auf.
func two(value int) string {
	if value < 10 {
		return "0" + string(rune('0'+value))
	}
	return string(rune('0'+value/10)) + string(rune('0'+value%10))
}
