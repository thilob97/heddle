package pyjson

import "testing"

// TestSyntaxErrorMessage: Wortlaut wie json.JSONDecodeError in Python 3.11.
// Die Fälle decken die Meldungen ab, die SyntaxErrorMessage kennt; alles
// andere (etwa ein vorzeitiges Ende) bleibt der Python-CLI.
func TestSyntaxErrorMessage(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"kein json", "Expecting value: line 1 column 1 (char 0)"},
		{"{} x", "Extra data: line 1 column 4 (char 3)"},
		{"[1,]", "Expecting value: line 1 column 4 (char 3)"},
		{`{"a" 1}`, "Expecting ':' delimiter: line 1 column 6 (char 5)"},
		{`{"a":1 "b":2}`, "Expecting ',' delimiter: line 1 column 8 (char 7)"},
		{`{"a":"\q"}`, `Invalid \escape: line 1 column 7 (char 6)`},
		{"{\"a\":\"x\x01\"}", "Invalid control character at: line 1 column 8 (char 7)"},
		{`{a:1}`, "Expecting property name enclosed in double quotes: line 1 column 2 (char 1)"},
	}
	for _, item := range cases {
		_, err := Decode([]byte(item.raw))
		if err == nil {
			t.Fatalf("%q: kein Fehler", item.raw)
		}
		if got := SyntaxErrorMessage([]byte(item.raw), err); got != item.want {
			t.Errorf("%q = %q, will %q", item.raw, got, item.want)
		}
	}
	if _, err := Decode([]byte(`{"a"`)); err == nil {
		t.Fatal(`{"a": kein Fehler`)
	} else if got := SyntaxErrorMessage([]byte(`{"a"`), err); got != "" {
		t.Errorf("unvollständiges JSON = %q, will Delegation", got)
	}
}
