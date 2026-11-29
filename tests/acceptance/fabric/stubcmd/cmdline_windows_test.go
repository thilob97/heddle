//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestQuotedCommandLineHaeltKlammern(t *testing.T) {
	line := quotedCommandLine(
		`C:\Program Files\Git\usr\bin\sh.exe`,
		[]string{`C:\tmp\git.sh`, "rev-parse", "--verify", "main^{commit}"},
	)
	if !strings.Contains(line, `"main^{commit}"`) {
		t.Fatalf("Klammern fehlen in %q", line)
	}
	if !strings.Contains(line, `"C:\Program Files\Git\usr\bin\sh.exe"`) {
		t.Fatalf("Programm nicht gequotet: %q", line)
	}
}

func TestQuoteArgEscapesQuotesUndBackslashes(t *testing.T) {
	cases := map[string]string{
		`plain`:          `"plain"`,
		`a"b`:            `"a\"b"`,
		`a\`:             `"a\\"`,
		"zeile1\nzeile2": "\"zeile1\nzeile2\"",
	}
	for arg, want := range cases {
		if got := quoteArg(arg); got != want {
			t.Fatalf("quoteArg(%q) = %q, erwartet %q", arg, got, want)
		}
	}
}
