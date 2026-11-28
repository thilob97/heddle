// Tägliche Sicherung wie store._maybe_daily_backup: Vor jedem Schreibvorgang
// unter der Sperre legt die Python-CLI einmal je Tag eine Kopie der Datenbank
// in `<FAB_HOME>/backups` ab und merkt sich den Tag in `meta`. Der Vermerk
// gehört zum Zustand der Datenbank, deshalb schreibt heddle ihn genauso.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/thilob97/heddle/internal/clock"
)

// backupKeep ist die Zahl der aufbewahrten Sicherungen (store.prune_backups).
const backupKeep = 14

var backupNameRE = regexp.MustCompile(`^fabric-(\d{8}-\d{6}-\d{6})(?:-(\d+))?\.db$`)

// BackupsDir ist `<FAB_HOME>/backups` wie store.backups_dir.
func BackupsDir(home string) string { return filepath.Join(home, "backups") }

// maybeDailyBackup entspricht store._maybe_daily_backup. Fehler bleiben
// folgenlos wie in Python: Die Sicherung darf das Schreiben nicht aufhalten.
func (db *DB) maybeDailyBackup() {
	now, err := clock.NowMS()
	if err != nil {
		return
	}
	today := time.UnixMilli(now).Format("2006-01-02")
	var stored sql.NullString
	err = db.SQL.QueryRow("SELECT value FROM meta WHERE key='last_backup_day'").Scan(&stored)
	if err == nil && stored.Valid && stored.String == today {
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	var tickets, events int64
	if err := db.SQL.QueryRow("SELECT COUNT(*) FROM tickets").Scan(&tickets); err != nil {
		return
	}
	if err := db.SQL.QueryRow("SELECT COUNT(*) FROM events").Scan(&events); err != nil {
		return
	}
	if tickets == 0 && events == 0 {
		return
	}
	if err := db.backup(now); err != nil {
		return
	}
	_, _ = db.SQL.Exec(
		"INSERT INTO meta(key,value) VALUES ('last_backup_day',?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", today)
}

// backup entspricht store.backup: konsistente Kopie nach `backups/`, danach
// die ältesten Sicherungen über `backupKeep` hinaus entfernen.
func (db *DB) backup(now int64) error {
	folder := BackupsDir(db.Home)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	stamp := backupStamp(now)
	target := filepath.Join(folder, "fabric-"+stamp+".db")
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			break
		}
		target = filepath.Join(folder, "fabric-"+stamp+"-"+strconv.Itoa(suffix)+".db")
	}
	tmp, err := os.CreateTemp(folder, ".fabric-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	tmp.Close()
	// `VACUUM INTO` verlangt ein noch nicht vorhandenes Ziel.
	if err := os.Remove(tmpName); err != nil {
		return err
	}
	defer os.Remove(tmpName)
	if _, err := db.SQL.Exec("VACUUM INTO ?", tmpName); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	pruneBackups(folder, backupKeep)
	return nil
}

// backupStamp entspricht `strftime("%Y%m%d-%H%M%S-%f")` der lokalen Zeit.
func backupStamp(now int64) string {
	moment := time.UnixMilli(now)
	return moment.Format("20060102-150405") + fmt.Sprintf("-%06d", (now%1000)*1000)
}

// backupFiles entspricht store.backup_files: nur `fabric-*.db`, in
// Erzeugungsreihenfolge (gleicher Stempel: Basis, dann -2, -3, …).
func backupFiles(folder string) []string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	type item struct {
		path  string
		stamp string
		order int
		name  string
	}
	items := []item{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		match := backupNameRE.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		order := 1
		if match[2] != "" {
			order, _ = strconv.Atoi(match[2])
		}
		items = append(items, item{
			path:  filepath.Join(folder, name),
			stamp: match[1],
			order: order,
			name:  name,
		})
	}
	sort.SliceStable(items, func(left, right int) bool {
		if items[left].stamp != items[right].stamp {
			return items[left].stamp < items[right].stamp
		}
		if items[left].order != items[right].order {
			return items[left].order < items[right].order
		}
		return items[left].name < items[right].name
	})
	paths := make([]string, len(items))
	for index, item := range items {
		paths[index] = item.path
	}
	return paths
}

// pruneBackups entspricht store.prune_backups.
func pruneBackups(folder string, keep int) {
	if keep < 0 {
		keep = 0
	}
	files := backupFiles(folder)
	cut := len(files) - keep
	if cut < 0 {
		cut = 0
	}
	for _, old := range files[:cut] {
		_ = os.Remove(old)
	}
}
