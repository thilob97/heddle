package acceptance_test

import (
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

func subParentTicket(t *testing.T, c *acceptance.Case) (string, string) {
	t.Helper()
	repo := c.MakeRepo("repo")
	c.OwnRepo(repo)
	result := c.OK("new", "Eltern", "--repo", repo, "--from", "mensch")
	return repo, strings.TrimSpace(result.Stdout)
}

func subChild(t *testing.T, c *acceptance.Case, parent, title, author string) string {
	t.Helper()
	result := c.OK("new", title, "--parent", parent, "--from", author)
	return strings.TrimSpace(result.Stdout)
}

func TestSubtickets_kind_erbt_repo_und_weckt_orchestrator(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo, parent := subParentTicket(t, c)
	child := subChild(t, c, parent, "Kind", "zap")
	ticket := c.Ticket(child)
	c.Equal("draft", acceptance.Str(ticket, "status"))
	c.Equal(parent, acceptance.Str(ticket, "parent"))
	c.Equal(realPath(t, repo), acceptance.Str(ticket, "repo"))
	c.Equal("zap", acceptance.Str(ticket, "created_by"))
	comments := acceptance.Objs(ticket, "comments")
	last := acceptance.Str(comments[len(comments)-1], "text")
	c.Contains(last, "@orchestrator")
	c.Contains(last, parent)
	wakes := c.WakeEvents(child)
	c.Equal(1, len(wakes))
	c.Equal("orchestrator", wakes[0].Target)
	c.True(wakes[0].Text == "geweckt" || wakes[0].Text == "gestartet", "Wecktext: %q", wakes[0].Text)
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("list", "--team", "herdr-app", "--json"))
	byID := map[string]map[string]any{}
	for _, row := range rows {
		byID[acceptance.Str(row, "id")] = row
	}
	c.True(byID[child] != nil, "Kind fehlt in der Liste")
	c.Equal(parent, acceptance.Str(byID[child], "parent"))
}

func TestSubtickets_grenzen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, parent := subParentTicket(t, c)
	children := []string{}
	for number := range 3 {
		children = append(children, subChild(t, c, parent, "Kind "+itoa(number), "zap"))
	}
	result := c.Run("new", "Viertes", "--parent", parent, "--from", "zap")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "höchstens 3")
	for _, child := range children {
		c.Contains(result.Stderr, child)
	}
	c.OK("drop", children[0], "--from", "mensch", "reicht")
	subChild(t, c, parent, "Viertes", "zap")
	result = c.Run("new", "Enkel", "--parent", children[1], "--from", "zap")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "eine Ebene")
	other := c.MakeRepo("anderes")
	c.OwnRepo(other)
	result = c.Run("new", "Falsches Repo", "--parent", parent, "--repo", other, "--from", "zap")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "erben das Repo")
}

func TestSubtickets_darstellung(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, parent := subParentTicket(t, c)
	child := subChild(t, c, parent, "Kind", "zap")
	text := c.OK("show", parent).Stdout
	c.Contains(text, child)
	c.Contains(text, "draft")
	c.Contains(text, "Unter-Tickets (0/1 erledigt)")
	childText := c.OK("show", child).Stdout
	c.Contains(childText, "Eltern-Ticket: "+parent)
	tree := c.OK("list", "--tree").Stdout
	all := lines(tree)
	parentLine := ""
	childLine := ""
	for _, line := range all {
		if strings.HasPrefix(strings.TrimSpace(line), parent) {
			parentLine = line
		}
		if strings.HasPrefix(strings.TrimSpace(line), child) {
			childLine = line
		}
	}
	c.False(strings.HasPrefix(parentLine, " "), "Elternzeile ist eingerückt: %q", parentLine)
	c.True(strings.HasPrefix(childLine, "  "+child), "Kindzeile: %q", childLine)
}

func TestSubtickets_handover_und_accept_verweigern_bei_offenen_kindern(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, parent, worktree := c.ReadyTicket("Kurzer Titel")
	child := subChild(t, c, parent, "Kind", "zap")
	c.CommitIn(worktree, "aenderung.txt", "inhalt\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", parent)
	c.OK("verdict", parent, "pass", "--from", "ada", "gut")
	result := c.Run("handover", parent, "--from", "zap", "fertig")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Unter-Ticket")
	c.Contains(result.Stderr, child)
	c.Equal("doing", acceptance.Str(c.Ticket(parent), "status"))
	c.OK("drop", child, "--from", "mensch", "erledigt")
	result = c.OK("handover", parent, "--from", "zap", "fertig")
	c.Contains(result.Stdout, "review")
	c.Equal("review", acceptance.Str(c.Ticket(parent), "status"))

	late := subChild(t, c, parent, "Nachzügler", "zap")
	result = c.Run("accept", parent)
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Abnahme verweigert")
	c.Contains(result.Stderr, late)
	c.OK("drop", late, "--from", "mensch", "erledigt")
	result = c.OK("accept", parent)
	c.Contains(result.Stdout, "angenommen")
	c.Equal("done", acceptance.Str(c.Ticket(parent), "status"))
}
