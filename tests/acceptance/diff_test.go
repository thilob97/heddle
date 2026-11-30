package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

// diffChanges legt ein verteiltes Ticket mit drei Commits an.
func diffChanges(c *acceptance.Case) (repo, tid, worktree string) {
	c.T.Helper()
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "inhalt\n")
	c.CommitIn(worktree, "zweite.txt", "eins\nzwei\n")
	c.CommitIn(worktree, "README.md", "geändert\n")
	return repo, tid, worktree
}

func TestDiff_json_dateien_commits_und_head(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, worktree := diffChanges(c)
	ticket := c.Ticket(tid)
	data := acceptance.DecodeJSON[map[string]any](c, c.OK("diff", tid, "--json"))
	c.Equal(tid, acceptance.Str(data, "id"))
	c.Equal("main", acceptance.Str(data, "base"))
	c.Equal(acceptance.Str(ticket, "branch"), acceptance.Str(data, "branch"))
	c.Equal(c.GitOut(worktree, "rev-parse", "HEAD"), acceptance.Str(data, "head"))
	c.Equal(40, len(acceptance.Str(data, "head")))
	c.Equal(c.GitOut(repo, "merge-base", "main", acceptance.Str(ticket, "branch")),
		acceptance.Str(data, "merge_base"))

	files := map[string]map[string]any{}
	for _, item := range acceptance.Objs(data, "files") {
		files[acceptance.Str(item, "path")] = item
	}
	c.Equal(1, acceptance.Int(files["aenderung.txt"], "added"))
	c.Equal(0, acceptance.Int(files["aenderung.txt"], "deleted"))
	c.False(acceptance.Bool(files["aenderung.txt"], "binary"), "aenderung.txt binär")
	c.Equal(2, acceptance.Int(files["zweite.txt"], "added"))
	c.Equal(0, acceptance.Int(files["zweite.txt"], "deleted"))
	c.Equal(1, acceptance.Int(files["README.md"], "added"))
	c.Equal(1, acceptance.Int(files["README.md"], "deleted"))
	c.False(acceptance.Bool(files["README.md"], "binary"), "README.md binär")

	commits := acceptance.Objs(data, "commits")
	c.Equal(3, len(commits))
	var subjects []string
	for _, commit := range commits {
		subjects = append(subjects, acceptance.Str(commit, "subject"))
	}
	c.Equal([]string{
		"ändere README.md",
		"ändere zweite.txt",
		"ändere aenderung.txt",
	}, subjects)
	for _, commit := range commits {
		c.Equal(40, len(acceptance.Str(commit, "hash")))
		c.True(acceptance.Str(commit, "short") != "", "short fehlt")
		c.Equal("Test", acceptance.Str(commit, "author"))
		c.True(acceptance.Get(commit, "at") != nil, "at fehlt")
	}
}

func TestDiff_anhang_erscheint_als_nachweis(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := diffChanges(c)
	source := c.Path("bild.png")
	if err := os.WriteFile(source, []byte("png-anhang"), 0o666); err != nil {
		c.T.Fatalf("Anhang: %v", err)
	}
	c.OK("attach", tid, source, "--no-edit")
	c.AddEvents([]acceptance.EventSeed{{
		Kind: "handover", Ticket: tid,
		Text: "Siehe data/fabric/attachments/" + tid + "/bild.png",
	}})

	data := acceptance.DecodeJSON[map[string]any](c, c.OK("diff", tid, "--json"))
	proofs := []map[string]any{}
	for _, item := range acceptance.Objs(data, "proofs") {
		if acceptance.Str(item, "kind") == "attachment" {
			proofs = append(proofs, item)
		}
	}
	c.Equal(1, len(proofs))
	var same int
	for _, item := range acceptance.Objs(data, "proofs") {
		if acceptance.Str(item, "path") == acceptance.Str(proofs[0], "path") {
			same++
		}
	}
	c.Equal(1, same)
	proof := proofs[0]
	c.Equal("bild.png", acceptance.Str(proof, "name"))
	c.True(acceptance.Bool(proof, "image"), "kein Bild")
	c.True(acceptance.Bool(proof, "exists"), "fehlt")
	path := acceptance.Str(proof, "path")
	c.True(filepath.IsAbs(path), "Pfad nicht absolut: %s", path)
	c.True(strings.HasSuffix(path,
		filepath.Join("cache", "attachments", tid, "1-bild.png")), "Pfad: %s", path)
}

