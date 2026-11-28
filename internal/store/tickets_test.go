package store

import (
	"errors"
	"testing"
)

func TestNormalizeIDWiePython(t *testing.T) {
	cases := map[string]string{"T-1": "T-1", "t-007": "T-7", " T-12 ": "T-12"}
	for raw, want := range cases {
		got, err := NormalizeID(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeID(%q) = %q, %v, will %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"quatsch", "T-", "#1", ""} {
		if _, err := NormalizeID(raw); err == nil {
			t.Errorf("NormalizeID(%q) ohne Fehler", raw)
		}
	}
	var fault UserError
	_, err := NormalizeID("quatsch")
	if !errors.As(err, &fault) || fault.Msg != "Ungültige Ticket-ID: 'quatsch' (erwartet T-1)" {
		t.Errorf("Fehler = %v", err)
	}
}
