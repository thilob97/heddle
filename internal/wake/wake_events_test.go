// Die Ereignisabfragen `count_wakes` und `event_has_text` aus store.py.
package wake

import (
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/store"
)

func wakeTestDB(t *testing.T) *store.DB {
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

func TestEventCountWakesUndHasText(t *testing.T) {
	db := wakeTestDB(t)
	events := []struct {
		at     int64
		kind   string
		ticket string
		target string
		text   string
	}{
		{1000, "wake", "T-1", "zap", "geweckt"},
		{2000, "wake", "T-1", "zap", "geweckt"},
		{3000, "wake", "T-1", "ada", "geweckt"},
		{4000, "wake", "T-2", "zap", "geweckt"},
		{5000, "comment", "T-1", "zap", "geweckt"},
	}
	err := db.Locked(func(tx *store.Tx) error {
		for _, event := range events {
			if err := db.AppendEventAt(tx, event.at, event.kind, event.ticket,
				"test", event.target, event.text, ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Ereignisse: %v", err)
	}

	var counts [4]int
	var has [2]bool
	err = db.Locked(func(tx *store.Tx) error {
		var err error
		if counts[0], err = countWakes(tx, "T-1", "zap", 1500, []string{"geweckt"}); err != nil {
			return err
		}
		if counts[1], err = countWakes(tx, "T-1", "zap", 0, []string{"geweckt"}); err != nil {
			return err
		}
		if counts[2], err = countWakes(tx, "T-1", "ada", 0, []string{"geweckt"}); err != nil {
			return err
		}
		if counts[3], err = countWakes(tx, "T-1", "zap", 0, []string{"gestartet"}); err != nil {
			return err
		}
		if has[0], err = hasText(tx, "T-2", "geweckt"); err != nil {
			return err
		}
		if has[1], err = hasText(tx, "T-3", "geweckt"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Abfragen: %v", err)
	}
	wantCounts := [4]int{1, 2, 1, 0}
	if counts != wantCounts {
		t.Fatalf("Zählungen %v, erwartet %v", counts, wantCounts)
	}
	if !has[0] || has[1] {
		t.Fatalf("hasText = %v", has)
	}
}
