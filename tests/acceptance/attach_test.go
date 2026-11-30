package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

// attachSource legt eine Bilddatei an und liefert ihren Pfad.
func attachSource(c *acc.Case, name string, data []byte) string {
	path := filepath.Join(c.Tmp, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		c.T.Fatalf("Ordner: %v", err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		c.T.Fatalf("schreibe %s: %v", path, err)
	}
	return path
}

func attachCache(c *acc.Case, tid, name string) string {
	return filepath.Join(c.Home, "cache", "attachments", tid, name)
}

func attachDirNames(c *acc.Case, folder string) []string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		c.T.Fatalf("lese %s: %v", folder, err)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

func TestAttach_kopiert_verlinkt_body_und_show(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Mit Bild")
	source := attachSource(c, "bild.png", []byte("\x89PNG-eins"))
	result := c.OK("attach", tid, source)
	reference := "![bild.png](" + filepath.Join(c.Home, "cache", "attachments", tid, "1-bild.png") + ")"
	c.Equal(reference, strings.TrimSpace(result.Stdout))
	target := attachCache(c, tid, "1-bild.png")
	c.True(acc.Exists(target), "Cache-Datei fehlt: %s", target)
	expected, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("lese Quelle: %v", err)
	}
	actual, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("lese Ziel: %v", err)
	}
	c.Equal(expected, actual)
	ticket := c.TicketModel(tid)
	c.Contains(acc.Str(ticket, "body"), reference)
	c.True(strings.HasSuffix(acc.Str(ticket, "body"), "\n"), "Body endet nicht mit Zeilenumbruch")
	c.Equal(1, len(acc.Objs(ticket, "attachments")))
	entry := acc.Objs(ticket, "attachments")[0]
	c.Equal("bild.png", acc.Str(entry, "name"))
	c.Equal(strings.TrimSuffix(strings.Split(reference, "](")[1], ")"), acc.Str(entry, "cache_path"))
	c.True(acc.Int(entry, "at") > 0, "at fehlt: %v", entry["at"])
	c.Equal("image/png", acc.Str(entry, "mime"))
	show := c.OK("show", tid).Stdout
	c.Contains(show, "## Anhänge")
	c.Contains(show, reference)
}

func TestAttach_no_edit_laesst_body_stehen_zeigt_aber_an(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Ohne Link")
	before := acc.Str(c.TicketModel(tid), "body")
	source := attachSource(c, "ohne-link.png", []byte("\x89PNG\r\n\x1a\n"))
	result := c.OK("attach", tid, source, "--no-edit")
	reference := "![ohne-link.png](" + c.Attachment(tid, "1-ohne-link.png") + ")"
	c.Equal(reference, strings.TrimSpace(result.Stdout))
	c.Equal(before, acc.Str(c.TicketModel(tid), "body"))
	c.Equal(1, len(acc.Objs(c.TicketModel(tid), "attachments")))
	show := c.OK("show", tid).Stdout
	c.Contains(show, "## Anhänge")
	c.Contains(show, reference)
}

func TestAttach_lehnt_falsche_endung_und_fehlende_datei_ab(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Fehler")
	textFile := attachSource(c, "notiz.txt", []byte("kein bild"))
	result := c.Fail("attach", tid, textFile)
	c.Contains(result.Stderr, "Fehler:")
	c.Contains(result.Stderr, ".png")
	c.Contains(result.Stderr, ".webp")
	result = c.Fail("attach", tid, filepath.Join(c.Tmp, "fehlt.png"))
	c.Contains(result.Stderr, "gibt es nicht")
}

func TestAttach_unbekanntes_ticket_ist_ein_fehler(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	source := attachSource(c, "bild.png", []byte("\x89PNG\r\n\x1a\n"))
	result := c.Fail("attach", "T-99", source)
	c.Contains(result.Stderr, "Fehler:")
	c.Contains(result.Stderr, "T-99")
}

