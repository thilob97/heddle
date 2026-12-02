package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

func testStore(t *testing.T) *store.DB {
	t.Helper()
	home := t.TempDir()
	if err := store.Ensure(home); err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("öffnen: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func writeModels(t *testing.T, db *store.DB, values map[string]string) {
	t.Helper()
	err := db.Locked(func(tx *store.Tx) error {
		for key, value := range values {
			if err := db.WriteReadModel(tx, key, value); err != nil {
				return err
			}
		}
		_, err := db.BumpRev(tx)
		return err
	})
	if err != nil {
		t.Fatalf("Lesemodelle: %v", err)
	}
}

func TestStoreSourceLiestLesemodelle(t *testing.T) {
	db := testStore(t)
	writeModels(t, db, map[string]string{
		"index":      indexFixture,
		"ticket:T-1": `{"id":"T-1","title":"A","status":"review","body":"Text","comments":[{"at":1,"author":"ada","text":"Gut"}]}`,
	})
	source := NewStoreSource(db)
	snapshot, err := source.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if snapshot.Rev != 1 {
		t.Fatalf("Rev = %d", snapshot.Rev)
	}
	if len(snapshot.Index.Tickets) != 2 {
		t.Fatalf("Tickets = %+v", snapshot.Index.Tickets)
	}
	ticket, err := source.LoadTicket(context.Background(), "T-1")
	if err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	if ticket.Title != "A" || len(ticket.Comments) != 1 {
		t.Fatalf("Ticket = %+v", ticket)
	}
	if _, err := source.LoadTicket(context.Background(), "T-9"); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("fehlendes Ticket = %v", err)
	}
}

func TestStoreSourceOhneIndex(t *testing.T) {
	db := testStore(t)
	source := NewStoreSource(db)
	snapshot, err := source.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if snapshot.Rev != 0 || len(snapshot.Index.Tickets) != 0 {
		t.Fatalf("Snapshot = %+v", snapshot)
	}
}

func TestStoreSourceMeldetKaputtesJSON(t *testing.T) {
	db := testStore(t)
	writeModels(t, db, map[string]string{"index": "{kaputt"})
	source := NewStoreSource(db)
	if _, err := source.Load(context.Background()); err == nil {
		t.Fatal("kaputtes Index-JSON blieb unbemerkt")
	}
}
