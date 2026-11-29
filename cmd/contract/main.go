// Command contract schreibt heddles eigenen Vertrag: den argparse-Baum und
// das SQLite-Schema einer frisch angelegten Ablage. Der Befehlskatalog kommt
// aus `heddle commands --json` (make contract).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/thilob97/heddle/internal/contract"
	"github.com/thilob97/heddle/internal/store"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "Aufruf: contract ZIELORDNER")
		os.Exit(2)
	}
	dir := os.Args[1]
	if err := os.MkdirAll(dir, 0o777); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "parser.json"), contract.ParserJSON(), 0o644); err != nil {
		fail(err)
	}
	home, err := os.MkdirTemp("", "heddle-contract-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(home)
	if err := store.Ensure(home, "", nil); err != nil {
		fail(err)
	}
	schema, err := store.SchemaDump(filepath.Join(home, "heddle.db"))
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schema.sql"), schema, 0o644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "contract:", err)
	os.Exit(1)
}
