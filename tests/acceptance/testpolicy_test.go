package acceptance_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

// policyVorbereiten legt ein Ticket mit committeten Änderungen, grünem Verify
// und Urteil an.
func policyVorbereiten(t *testing.T, c *acceptance.Case, pfade ...string) (repo, tid, worktree string) {
	t.Helper()
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	for _, pfad := range pfade {
		c.CommitIn(worktree, pfad, "inhalt\n")
	}
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	return repo, tid, worktree
}

func TestTestpolicy_logik_ohne_test_verweigert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := policyVorbereiten(t, c, "mods/fabric/board.js")
	result := c.Run("handover", tid, "--from", "zap", "fertig")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Logik ohne Test")
	c.Contains(result.Stderr, "mods/fabric/board.js")
	c.Contains(result.Stderr, "Testmuster:")
	c.Contains(result.Stderr, "Quelle: Standardmuster")
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_logik_mit_test_geht_durch(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := policyVorbereiten(t, c, "mods/fabric/board.js", "mods/fabric/test/board.js")
	result := c.OK("handover", tid, "--from", "zap", "fertig")
	c.Contains(result.Stdout, "review")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_default_muster_nehmen_ansichten_aus(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := policyVorbereiten(t, c, "mods/fabric/views/board.js")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_mod_logik_ohne_test_verweigert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := policyVorbereiten(t, c, "mods/fabric/main.js")
	result := c.Run("handover", tid, "--from", "zap", "fertig")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Logik ohne Test")
	c.Contains(result.Stderr, "mods/fabric/main.js")
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_ohne_logikdateien_unveraendert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, _ := policyVorbereiten(t, c, "aenderung.txt")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_eigene_muster_im_haupt_checkout(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, worktree := c.ReadyTicket("Kurzer Titel")
	policy := filepath.Join(repo, ".fabric", "testpolicy.json")
	if err := os.MkdirAll(filepath.Dir(policy), 0o777); err != nil {
		t.Fatalf("policy-Ordner: %v", err)
	}
	c.WriteFile(policy, "{\"logic\": [\"app/*.rb\"], \"tests\": [\"spec/**\"]}")
	for _, pfad := range []string{
		"app/rechner.rb", "mods/fabric/main.js", "mods/fabric/test/main.js",
	} {
		c.CommitIn(worktree, pfad, "inhalt\n")
	}
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	result := c.Run("handover", tid, "--from", "zap", "fertig")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Logik ohne Test")
	c.Contains(result.Stderr, "app/rechner.rb")
	c.NotContains(result.Stderr, "mods/fabric/main.js")
	c.Contains(result.Stderr, "Testmuster: spec/**")
	quelle := filepath.Join(realPath(t, repo), ".fabric", "testpolicy.json")
	c.Contains(result.Stderr, "Quelle: "+quelle)
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))

	// Der Test macht die Übergabe möglich.
	c.CommitIn(worktree, "spec/rechner_spec.rb", "inhalt\n")
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.Equal("review", acceptance.Str(c.Ticket(tid), "status"))
}

func TestTestpolicy_kaputtes_json_verweigert_mit_pfad(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, tid, _ := policyVorbereiten(t, c, "mods/fabric/board.js")
	policy := filepath.Join(repo, ".fabric", "testpolicy.json")
	if err := os.MkdirAll(filepath.Dir(policy), 0o777); err != nil {
		t.Fatalf("policy-Ordner: %v", err)
	}
	c.WriteFile(policy, "{kaputt")
	result := c.Run("handover", tid, "--from", "zap", "fertig")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, policy)
	c.Equal("doing", acceptance.Str(c.Ticket(tid), "status"))
}
