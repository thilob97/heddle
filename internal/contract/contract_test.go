package contract

import (
	"os"
	"testing"
)

// TestCatalogMatchesContract: die eingebettete Kopie muss dem Vertrag
// entsprechen. Nach einer Änderung an docs/contract/commands.json die Datei
// hierher kopieren (scripts/sync-contract.sh).
func TestCatalogMatchesContract(t *testing.T) {
	want, err := os.ReadFile("../../docs/contract/commands.json")
	if err != nil {
		t.Fatalf("Vertrag nicht lesbar: %v", err)
	}
	if got := Catalog(); string(got) != string(want) {
		t.Fatal("internal/contract/commands.json weicht von docs/contract/commands.json ab")
	}
}
