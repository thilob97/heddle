package audit

import (
	"database/sql"
	"strings"
	"testing"
)

func ns(text string) sql.NullString { return sql.NullString{String: text, Valid: true} }

func TestCanonicalFesteForm(t *testing.T) {
	event := Event{ID: 7, At: sql.NullInt64{Int64: 1765700000000, Valid: true},
		Kind: ns("comment"), Ticket: ns("T-1"), Actor: ns("mensch"),
		Text: ns("Zeile \"eins\"\nzwei\\ <&> ü\x01")}
	want := `{"id":7,"at":1765700000000,"kind":"comment","ticket":"T-1","actor":"mensch","target":null,` +
		`"text":"Zeile \"eins\"\nzwei\\ <&> ü\u0001","reason":null}`
	if got := event.Canonical(); got != want {
		t.Fatalf("kanonisch:\n%s\nwill\n%s", got, want)
	}
	// Feste Prüfsumme: dieselbe Zahl steht im Validator von heddle-evidence.
	if got := Link(Genesis, event); got != "60ca36efe8a4b19545d5af3580dde35d073be733d00eac5b13badc505a17029f" {
		t.Fatalf("Kettenglied: %s", got)
	}
}

func TestDigestRundreise(t *testing.T) {
	data := []byte("{\n  \"schema\": \"heddle.audit/1\",\n  \"digest\": \"\"\n}\n")
	signed, err := SetDigest(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckDigest(signed); err != nil {
		t.Fatalf("frisch signiert: %v", err)
	}
	tampered := []byte(strings.Replace(string(signed), "audit/1", "audit/2", 1))
	if err := CheckDigest(tampered); err == nil {
		t.Fatal("Manipulation nicht erkannt")
	}
}

func TestVerifyFileErkenntGeaendertesEreignis(t *testing.T) {
	event := Event{ID: 1, Kind: ns("created"), Ticket: ns("T-1"), Prev: Genesis}
	event.Hash = Link(Genesis, event)
	doc := `{
  "schema": "heddle.audit/1",
  "ledger": {"events": 1, "last_id": 1, "head": "` + event.Hash + `"},
  "tickets": [{"id": "T-1", "events": [{"id": 1, "at": null, "kind": "created", "ticket": "T-1", "actor": null, "target": null, "text": null, "reason": null, "prev": "` + Genesis + `", "hash": "` + event.Hash + `"}]}],
  "digest": ""
}
`
	signed, err := SetDigest([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	finding, _, err := VerifyFile(signed)
	if err != nil || !finding.OK() || finding.Events != 1 {
		t.Fatalf("gültig erwartet: %+v %v", finding, err)
	}
	changed, _ := SetDigest([]byte(strings.Replace(doc, `"kind": "created"`, `"kind": "drop"`, 1)))
	finding, _, _ = VerifyFile(changed)
	if finding.OK() || !strings.Contains(finding.Problems[0], "Ereignis #1") {
		t.Fatalf("Abweichung erwartet: %+v", finding)
	}
}
