package acceptance_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

// knowledgeHead liefert Betreff und Dateiliste des HEAD-Commits.
func knowledgeHead(c *acceptance.Case, repo string) (string, []string) {
	c.T.Helper()
	var lines []string
	for _, line := range strings.Split(c.GitOut(repo, "show", "--name-only", "--format=%s", "HEAD"), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines[0], lines[1:]
}

func knowledgeCount(c *acceptance.Case, repo string) int {
	c.T.Helper()
	count, err := strconv.Atoi(c.GitOut(repo, "rev-list", "--count", "HEAD"))
	if err != nil {
		c.T.Fatalf("rev-list: %v", err)
	}
	return count
}

func knowledgeSource(c *acceptance.Case, name string, content []byte) string {
	c.T.Helper()
	path := filepath.Join(c.Tmp, "quellen", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		c.T.Fatalf("Quellordner: %v", err)
	}
	if err := os.WriteFile(path, content, 0o666); err != nil {
		c.T.Fatalf("Quelldatei: %v", err)
	}
	return path
}

func knowledgeTarget(repo, name string) string {
	return filepath.Join(repo, ".fabric", "knowledge", name)
}

func knowledgeLexists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestKnowledge_add_kopiert_binaer_und_committet_genau_die_datei(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	content := []byte("%PDF-1.4\nNi\xc3\x9f\n\x00\x01\x02")
	source := knowledgeSource(c, "x.pdf", content)
	before := knowledgeCount(c, repo)

	result := c.OK("knowledge", "add", repo, source, "--from", "mensch")
	target := knowledgeTarget(repo, "x.pdf")
	c.Contains(result.Stdout, target)
	got, err := os.ReadFile(target)
	if err != nil {
		c.T.Fatalf("Ziel: %v", err)
	}
	c.Equal(content, got)
	c.Equal(before+1, knowledgeCount(c, repo))
	subject, files := knowledgeHead(c, repo)
	c.Equal("chore(fabric): Wissensdatei x.pdf hinzugefügt", subject)
	c.Equal([]string{".fabric/knowledge/x.pdf"}, files)
}

func TestKnowledge_list_zeigt_name_groesse_und_typ_in_text_und_json(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	source := knowledgeSource(c, "x.pdf", []byte("1234567890"))
	c.OK("knowledge", "add", repo, source, "--from", "mensch")
	c.OK("knowledge", "note", repo, "notiz", "--text", "Kurz.\n", "--from", "mensch")

	text := c.OK("knowledge", "list", repo).Stdout
	c.Contains(text, "x.pdf · 10 · PDF")
	c.Contains(text, "notiz.md · 6 · Notiz")
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("knowledge", "list", repo, "--json"))
	c.Equal(2, len(rows))
	c.Equal("notiz.md", acceptance.Str(rows[0], "name"))
	c.Equal(6, acceptance.Int(rows[0], "size"))
	c.Equal("Notiz", acceptance.Str(rows[0], "kind"))
	c.Equal("x.pdf", acceptance.Str(rows[1], "name"))
	c.Equal(10, acceptance.Int(rows[1], "size"))
	c.Equal("PDF", acceptance.Str(rows[1], "kind"))
}

func TestKnowledge_note_legt_md_an_und_committet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	before := knowledgeCount(c, repo)
	result := c.OK("knowledge", "note", repo, "handbuch",
		"--text", "Inhalt der Notiz.\n", "--from", "mensch")
	target := knowledgeTarget(repo, "handbuch.md")
	c.Contains(result.Stdout, target)
	c.Equal("Inhalt der Notiz.\n", c.ReadFile(target))
	c.Equal(before+1, knowledgeCount(c, repo))
	subject, files := knowledgeHead(c, repo)
	c.Equal("chore(fabric): Wissensnotiz handbuch.md angelegt", subject)
	c.Equal([]string{".fabric/knowledge/handbuch.md"}, files)
}

