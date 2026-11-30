// Bild-Anhänge: Bytes in der Datenbank, Cache-Datei unter `$HEDDLE_HOME`; das
// Lesemodell nennt den absoluten Pfad.
package lifecycle

import (
	"database/sql"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// attachmentSuffixes sind die erlaubten Bildendungen in fester Reihenfolge.
var attachmentSuffixes = []string{".png", ".jpg", ".jpeg", ".gif", ".webp"}

// imageMimeTypes ordnet den erlaubten Bildendungen ihren Typ zu. Der Wert
// dient als Rückfall, wenn mime.TypeByExtension nichts kennt.
var imageMimeTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// attachmentMime liefert den Medientyp eines Anhangs. Nur die erlaubten
// Bildendungen sind bekannt; alles andere ist application/octet-stream.
func attachmentMime(name string) string {
	suffix := strings.ToLower(filepath.Ext(name))
	fallback, ok := imageMimeTypes[suffix]
	if !ok {
		return "application/octet-stream"
	}
	if detected := mime.TypeByExtension(suffix); detected != "" {
		return detected
	}
	return fallback
}

// attachmentModels liefert die Anhänge eines Tickets als Lesemodell und
// materialisiert auf Wunsch die Cache-Dateien.
func attachmentModels(db *store.DB, tid string, materialize bool) (jsonv.Array, error) {
	rows, err := db.AttachmentBlobRows(tid)
	if err != nil {
		return nil, err
	}
	models := jsonv.Array{}
	for _, row := range rows {
		display := "None"
		if row.Name.Valid {
			display = row.Name.String
		}
		mime := row.Mime.String
		if !row.Mime.Valid || row.Mime.String == "" {
			if !row.Name.Valid {
				// Ohne Namen lässt sich kein Typ ableiten.
				mime = "application/octet-stream"
			} else {
				mime = attachmentMime(display)
			}
		}
		rel := db.AttachmentCachePath(tid, row.Position, display)
		if materialize {
			rel, err = materializeAttachment(db, tid, row.Position, display, row.Data)
			if err != nil {
				return nil, err
			}
		}
		models = append(models, jsonv.New().
			Set("name", nullableString(row.Name)).
			Set("position", row.Position).
			Set("path", rel).
			Set("cache_path", rel).
			Set("at", nullableInt(row.At)).
			Set("mime", mime))
	}
	return models, nil
}

// materializeAttachment schreibt eine fehlende Cache-Datei und liefert den
// vorhandenen Pfad.
func materializeAttachment(db *store.DB, tid string, position int64, name string, data []byte) (string, error) {
	rel := db.AttachmentCachePath(tid, position, name)
	if data == nil {
		return rel, nil
	}
	path := db.AttachmentCacheAbs(tid, position, name)
	if info, err := os.Stat(path); err == nil && info.Size() == int64(len(data)) {
		return rel, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		return "", err
	}
	return rel, nil
}

// nullableString bildet eine NULL-fähige Textspalte als Wert oder null ab.
func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// nullableInt bildet eine NULL-fähige Ganzzahlspalte als Wert oder null ab.
func nullableInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

// attachmentName leitet aus dem Quelldateinamen den Anhangsnamen ab; nur
// erlaubte Bildendungen sind zulässig.
func attachmentName(source string) (string, error) {
	suffix := strings.ToLower(filepath.Ext(source))
	_, allowed := imageMimeTypes[suffix]
	if !allowed {
		return "", failf("Nur Bilder als Anhang: erlaubt sind %s",
			strings.Join(attachmentSuffixes, ", "))
	}
	base := filepath.Base(source)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	slug, err := slugify(stem, 60)
	if err != nil {
		return "", err
	}
	// Bei leerem Rumpf fällt slugify auf „ticket“ zurück; Anhänge heißen dann „bild“.
	if slug == "ticket" && strings.ToLower(strings.TrimSpace(stem)) != "ticket" {
		slug = "bild"
	}
	return slug + suffix, nil
}

// slugify bildet aus einem Namen einen ASCII-Dateinamen. Umlaute werden
// ersetzt; alle übrigen Zeichen außerhalb von ASCII sind ein Fehler.
func slugify(text string, limit int) (string, error) {
	value := strings.ToLower(text)
	value = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(value)
	for _, runeValue := range value {
		if runeValue > 0x7f {
			return "", failf("Anhangsname enthält ein Zeichen außerhalb von ASCII: %s", text)
		}
	}
	var out strings.Builder
	dash := false
	for _, runeValue := range value {
		if runeValue >= 'a' && runeValue <= 'z' || runeValue >= '0' && runeValue <= '9' {
			if dash && out.Len() > 0 {
				out.WriteByte('-')
			}
			dash = false
			out.WriteRune(runeValue)
			continue
		}
		dash = true
	}
	slug := out.String()
	if len(slug) > limit {
		slug = slug[:limit]
	}
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "ticket", nil
	}
	return slug, nil
}

