package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func TestParseKenntNurExakteOptionen(t *testing.T) {
	s := spec{switches: []string{"--tree"}, values: []string{"--status"}}
	p, err := parse([]string{"--status", "doing", "--tree"}, s)
	if err != nil || p.values["--status"] != "doing" || !p.switches["--tree"] {
		t.Fatalf("parse = %+v, %v", p, err)
	}
	p, err = parse([]string{"--status=review"}, s)
	if err != nil || p.values["--status"] != "review" {
		t.Fatalf("--status=… = %+v, %v", p, err)
	}
	// Abkürzungen, Hilfe, fehlende Werte und Unbekanntes scheitern mit errUsage.
	for _, args := range [][]string{{"--stat", "x"}, {"-h"}, {"--status"}, {"--json"}, {"--tree=1"}} {
		if _, err := parse(args, s); !errors.Is(err, errUsage) {
			t.Errorf("parse(%q) = %v, will Weitergabe", args, err)
		}
	}
}

func TestTicketLineWieRender(t *testing.T) {
	got := ticketLine(store.Ticket{ID: "T-1", Status: "doing", Title: "Ä größer"})
	if got != "T-1    doing    —          Ä größer" {
		t.Fatalf("ticketLine = %q", got)
	}
}

func TestTicketTreeRueckeKinderEinUndHaengtWaisenAn(t *testing.T) {
	tickets := []store.Ticket{
		{ID: "T-1", Status: "todo", Title: "Eltern"},
		{ID: "T-2", Status: "todo", Title: "Kind", Parent: "T-1"},
		{ID: "T-3", Status: "todo", Title: "Waise", Parent: "T-9"},
	}
	lines := strings.Split(ticketTree(tickets), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "  T-2") || !strings.HasPrefix(lines[2], "T-3") {
		t.Fatalf("ticketTree = %q", lines)
	}
}

func TestDecideKurzformWirdPropose(t *testing.T) {
	got := normalizeArgv([]string{"decide", "T-1", "--from", "zap", "Satz"})
	want := []string{"decide", "propose", "T-1", "--from", "zap", "Satz"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("normalizeArgv = %q", got)
	}
	if got := normalizeArgv([]string{"decide", "list"}); got[1] != "list" {
		t.Fatalf("Unteraktion umgeschrieben: %q", got)
	}
	if got := normalizeArgv([]string{"decide"}); len(got) != 2 || got[1] != "propose" {
		t.Fatalf("leeres decide = %q", got)
	}
}
