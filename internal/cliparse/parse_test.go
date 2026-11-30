package cliparse

import (
	"bytes"
	"strings"
	"testing"
)

func parseError(t *testing.T, argv ...string) string {
	t.Helper()
	_, decision := Parse(argv)
	if decision == nil {
		t.Fatalf("%q: kein Fehler", argv)
	}
	var stdout, stderr bytes.Buffer
	if code := decision.WriteTo(&stdout, &stderr, 80); code != 2 {
		t.Fatalf("%q: Exit %d, will 2", argv, code)
	}
	return stderr.String()
}

func TestKeineOptionsabkuerzungen(t *testing.T) {
	if _, decision := Parse([]string{"list", "--status", "doing", "--json"}); decision != nil {
		t.Fatalf("exakte Option abgelehnt: %q", decision.Message)
	}
	got := parseError(t, "list", "--stat", "doing")
	if !strings.Contains(got, "Fehler: unbekannte Option: --stat") {
		t.Fatalf("Abkürzung: %q", got)
	}
	got = parseError(t, "report", "--tea", "herdr-app")
	if !strings.Contains(got, "Fehler: unbekannte Option: --tea") {
		t.Fatalf("Abkürzung: %q", got)
	}
}

func TestDeutscheBedienfehler(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"new", "--issue", "x"}, "Argument --issue: ungültige Ganzzahl: \"x\""},
		{[]string{"team", "quatsch"}, "Argument AKTION: ungültige Auswahl: \"quatsch\""},
		{[]string{"list", "--status"}, "Argument --status: erwartet einen Wert"},
		{[]string{"link", "T-1", "--from", "mensch"}, "eines der Argumente --blocked-by, --remove ist erforderlich"},
		{[]string{"show"}, "fehlende Argumente: ID"},
		{[]string{"list", "--json=x"}, "Argument --json: erwartet keinen Wert"},
	}
	for _, item := range cases {
		got := parseError(t, item.argv...)
		if !strings.Contains(got, "Fehler: ") || !strings.Contains(got, item.want) {
			t.Errorf("%q: %q, will %q", item.argv, got, item.want)
		}
	}
}

func TestOptionenUndTrennzeichen(t *testing.T) {
	if _, decision := Parse([]string{"edit", "T-1", "--max-cost", "-1", "--from", "mensch"}); decision != nil {
		t.Fatalf("negativer Wert: %q", decision.Message)
	}
	if _, decision := Parse([]string{"wake", "--from", "mensch", "T-1", "zap", "--", "-wichtig"}); decision != nil {
		t.Fatalf("Text hinter --: %q", decision.Message)
	}
	if _, decision := Parse([]string{"link", "T-1", "--blocked-by", "T-2", "T-3", "--from", "mensch"}); decision != nil {
		t.Fatalf("mehrere Werte: %q", decision.Message)
	}
	if _, decision := Parse([]string{"repo", "set", "pfad", "lessons", "--text", "- Eine Lehre.\n", "--from", "mensch"}); decision != nil {
		t.Fatalf("Text mit führendem -: %q", decision.Message)
	}
	if _, decision := Parse([]string{"prompt", "set", "preamble", "--text=-wichtig\n", "--from", "mensch"}); decision != nil {
		t.Fatalf("Wert hinter = mit Zeilenumbruch: %q", decision.Message)
	}
}
