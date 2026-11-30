// Lesemodelle und `meta.rev` beim Speichern: store.save schreibt das
// Ticketmodell und erhöht die Revision; `index` schreibt das Indexmodell.
package store_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
)

func readModelTestDB(t *testing.T) *store.DB {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	if err := store.Ensure(home, filepath.Join(home, "roster"), bootstrap.Rebuild); err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("Ablage öffnen: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func readModelText(t *testing.T, db *store.DB, key string) string {
	t.Helper()
	var value string
	if err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", key).Scan(&value); err != nil {
		t.Fatalf("Lesemodell %s: %v", key, err)
	}
	return value
}

func readModelJSON(t *testing.T, db *store.DB, key string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(readModelText(t, db, key)), &value); err != nil {
		t.Fatalf("Lesemodell %s: %v", key, err)
	}
	return value
}

func TestLesemodelleUndRevBeimSpeichern(t *testing.T) {
	db := readModelTestDB(t)
	ticket, err := lifecycle.BlankTicket("T-1", "Rev", "", "", "mensch")
	if err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	err = db.Locked(func(tx *store.Tx) error {
		if err := lifecycle.SaveTicket(db, tx, ticket, false); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{"T-1"})
	})
	if err != nil {
		t.Fatalf("Ticket speichern: %v", err)
	}

	if readModelText(t, db, "index") == "" {
		t.Fatalf("Index-Lesemodell fehlt")
	}
	if readModelText(t, db, "ticket:T-1") == "" {
		t.Fatalf("Ticket-Lesemodell fehlt")
	}
	before, err := db.MetaRevision()
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	err = db.Locked(func(tx *store.Tx) error {
		loaded, err := lifecycle.LoadTicket(db, "T-1")
		if err != nil {
			return err
		}
		loaded.Set("title", "Frisch")
		if err := lifecycle.SaveTicket(db, tx, loaded, false); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{"T-1"})
	})
	if err != nil {
		t.Fatalf("Speichern: %v", err)
	}
	after, err := db.MetaRevision()
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	if after <= before {
		t.Fatalf("Revision blieb bei %d", after)
	}
	if title := readModelJSON(t, db, "ticket:T-1")["title"]; title != "Frisch" {
		t.Fatalf("Ticketmodell-Titel = %v", title)
	}
	before = after

	err = db.Locked(func(tx *store.Tx) error {
		return config.RebuildIndex(db, tx)
	})
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	after, err = db.MetaRevision()
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	if after <= before {
		t.Fatalf("Revision blieb bei %d", after)
	}
	index := readModelJSON(t, db, "index")
	tickets, _ := index["tickets"].([]any)
	if len(tickets) != 1 {
		t.Fatalf("Index-Tickets: %v", index["tickets"])
	}
	entry, _ := tickets[0].(map[string]any)
	if entry["title"] != "Frisch" {
		t.Fatalf("Index-Titel = %v", entry["title"])
	}
}
