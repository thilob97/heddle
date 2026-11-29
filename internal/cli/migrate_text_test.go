package cli

import (
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func TestMigrateTextMeldetLeistungUndZeilenumbruch(t *testing.T) {
	cases := []struct {
		name   string
		report store.MigrateReport
		want   string
	}{
		{
			name: "bereits aktuell",
			report: store.MigrateReport{
				Status: "already", DB: "/daten/heddle.db",
			},
			want: "Datenbank ist aktuell: /daten/heddle.db\n",
		},
		{
			name: "leer",
			report: store.MigrateReport{
				Status: "empty", DB: "/daten/heddle.db",
			},
			want: "Keine Altdaten: nichts zu migrieren.\n",
		},
		{
			name: "adoption und schema",
			report: store.MigrateReport{
				Status: "upgraded", DB: "/daten/heddle.db",
				Adopted: true, SchemaFrom: 4, SchemaTo: 5,
			},
			want: "Datenbank aktualisiert: /daten/heddle.db\n" +
				"  Datenbankdatei übernommen: fabric.db → heddle.db\n" +
				"  Schema 4 → 5\n",
		},
		{
			name: "altdateien",
			report: store.MigrateReport{
				Status: "upgraded", DB: "/daten/heddle.db",
				SchemaFrom: 5, SchemaTo: 5,
				Upgraded: []string{"counter", "events.jsonl"},
			},
			want: "Datenbank aktualisiert: /daten/heddle.db\n" +
				"  Altdateien übernommen: counter, events.jsonl\n",
		},
		{
			name: "fehler",
			report: store.MigrateReport{
				Status: "failed", Error: "kaputt", Legacy: "/daten/legacy",
			},
			want: "Migration fehlgeschlagen: kaputt; Altdaten bleiben unverändert unter /daten/legacy\n",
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
