// `backup`: eine Sicherung anlegen, ihre Datei und die aufbewahrten
// Sicherungen melden.
package ops

import (
	"errors"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Backup legt eine Sicherung an und liefert Pfad und Aufbewahrungsliste.
func Backup(db *store.DB) (string, []string, error) {
	path, err := db.BackupNow()
	if err != nil {
		return "", nil, err
	}
	if path == "" {
		return "", nil, errors.New("Keine Datenbank vorhanden; vorher `heddle migrate` ausführen")
	}
	return path, store.BackupFiles(db.Home), nil
}

// BackupPayload entspricht `{"path": …, "retained": …, "backups": …}`.
func BackupPayload(path string, files []string) *jsonv.Object {
	backups := make(jsonv.Array, 0, len(files))
	for _, file := range files {
		backups = append(backups, file)
	}
	return jsonv.New().
		Set("path", path).
		Set("retained", len(files)).
		Set("backups", backups)
}
