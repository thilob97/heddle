package cli

import (
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func TestMigrateTextMeldetAnlageUndStand(t *testing.T) {
	cases := []struct {
		name   string
		report store.MigrateReport
		want   string
	}{
		{
			name:   "angelegt",
			report: store.MigrateReport{Status: "created", DB: "/daten/heddle.db"},
			want:   "Datenbank angelegt: /daten/heddle.db\n",
		},
		{
			name:   "aktuell",
			report: store.MigrateReport{Status: "current", DB: "/daten/heddle.db"},
			want:   "Datenbank ist aktuell: /daten/heddle.db\n",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			got := migrateText(item.report)
			if got != item.want {
				t.Fatalf("Text =\n%q\nwill\n%q", got, item.want)
			}
			if !strings.HasSuffix(got, "\n") {
				t.Fatalf("kein abschließender Zeilenumbruch: %q", got)
			}
		})
	}
}