func TestDiff_handover_nennt_bild_und_datei(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := diffChanges(c)
	folder := filepath.Join(worktree, "docs")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		c.T.Fatalf("docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(folder, "beweis.png"),
		[]byte("\x89PNG\r\n\x1a\nbeweis"), 0o666); err != nil {
		c.T.Fatalf("Bild: %v", err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "neu.js"),
		[]byte("export const neu = true;\n"), 0o666); err != nil {
		c.T.Fatalf("neu.js: %v", err)
	}
	c.AddEvents([]acceptance.EventSeed{{
		Kind: "handover", Ticket: tid,
		Text: "Beweis: docs/beweis.png und mods/fabric/main.js, neu.js",
	}})

	data := acceptance.DecodeJSON[map[string]any](c, c.OK("diff", tid, "--json"))
	proofs := map[string]map[string]any{}
	for _, item := range acceptance.Objs(data, "proofs") {
		if acceptance.Str(item, "kind") == "handover" {
			proofs[acceptance.Str(item, "name")] = item
		}
	}
	for _, name := range []string{"beweis.png", "main.js", "neu.js"} {
		c.True(proofs[name] != nil, "Nachweis fehlt: %s", name)
	}
	c.True(acceptance.Bool(proofs["neu.js"], "exists"), "neu.js fehlt")
	image := proofs["beweis.png"]
	c.True(acceptance.Bool(image, "image"), "kein Bild")
	c.True(acceptance.Bool(image, "exists"), "Bild fehlt")
	path := acceptance.Str(image, "path")
	c.True(filepath.IsAbs(path), "Pfad nicht absolut")
	c.True(strings.HasSuffix(path, filepath.Join("docs", "beweis.png")), "Pfad: %s", path)
	c.Equal(filepath.Join(worktree, "docs", "beweis.png"), path)
	code := proofs["main.js"]
	c.False(acceptance.Bool(code, "image"), "main.js als Bild")
	c.False(acceptance.Bool(code, "exists"), "main.js existiert")
	c.Equal("mods/fabric/main.js", acceptance.Str(code, "path"))
}

func TestDiff_file_zeigt_nur_diese_datei(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := diffChanges(c)
	ticket := c.Ticket(tid)
	plain := c.OK("diff", tid, "--file", "README.md")
	expected := c.GitOut(repo, "diff", "--no-color", "--no-ext-diff",
		"main..."+acceptance.Str(ticket, "branch"), "--", "README.md")
	c.Equal(expected+"\n", plain.Stdout)
	c.Contains(plain.Stdout, "-start")
	c.Contains(plain.Stdout, "+geändert")

	packed := acceptance.DecodeJSON[map[string]any](c,
		c.OK("diff", tid, "--json", "--file", "README.md"))
	c.Equal("README.md", acceptance.Str(packed, "path"))
	c.Equal(expected+"\n", acceptance.Str(packed, "diff"))
}

func TestDiff_ticket_ohne_basis_meldet_fehler(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Ohne Disposition")
	result := c.Run("diff", tid, "--json")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Fehler:")
}

func TestDiff_menschliche_ausgabe_nennt_abschnitte(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := diffChanges(c)
	output := c.OK("diff", tid).Stdout
	c.Contains(output, tid+": ")
	c.Contains(output, "(HEAD ")
	c.Contains(output, "Dateien:")
	c.Contains(output, "Commits:")
	c.Contains(output, "Nachweise:")
	c.Contains(output, "+1 -1 README.md")
	c.Contains(output, "ändere README.md (Test)")
	c.Contains(output, "keine")
}
