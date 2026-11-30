package acceptance_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

func mapRepo(t *testing.T, c *acceptance.Case) string {
	t.Helper()
	repo := c.MakeRepo("repo")
	if err := os.MkdirAll(filepath.Join(repo, "modul"), 0o777); err != nil {
		t.Fatalf("Modulordner: %v", err)
	}
	c.WriteFile(filepath.Join(repo, "modul", "mod.json"), "{\"name\": \"modul\"}\n")
	script := filepath.Join(repo, "werkzeug.sh")
	c.WriteFile(script, "#!/bin/sh\necho ok\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	c.WriteFile(filepath.Join(repo, ".fabric", "pipeline.json"),
		"{\"steps\": [{\"name\": \"unit\", \"run\": \"python3 -m unittest\"}]}\n")
	c.WriteFile(filepath.Join(repo, "geheim.txt"), "nicht getrackt\n")
	c.GitOut(repo, "add", "modul/mod.json", "werkzeug.sh", ".fabric/pipeline.json")
	c.GitOut(repo, "commit", "-qm", "inhalt")
	return repo
}

func TestMap_map_schreibt_und_committet_genau_die_karte(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := mapRepo(t, c)
	result := c.OK("map", repo, "--from", "orchestrator")
	c.Contains(result.Stdout, "geschrieben")
	text := c.ReadFile(filepath.Join(repo, ".fabric", "map.md"))
	for _, heading := range []string{
		"# Projektkarte", "## Struktur", "## Module", "## Einstiegspunkte", "## Testbefehle",
	} {
		c.Contains(text, heading)
	}
	c.Contains(text, "modul/")
	c.Contains(text, "mod.json")
	if runtime.GOOS != "windows" {
		c.Contains(text, "`werkzeug.sh` (ausführbar)")
	}
	c.Contains(text, "python3 -m unittest")
	c.NotContains(text, "geheim.txt")
	c.Equal(".fabric/map.md", c.GitOut(repo, "show", "--name-only", "--format=", "HEAD"))
}

func TestMap_zweiter_lauf_bleibt_unveraendert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := mapRepo(t, c)
	c.OK("map", repo)
	head := c.GitOut(repo, "rev-parse", "HEAD")
	count := c.GitOut(repo, "rev-list", "--count", "HEAD")
	result := c.OK("map", repo)
	c.Contains(result.Stdout, "unverändert")
	c.Equal(head, c.GitOut(repo, "rev-parse", "HEAD"))
	c.Equal(count, c.GitOut(repo, "rev-list", "--count", "HEAD"))
}

func TestMap_verify_sh_ist_der_fallback(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("fallback")
	c.WriteFile(filepath.Join(repo, ".fabric", "verify.sh"), "#!/bin/sh\nexit 0\n")
	c.GitOut(repo, "add", ".fabric/verify.sh")
	c.GitOut(repo, "commit", "-qm", "pruefskript")
	c.OK("map", repo)
	text := c.ReadFile(filepath.Join(repo, ".fabric", "map.md"))
	c.Contains(text, "sh .fabric/verify.sh")
}

func TestMap_fabric_symlink_wird_abgelehnt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("symlink")
	outside := c.Path("aussen")
	if err := os.MkdirAll(outside, 0o777); err != nil {
		t.Fatalf("aussen: %v", err)
	}
	c.Symlink(outside, filepath.Join(repo, ".fabric"))
	result := c.Run("map", repo)
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, ".fabric")
	c.False(acceptance.Exists(filepath.Join(outside, "map.md")), "map.md wurde außerhalb angelegt")
}
