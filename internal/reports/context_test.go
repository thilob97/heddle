package reports

import (
	"strings"
	"testing"
)

func TestComposeLaesstLeereAbschnitteWeg(t *testing.T) {
	got := compose([][2]string{
		{"A", "  eins  "},
		{"B", "   "},
		{"C", "zwei"},
	})
	want := "## A\n\neins\n\n## C\n\nzwei"
	if got != want {
		t.Errorf("compose: %q", got)
	}
}

func TestClipGrenzen(t *testing.T) {
	text := strings.Repeat("x", 100)
	if got, clipped := clip(text, 0, ""); got != "" || clipped {
		t.Errorf("Maximum 0: %q %v", got, clipped)
	}
	if got, clipped := clip(text, 100, ""); got != text || clipped {
		t.Errorf("genau passend: %q %v", got, clipped)
	}
	got, clipped := clip(text, 40, "/p/f.md")
	if !clipped {
		t.Fatal("nicht gekürzt")
	}
	if !strings.HasSuffix(got, "[…] gekürzt, vollständig in /p/f.md") {
		t.Errorf("Hinweis fehlt: %q", got)
	}
	if runeLen(got) > 40 {
		t.Errorf("zu lang: %d", runeLen(got))
	}
	// Unter der Länge des kürzesten Hinweises bleibt nur der kurze Hinweis.
	got, clipped = clip(text, 5, "")
	if !clipped || got != shortHint {
		t.Errorf("kurzer Hinweis: %q %v", got, clipped)
	}
}

func TestClipDecisionsBehaeltDieNeuesten(t *testing.T) {
	lines := []string{"alt", "mittel", "neu"}
	got, clipped := clipDecisions(lines, 38, "/r/decisions.md")
	if !clipped {
		t.Fatal("nicht gekürzt")
	}
	if !strings.Contains(got, "- neu") {
		t.Errorf("neuester Eintrag fehlt: %q", got)
	}
	if strings.Contains(got, "- alt") {
		t.Errorf("ältester Eintrag blieb: %q", got)
	}
}

func TestRundenWiePython(t *testing.T) {
	if got := roundPy(2.5, 0); got != 2 {
		t.Errorf("round(2.5): %v", got)
	}
	if got := roundPy(3.5, 0); got != 4 {
		t.Errorf("round(3.5): %v", got)
	}
	if got := roundPy(1.2345675, 6); got != 1.234568 {
		t.Errorf("round(1.2345675, 6): %v", got)
	}
}
