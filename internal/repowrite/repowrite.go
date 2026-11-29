// Package repowrite schreibt Repo-Dateien und Wissensdateien wie
// fablib.repos: `.fabric/verify.sh`, `.fabric/lessons.md`,
// `.fabric/project.md` und `.fabric/knowledge/`. Jede Schreibung committet
// nur die eigene Datei (`chore(fabric): …`), hängt ein `config`-Ereignis an
// und schreibt Lesemodell und `meta.rev` in derselben Transaktion.
package repowrite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// Error ist ein erwarteter Fehler; die CLI meldet ihn wie `heddle`.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func failf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

// Feste Werte aus fablib/repos.py.
const (
	verifyFile   = "verify.sh"
	lessonsFile  = "lessons.md"
	projectFile  = "project.md"
	knowledgeDir = "knowledge"
	// KnowledgeMax ist die größte erlaubte Wissensdatei (20 MB).
	KnowledgeMax = 20 * 1024 * 1024
)

var files = map[string]string{
	"verify":  verifyFile,
	"lessons": lessonsFile,
	"project": projectFile,
}

var kindLabels = map[string]string{
	"verify":  "Prüfskript",
	"lessons": "Lernnotizen",
	"project": "Steckbrief",
}

// Files sind die erlaubten Repo-Dateien in der Reihenfolge von repos.FILES.
var Files = []string{"verify", "lessons", "project"}

// expandUser entspricht os.path.expanduser für `~` und `~/…`.
func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// absPath entspricht os.path.abspath: absolut und normalisiert, ohne
// Symlinks aufzulösen.
func absPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return absolute
}

// AbsUserPath entspricht `os.path.abspath(os.path.expanduser(wert))`.
func AbsUserPath(raw string) string { return absPath(expandUser(raw)) }

// resolvePath entspricht os.path.realpath: Symlinks werden so weit wie
// möglich aufgelöst, auch wenn der Pfad selbst noch fehlt.
func resolvePath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		if !filepath.IsAbs(resolved) {
			return absPath(resolved)
		}
		return resolved
	}
	missing := []string{}
	current := absPath(path)
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return absPath(path)
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(append([]string{resolved}, missing...)...)
		}
	}
}

// Root entspricht repos._root: geprüfte Git-Wurzel eines Ordners.
func Root(raw string) (string, error) {
	path := AbsUserPath(raw)
	if !isDir(path) {
		return "", failf("Ordner gibt es nicht: %s", path)
	}
	top, ok := reports.GitCheckout(path)
	if !ok {
		return "", failf("„%s“ ist keine Git-Wurzel; .fabric/ gehört in den "+
			"Haupt-Checkout eines Repos", path)
	}
	return top, nil
}

// fabricFolder entspricht repos._fabric_folder: das echte `.fabric`-Verzeichnis;
// ein Symlink wird abgelehnt.
func fabricFolder(top string) (string, error) {
	folder := filepath.Join(top, ".fabric")
	if info, err := os.Lstat(folder); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", failf("%s ist kein echtes Verzeichnis; .fabric muss ein "+
				"Ordner im Repo sein (kein Symlink)", folder)
		}
		return folder, nil
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(folder, 0o755); err != nil {
		return "", err
	}
	return folder, nil
}

// knowledgeFolder entspricht repos._knowledge_folder.
func knowledgeFolder(top string) (string, error) {
	fabric, err := fabricFolder(top)
	if err != nil {
		return "", err
	}
	folder := filepath.Join(fabric, knowledgeDir)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	root := resolvePath(top)
	real := resolvePath(folder)
	if !inside(root, real) {
		return "", failf("%s zeigt nach %s außerhalb von %s; "+
			"Wissensdateien bleiben im Repo", folder, real, root)
	}
	return folder, nil
}

