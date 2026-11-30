// Command seed legt den Ausgangs-Roster für die Demo-Ablage an. heddle selbst
// kennt keinen Befehl, der einen leeren Roster schreibt; die Demo braucht ihn
// vor dem ersten `blueprint add`.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

func main() {
	home := flag.String("home", "", "Zielordner der Ablage (HEDDLE_HOME)")
	roster := flag.String("roster", "", "Roster-JSON für eine frische Ablage")
	flag.Parse()
	if *home == "" || *roster == "" {
		fmt.Fprintln(os.Stderr, "seed: -home und -roster fehlen")
		os.Exit(2)
	}
	if err := store.Ensure(*home); err != nil {
		fail(err)
	}
	db, err := store.OpenHome(*home)
	if err != nil {
		fail(err)
	}
	defer db.Close()
	if _, found, err := db.ConfigGet(store.RosterKey); err != nil {
		fail(err)
	} else if found {
		return
	}
	data, err := os.ReadFile(*roster)
	if err != nil {
		fail(err)
	}
	text := strings.TrimSpace(string(data))
	value, err := jsonv.Decode([]byte(text))
	if err != nil || !value.IsObject() {
		fail(fmt.Errorf("%s ist kein Roster-JSON-Objekt", *roster))
	}
	err = db.Locked(func(tx *store.Tx) error {
		_, err := db.ConfigSet(tx, store.RosterKey, text)
		return err
	})
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "seed:", err)
	os.Exit(1)
}