// attachmentAdd speichert einen Anhang mit Dedupe und eindeutigem Namen.
func attachmentAdd(db *store.DB, tx *store.Tx, tid, source, wanted string, dedupe bool) (string, string, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return "", "", failf("Datei ist nicht lesbar: %s", source)
	}
	if dedupe {
		position, name, found, err := db.AttachmentByData(tx, tid, data)
		if err != nil {
			return "", "", err
		}
		if found {
			rel, err := materializeAttachment(db, tid, position, name, data)
			return name, rel, err
		}
	}
	name, err := uniqueAttachmentName(db, tx, tid, wanted)
	if err != nil {
		return "", "", err
	}
	position, err := db.NextAttachmentPosition(tx, tid)
	if err != nil {
		return "", "", err
	}
	rel := db.AttachmentCachePath(tid, position, name)
	at, err := clock.NowMS()
	if err != nil {
		return "", "", err
	}
	mime := attachmentMime(name)
	if err := db.InsertAttachment(tx, tid, position, name, rel, at, data, mime); err != nil {
		return "", "", err
	}
	return name, rel, nil
}

// uniqueAttachmentName wählt einen im Ticket noch freien Namen.
func uniqueAttachmentName(db *store.DB, tx *store.Tx, tid, wanted string) (string, error) {
	if wanted == "" {
		wanted = "bild"
	}
	stem, suffix := splitExtension(wanted)
	name := wanted
	for counter := 2; ; counter++ {
		used, err := db.AttachmentNameUsed(tx, tid, name)
		if err != nil {
			return "", err
		}
		if !used {
			return name, nil
		}
		name = stem + "-" + strconv.Itoa(counter) + suffix
	}
}

// splitExtension trennt einen Dateinamen in Rumpf und Endung.
func splitExtension(name string) (string, string) {
	index := strings.LastIndex(name, ".")
	if index <= 0 {
		return name, ""
	}
	return name[:index], name[index:]
}

// BlankTicket baut ein leeres Ticket für Aufrufer außerhalb dieses Pakets
// (Workflow-Engine).
func BlankTicket(tid, title, body, repo, createdBy string) (*jsonv.Object, error) {
	return blankTicket(tid, title, body, repo, createdBy)
}

// AddAttachment speichert einen Anhang samt Cache und Lesemodell: mit
// `dedupe` wird eine vorhandene Datei mit gleichen Bytes wiederverwendet.
func AddAttachment(db *store.DB, tid, source, wanted string, dedupe bool) (string, string, error) {
	name := ""
	rel := ""
	err := db.Locked(func(tx *store.Tx) error {
		var err error
		name, rel, err = attachmentAdd(db, tx, tid, source, wanted, dedupe)
		if err != nil {
			return err
		}
		return finish(db, tx, []string{tid})
	})
	return name, rel, err
}
