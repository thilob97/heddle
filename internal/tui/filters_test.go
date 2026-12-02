package tui

import (
	"strings"
	"testing"
)

func filterTicket() TicketEntry {
	return TicketEntry{
		ID: "T-1", Title: "Kassenzettel als PDF", Status: "todo",
		Assignee: "zap", Team: "kasse", Fabric: "standard",
		Repo: "/tmp/kasse", Branch: "t-1-pdf",
	}
}

func TestFilterMatchAlleDimensionen(t *testing.T) {
	ticket := filterTicket()
	cases := []struct {
		name   string
		filter Filter
		want   bool
	}{
		{"leer", Filter{}, true},
		{"fabric", Filter{Fabric: "standard"}, true},
		{"fabric falsch", Filter{Fabric: "laden"}, false},
		{"team", Filter{Team: "kasse"}, true},
		{"repo", Filter{Repo: "/tmp/kasse"}, true},
		{"assignee", Filter{Assignee: "zap"}, true},
		{"suche klein", Filter{Search: "PDF"}, true},
		{"suche titel", Filter{Search: "kassenzettel"}, true},
		{"suche branch", Filter{Search: "t-1"}, true},
		{"suche fehlt", Filter{Search: "rechnung"}, false},
		{"kombiniert", Filter{Fabric: "standard", Team: "kasse", Search: "pdf"}, true},
		{"kombiniert falsch", Filter{Team: "kasse", Assignee: "ada"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.filter.Match(ticket); got != tc.want {
				t.Fatalf("Match = %v, will %v", got, tc.want)
			}
		})
	}
}

func TestFilterActiveUndSummary(t *testing.T) {
	if (Filter{}).Active() {
		t.Fatal("leerer Filter ist aktiv")
	}
	if (Filter{}).Reset().Active() {
		t.Fatal("Reset ist aktiv")
	}
	filter := Filter{Fabric: "standard", Team: "kasse", Repo: "/x/y/z", Assignee: "zap", Search: "pdf"}
	if !filter.Active() {
		t.Fatal("Filter sollte aktiv sein")
	}
	summary := filter.Summary()
	for _, want := range []string{"Fabric standard", "Team kasse", "…/y/z", "Zuständig zap", "Suche pdf"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("Summary %q enthält %q nicht", summary, want)
		}
	}
}

func TestCycleFilterValue(t *testing.T) {
	values := []string{"kasse", "laden"}
	if got := cycleFilterValue("", values); got != "kasse" {
		t.Fatalf("aus Alle = %q", got)
	}
	if got := cycleFilterValue("kasse", values); got != "laden" {
		t.Fatalf("kasse weiter = %q", got)
	}
	if got := cycleFilterValue("laden", values); got != "" {
		t.Fatalf("laden zurück = %q", got)
	}
	if got := cycleFilterValue("", nil); got != "" {
		t.Fatalf("ohne Werte = %q", got)
	}
}

func TestFilterMatchAll(t *testing.T) {
	tickets := []TicketEntry{
		filterTicket(),
		{ID: "T-2", Title: "Steuer", Team: "laden", Fabric: "standard", Assignee: "ada"},
	}
	got := Filter{Team: "kasse"}.MatchAll(tickets)
	if len(got) != 1 || got[0].ID != "T-1" {
		t.Fatalf("MatchAll = %+v", got)
	}
}