func TestAttach_name_wird_bereinigt_und_endung_klein(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Namen")
	source := attachSource(c, "Mein Foto.PNG", []byte("\x89PNG\r\n\x1a\n"))
	result := c.OK("attach", tid, source)
	reference := "![mein-foto.png](" + c.Attachment(tid, "1-mein-foto.png") + ")"
	c.Equal(reference, strings.TrimSpace(result.Stdout))
	c.True(acc.Exists(attachCache(c, tid, "1-mein-foto.png")), "Cache-Datei fehlt")
}

func TestAttach_gleicher_inhalt_wird_wiederverwendet(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Gleich")
	source := attachSource(c, "gleich.png", []byte("immer-dasselbe"))
	first := strings.TrimSpace(c.OK("attach", tid, source).Stdout)
	second := strings.TrimSpace(c.OK("attach", tid, source).Stdout)
	c.Equal(first, second)
	folder := filepath.Join(c.Home, "cache", "attachments", tid)
	c.Equal([]string{"1-gleich.png"}, attachDirNames(c, folder))
	c.Equal(1, len(acc.Objs(c.TicketModel(tid), "attachments")))
}

func TestAttach_anderer_inhalt_bekommt_nummer(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Anders")
	firstSource := attachSource(c, filepath.Join("eins", "bild.png"), []byte("eins"))
	secondSource := attachSource(c, filepath.Join("zwei", "bild.png"), []byte("zwei"))
	first := strings.TrimSpace(c.OK("attach", tid, firstSource).Stdout)
	second := strings.TrimSpace(c.OK("attach", tid, secondSource).Stdout)
	c.Contains(first, "1-bild.png")
	c.Equal("![bild-2.png]("+c.Attachment(tid, "2-bild-2.png")+")", second)
	folder := filepath.Join(c.Home, "cache", "attachments", tid)
	c.Equal([]string{"1-bild.png", "2-bild-2.png"}, attachDirNames(c, folder))
	c.Equal(2, len(acc.Objs(c.TicketModel(tid), "attachments")))
}

func TestAttach_bytes_stehen_in_der_datenbank(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Blob")
	source := attachSource(c, "blob.png", []byte("\x89PNG-blob"))
	c.OK("attach", tid, source)
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	var data []byte
	var mime string
	if err := db.SQL.QueryRow("SELECT data,mime FROM attachments WHERE ticket=?", tid).Scan(&data, &mime); err != nil {
		t.Fatalf("Anhang lesen: %v", err)
	}
	c.Equal([]byte("\x89PNG-blob"), data)
	c.Equal("image/png", mime)
}

func TestAttach_einstellung_steuert_cache_ort(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	cache := filepath.Join(c.Tmp, "eigener-cache")
	c.OK("settings", "set", "attachment_cache", cache, "--from", "mensch")
	tid := c.New("Cache")
	source := attachSource(c, "bild.png", []byte("\x89PNG-cache"))
	reference := strings.TrimSpace(c.OK("attach", tid, source).Stdout)
	c.Equal("![bild.png]("+filepath.Join(cache, tid, "1-bild.png")+")", reference)
	c.True(acc.Exists(filepath.Join(cache, tid, "1-bild.png")), "Cache-Datei fehlt")
	c.Equal(filepath.Join(cache, tid, "1-bild.png"),
		acc.Str(acc.Objs(c.TicketModel(tid), "attachments")[0], "path"))
}

func TestAttach_umstellen_zieht_vorhandene_anhaenge_um(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Umzug")
	source := attachSource(c, "alt.png", []byte("\x89PNG-umzug"))
	c.OK("attach", tid, source)
	cache := filepath.Join(c.Tmp, "neuer-cache")
	c.OK("settings", "set", "attachment_cache", cache, "--from", "mensch")
	moved := filepath.Join(cache, tid, "1-alt.png")
	c.Equal(moved, acc.Str(acc.Objs(c.TicketModel(tid), "attachments")[0], "path"))
	data, err := os.ReadFile(moved)
	if err != nil {
		t.Fatalf("lese %s: %v", moved, err)
	}
	c.Equal([]byte("\x89PNG-umzug"), data)
}

func TestAttach_relativer_pfad_ist_ein_fehler(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.Fail("settings", "set", "attachment_cache", "relativ/cache", "--from", "mensch")
	c.Contains(result.Stderr, "absoluter Pfad")
}
