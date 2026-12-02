// Datenzugriff der Oberfläche. Gelesen wird ausschließlich aus den
// Lesemodellen der Ablage, ohne Sperre und ohne Schreibzugriff.
package tui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/thilob97/heddle/internal/store"
)

// ErrTicketNotFound meldet ein fehlendes Ticket-Lesemodell.
var ErrTicketNotFound = errors.New("Ticket nicht gefunden")

// Snapshot ist ein gelesener Stand von `index` samt Revision.
type Snapshot struct {
	Index Index
	Rev   int64
}

// Source liefert Lesemodelle und die Revision der Ablage.
type Source interface {
	Load(ctx context.Context) (Snapshot, error)
	Rev(ctx context.Context) (int64, error)
	LoadTicket(ctx context.Context, id string) (*TicketDetail, error)
	Close() error
}

// StoreSource liest aus einer geöffneten heddle-Datenbank. Die Verbindung
// gehört dem Aufrufer; Close schließt sie.
type StoreSource struct {
	db *store.DB
}

// NewStoreSource bindet eine offene Datenbank.
func NewStoreSource(db *store.DB) *StoreSource { return &StoreSource{db: db} }

// DB liefert die zugrunde liegende Ablage (für spätere Ansichten, die
// vorhandene Lesefunktionen direkt aufrufen).
func (s *StoreSource) DB() *store.DB { return s.db }

// Load liest `read_models.index` und `meta.rev` in einem Zug. Eine frische
// Ablage ohne Index ergibt einen leeren Stand statt eines Fehlers.
func (s *StoreSource) Load(ctx context.Context) (Snapshot, error) {
	snapshot := Snapshot{}
	rev, err := s.Rev(ctx)
	if err != nil {
		return snapshot, err
	}
	snapshot.Rev = rev

	var text string
	err = s.db.SQL.QueryRowContext(ctx,
		"SELECT value FROM read_models WHERE key=?", store.ReadModelKeyIndex).Scan(&text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return snapshot, nil
	case err != nil:
		return snapshot, fmt.Errorf("Index-Lesemodell: %w", err)
	}
	if err := json.Unmarshal([]byte(text), &snapshot.Index); err != nil {
		return snapshot, fmt.Errorf("Index-Lesemodell ist kein gültiges JSON: %w", err)
	}
	return snapshot, nil
}

// Rev liest `meta.rev`.
func (s *StoreSource) Rev(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.db.MetaRevision()
}

// LoadTicket liest das Lesemodell `ticket:<id>`.
func (s *StoreSource) LoadTicket(ctx context.Context, id string) (*TicketDetail, error) {
	var text string
	err := s.db.SQL.QueryRowContext(ctx,
		"SELECT value FROM read_models WHERE key=?", "ticket:"+id).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTicketNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("Ticket-Lesemodell %s: %w", id, err)
	}
	var ticket TicketDetail
	if err := json.Unmarshal([]byte(text), &ticket); err != nil {
		return nil, fmt.Errorf("Ticket-Lesemodell %s ist kein gültiges JSON: %w", id, err)
	}
	return &ticket, nil
}

// Close schließt die Datenbankverbindung.
func (s *StoreSource) Close() error { return s.db.Close() }
