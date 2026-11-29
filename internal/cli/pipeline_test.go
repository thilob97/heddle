package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/pyjson"
)

// Die Prüfsumme stammt aus Pythons store.revision für dasselbe Ticket:
// sortierte Schlüssel, kompakte Trennzeichen, ohne comments/updated_at/cost/waits.
func TestTicketRevisionWiePython(t *testing.T) {
	raw := `{"id":"T-1","title":"Grüße & „Tests“","status":"doing",` +
		`"assignee":"zap","waiting":["mensch"],` +
		`"comments":[{"n":1,"at":5,"author":"mensch","text":"@zap hi","mentions":["zap"]}],` +
		`"updated_at":99,"cost":{"tokens":3},"waits":{"x":1},"n":0,"flag":true,` +
		`"nothing":null,"list":[1,2.5,"x"],"nested":{"b":2,"a":1}}`
	value, err := pyjson.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	ticket, ok := value.(*pyjson.Object)
	if !ok {
		t.Fatalf("Ticket = %T", value)
	}
	got, err := ticketRevision(ticket)
	if err != nil {
		t.Fatal(err)
	}
	want := "acf2a75ddcb53ad19deaf19afe4c212f30180ad5ef90704a22c850bdbece889c"
	if got != want {
		t.Fatalf("ticketRevision = %s, will %s", got, want)
	}
}

func TestLoadPipelineSchritteAusVerifySh(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".fabric"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".fabric", "verify.sh"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	steps, err := pipeline.LoadSteps(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].Name != "verify.sh" || steps[0].Run != "sh .fabric/verify.sh" {
		t.Fatalf("Schritte = %+v", steps)
	}
}

func TestTestPolicyStandardmuster(t *testing.T) {
	policy, err := loadTestPolicy(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logic, tests := classifyPolicy(policy, []string{
		"mods/x/main.js",
		"mods/x/views/a.js",
		"mods/x/test/main.js",
		"src/a.go",
	})
	if len(logic) != 2 || logic[0] != "mods/x/main.js" || logic[1] != "mods/x/test/main.js" {
		t.Fatalf("Logik = %v", logic)
	}
	if len(tests) != 1 || tests[0] != "mods/x/test/main.js" {
		t.Fatalf("Tests = %v", tests)
	}
}
