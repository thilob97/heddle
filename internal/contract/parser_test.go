package contract

import (
	"os"
	"testing"
)

// TestParserMatchesContract: die eingebettete Kopie muss dem Vertrag
// entsprechen (scripts/sync-contract.sh).
func TestParserMatchesContract(t *testing.T) {
	want, err := os.ReadFile("../../docs/contract/parser.json")
	if err != nil {
		t.Fatalf("Vertrag nicht lesbar: %v", err)
	}
	if got := ParserJSON(); string(got) != string(want) {
		t.Fatal("internal/contract/parser.json weicht von docs/contract/parser.json ab")
	}
}