func TestKnowledge_rm_loescht_und_committet(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	source := knowledgeSource(c, "x.pdf", []byte("%PDF-1.4\nHallo\n"))
	c.OK("knowledge", "add", repo, source, "--from", "mensch")
	before := knowledgeCount(c, repo)

	result := c.OK("knowledge", "rm", repo, "x.pdf", "--from", "mensch")
	c.Contains(result.Stdout, "x.pdf")
	c.False(acceptance.Exists(knowledgeTarget(repo, "x.pdf")), "Datei blieb")
	c.Equal(before+1, knowledgeCount(c, repo))
	subject, files := knowledgeHead(c, repo)
	c.Equal("chore(fabric): Wissensdatei x.pdf entfernt", subject)
	c.Equal([]string{".fabric/knowledge/x.pdf"}, files)
	c.Contains(c.GitOut(repo, "show", "--name-status", "--format=", "HEAD"),
		"D\t.fabric/knowledge/x.pdf")
}

func TestKnowledge_namen_mit_schraegstrich_punktpunkt_und_fuehrendem_punkt_werden_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	source := knowledgeSource(c, "x.pdf", []byte("%PDF-1.4\nHallo\n"))
	before := knowledgeCount(c, repo)
	for _, name := range []string{"a/b.pdf", "a..pdf", ".geheim"} {
		result := c.Run("knowledge", "add", repo, source, "--name", name, "--from", "mensch")
		c.NotEqual(0, result.Code)
		c.Contains(result.Stderr, "Name")
		c.False(knowledgeLexists(knowledgeTarget(repo, name)), "Datei existiert: %s", name)
	}
	c.Equal(before, knowledgeCount(c, repo))
}

func TestKnowledge_zu_grosse_datei_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	source := knowledgeSource(c, "gross.bin", nil)
	handle, err := os.OpenFile(source, os.O_WRONLY, 0o666)
	if err != nil {
		c.T.Fatalf("Quelldatei: %v", err)
	}
	if err := handle.Truncate(20*1024*1024 + 1); err != nil {
		handle.Close()
		c.T.Fatalf("Truncate: %v", err)
	}
	handle.Close()
	before := knowledgeCount(c, repo)
	result := c.Run("knowledge", "add", repo, source, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "20 MB")
	c.False(knowledgeLexists(knowledgeTarget(repo, "gross.bin")), "Datei existiert")
	c.Equal(before, knowledgeCount(c, repo))
}

func TestKnowledge_vorhandener_name_ohne_force_bleibt_unveraendert_und_force_ueberschreibt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	first := knowledgeSource(c, "x.pdf", []byte("eins\n"))
	c.OK("knowledge", "add", repo, first, "--from", "mensch")
	before := knowledgeCount(c, repo)
	second := knowledgeSource(c, "neu.pdf", []byte("zwei\n"))
	target := knowledgeTarget(repo, "x.pdf")

	result := c.Run("knowledge", "add", repo, second, "--name", "x.pdf", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "existiert schon; --force überschreibt")
	got, err := os.ReadFile(target)
	if err != nil {
		c.T.Fatalf("Ziel: %v", err)
	}
	c.Equal([]byte("eins\n"), got)
	c.Equal(before, knowledgeCount(c, repo))

	c.OK("knowledge", "add", repo, second, "--name", "x.pdf", "--force", "--from", "mensch")
	got, err = os.ReadFile(target)
	if err != nil {
		c.T.Fatalf("Ziel: %v", err)
	}
	c.Equal([]byte("zwei\n"), got)
	c.Equal(before+1, knowledgeCount(c, repo))
	subject, files := knowledgeHead(c, repo)
	c.Equal("chore(fabric): Wissensdatei x.pdf hinzugefügt", subject)
	c.Equal([]string{".fabric/knowledge/x.pdf"}, files)
}

func TestKnowledge_name_setzt_den_zielnamen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	source := knowledgeSource(c, "original.bin", []byte("inhalt"))
	c.OK("knowledge", "add", repo, source, "--name", "ziel.dat", "--from", "mensch")
	c.True(acceptance.Exists(knowledgeTarget(repo, "ziel.dat")), "Ziel fehlt")
	c.False(acceptance.Exists(knowledgeTarget(repo, "original.bin")), "Original blieb")
}