// inside entspricht `os.path.commonpath([root, ziel]) == root`.
func inside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// knowledgeName entspricht repos._knowledge_name.
func knowledgeName(name string) (string, error) {
	value := strings.TrimSpace(name)
	if value == "" {
		return "", failf("Der Name der Wissensdatei darf nicht leer sein")
	}
	if strings.ContainsAny(value, `/\`) {
		return "", failf("Der Name „%s“ darf keine Pfadtrenner enthalten; "+
			"Wissensdateien liegen flach in .fabric/%s/", value, knowledgeDir)
	}
	if strings.Contains(value, "..") {
		return "", failf("Der Name „%s“ darf kein „..“ enthalten", value)
	}
	if strings.HasPrefix(value, ".") {
		return "", failf("Der Name „%s“ darf nicht mit einem Punkt beginnen", value)
	}
	return value, nil
}

// atomicWrite entspricht store.atomic_write: erst in eine temporäre Datei,
// dann mit os.replace an ihren Platz.
func atomicWrite(path, text string, mode os.FileMode) error {
	folder := filepath.Dir(path)
	if folder == "" {
		folder = "."
	}
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	handle, err := os.CreateTemp(folder, ".heddle-*.tmp")
	if err != nil {
		return err
	}
	temporary := handle.Name()
	cleanup := func() {
		handle.Close()
		_ = os.Remove(temporary)
	}
	if _, err := io.WriteString(handle, text); err != nil {
		cleanup()
		return err
	}
	if err := handle.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := handle.Close(); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Chmod(temporary, mode); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

// copyAtomic entspricht dem mkstemp+copyfile+chmod+replace aus
// repos.knowledge_add.
func copyAtomic(source, target string) error {
	folder := filepath.Dir(target)
	handle, err := os.CreateTemp(folder, ".heddle-*.tmp")
	if err != nil {
		return err
	}
	temporary := handle.Name()
	fail := func(err error) error {
		handle.Close()
		_ = os.Remove(temporary)
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return fail(err)
	}
	if _, err := io.Copy(handle, input); err != nil {
		input.Close()
		return fail(err)
	}
	input.Close()
	if err := handle.Close(); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Chmod(temporary, 0o644); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

// writeIndex entspricht index.rebuild am Ende der Transaktion: Lesemodell
// `index` und ein `meta.rev`-Schritt.
func writeIndex(db *store.DB, tx *store.Tx) error {
	return config.RebuildIndex(db, tx)
}

// SetFile entspricht repos.set_file. Die Python-CLI hält die Sperre um den
// ganzen Aufruf, deshalb liegt auch die Prüfung darin.
func SetFile(db *store.DB, raw, kind, text, actor string) (string, error) {
	filename, ok := files[kind]
	if !ok {
		return "", failf("Unbekannte Repo-Datei „%s“; erlaubt: %s", kind, strings.Join(Files, ", "))
	}
	target := ""
	err := db.Locked(func(tx *store.Tx) error {
		top, err := Root(raw)
		if err != nil {
			return err
		}
		folder, err := fabricFolder(top)
		if err != nil {
			return err
		}
		target = filepath.Join(folder, filename)
		root := resolvePath(top)
		if !inside(root, resolvePath(target)) {
			return failf("%s zeigt nach %s außerhalb von %s; "+
				".fabric-Dateien bleiben im Repo", target, resolvePath(target), root)
		}
		mode := os.FileMode(0o644)
		if kind == "verify" {
			mode = 0o755
		}
		if err := atomicWrite(target, text, mode); err != nil {
			return err
		}
		commit(top, target, kindLabels[kind]+" gespeichert")
		rel := ".fabric/" + filepath.Base(target)
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			rel+" in "+top+" gespeichert", ""); err != nil {
			return err
		}
		return writeIndex(db, tx)
	})
	if err != nil {
		return "", err
	}
	return target, nil
}

// KnowledgeAdd entspricht repos.knowledge_add: eine Datei binär und atomar in
// `.fabric/knowledge/` ablegen und committen.
func KnowledgeAdd(db *store.DB, raw, source, name string, force bool, actor string) (string, error) {
	top, err := Root(raw)
	if err != nil {
		return "", err
	}
	source = AbsUserPath(source)
	if !fileExists(source) {
		return "", failf("Quelldatei gibt es nicht oder ist keine Datei: %s", source)
	}
	wanted := name
	if wanted == "" {
		wanted = filepath.Base(source)
	}
	wanted, err = knowledgeName(wanted)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	if size := info.Size(); size > KnowledgeMax {
		return "", failf("„%s“ ist %d Bytes groß; höchstens %d Bytes (20 MB) erlaubt",
			wanted, size, KnowledgeMax)
	}
	folder, err := knowledgeFolder(top)
	if err != nil {
		return "", err
	}
	target := filepath.Join(folder, wanted)
	if lexists(target) {
		if !force {
			return "", failf("„%s“ existiert schon; --force überschreibt", wanted)
		}
		if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(target); err != nil {
				return "", err
			}
		}
	}
	if err := copyAtomic(source, target); err != nil {
		return "", err
	}
	commit(top, target, "Wissensdatei "+wanted+" hinzugefügt")
	err = db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			".fabric/"+knowledgeDir+"/"+wanted+" hinzugefügt", ""); err != nil {
			return err
		}
		return writeIndex(db, tx)
	})
	if err != nil {
		return "", err
	}
	return target, nil
}

// KnowledgeNote entspricht repos.knowledge_note: eine Wissensnotiz als `.md`.
func KnowledgeNote(db *store.DB, raw, name, text, actor string) (string, error) {
	top, err := Root(raw)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(name)
	stem := value
	if strings.HasSuffix(strings.ToLower(value), ".md") {
		stem = value[:len(value)-3]
	}
	stem, err = knowledgeName(stem)
	if err != nil {
		return "", err
	}
	filename := value
	if !strings.HasSuffix(strings.ToLower(value), ".md") {
		filename = stem + ".md"
	}
	folder, err := knowledgeFolder(top)
	if err != nil {
		return "", err
	}
	target := filepath.Join(folder, filename)
	if lexists(target) {
		return "", failf("„%s“ existiert schon", filename)
	}
	if err := atomicWrite(target, text, 0o644); err != nil {
		return "", err
	}
	commit(top, target, "Wissensnotiz "+filename+" angelegt")
	err = db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			".fabric/"+knowledgeDir+"/"+filename+" angelegt", ""); err != nil {
			return err
		}
		return writeIndex(db, tx)
	})
	if err != nil {
		return "", err
	}
	return target, nil
}

// KnowledgeRemove entspricht repos.knowledge_remove: eine Wissensdatei
// löschen und die Löschung committen.
func KnowledgeRemove(db *store.DB, raw, name, actor string) (string, error) {
	top, err := Root(raw)
	if err != nil {
		return "", err
	}
	wanted, err := knowledgeName(name)
	if err != nil {
		return "", err
	}
	folder := filepath.Join(top, ".fabric", knowledgeDir)
	target := filepath.Join(folder, wanted)
	root := resolvePath(top)
	real := resolvePath(target)
	if !inside(root, real) {
		return "", failf("%s zeigt nach %s außerhalb von %s; "+
			"Wissensdateien bleiben im Repo", target, real, root)
	}
	if !fileExists(target) {
		return "", failf("Wissensdatei fehlt: %s", target)
	}
	if err := os.Remove(target); err != nil {
		return "", err
	}
	commit(top, target, "Wissensdatei "+wanted+" entfernt")
	err = db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			".fabric/"+knowledgeDir+"/"+wanted+" entfernt", ""); err != nil {
			return err
		}
		return writeIndex(db, tx)
	})
	if err != nil {
		return "", err
	}
	return target, nil
}

// lexists entspricht os.path.lexists: auch ein hängender Symlink zählt.
func lexists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// isDir entspricht os.path.isdir.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
