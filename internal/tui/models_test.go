package tui

import (
	"encoding/json"
	"testing"
)

const indexFixture = `{
  "version": 1,
  "generated_at": 1700000000000,
  "paused": true,
  "tickets": [
    {"id": "T-2", "title": "B", "status": "doing", "parent": null,
     "assignee": "zap", "repo": "/x/kasse", "team": "kasse",
     "fabric": "standard", "updated_at": 2000, "checks": "pass",
     "last_comment": {"author": "zap", "text": "Hallo", "at": 1900},
     "waiting": ["mensch"]},
    {"id": "T-1", "title": "A", "status": "review", "assignee": "ada",
     "repo": "/y/laden", "team": "laden", "fabric": "standard",
     "updated_at": 1000}
  ],
  "inbox": [
    {"id": "review:T-1:1", "kind": "review", "ticket": "T-1", "at": 3000,
     "from": "ada", "text": "Bitte prüfen"},
    {"id": "lesson:T-1:x", "kind": "lesson", "ticket": "T-1", "at": 1000,
     "from": "zap", "text": "Lehre"},
    {"id": "question:T-2:2", "kind": "question", "ticket": "T-2", "at": 2000,
     "from": "zap", "text": "Frage"}
  ],
  "roster": [{"name": "zap", "color": "c1", "teams": ["kasse"]}],
  "teams": [{"name": "kasse", "fabric": "standard"}],
  "fabrics": ["standard"]
}`

func decodeFixture(t *testing.T) Index {
	t.Helper()
	var index Index
	if err := json.Unmarshal([]byte(indexFixture), &index); err != nil {
		t.Fatalf("Fixture: %v", err)
	}
	return index
}

func TestIndexDecodeUndSortierung(t *testing.T) {
	index := decodeFixture(t)
	if len(index.Tickets) != 2 || index.Tickets[0].ID != "T-2" {
		t.Fatalf("Tickets = %+v", index.Tickets)
	}
	if index.Tickets[0].Parent != "" {
		t.Fatalf("null parent sollte leer sein: %q", index.Tickets[0].Parent)
	}
	if index.Tickets[0].LastComment == nil || index.Tickets[0].LastComment.Text != "Hallo" {
		t.Fatalf("letzter Kommentar fehlt: %+v", index.Tickets[0].LastComment)
	}
	if !index.Paused {
		t.Fatal("paused nicht gelesen")
	}
	SortTickets(index.Tickets)
	if index.Tickets[0].ID != "T-1" || index.Tickets[1].ID != "T-2" {
		t.Fatalf("Sortierung = %v, %v", index.Tickets[0].ID, index.Tickets[1].ID)
	}
}

func TestInboxGruppierung(t *testing.T) {
	index := decodeFixture(t)
	entries, groups := GroupInbox(index.Inbox)
	if len(entries) != 3 {
		t.Fatalf("Einträge = %d", len(entries))
	}
	if entries[0].Kind != "review" || entries[1].Kind != "question" || entries[2].Kind != "lesson" {
		t.Fatalf("Reihenfolge = %v, %v, %v", entries[0].Kind, entries[1].Kind, entries[2].Kind)
	}
	if len(groups) != 3 {
		t.Fatalf("Gruppen = %+v", groups)
	}
	if groups[0].Kind != "review" || groups[0].Start != 0 || groups[0].Count != 1 {
		t.Fatalf("erste Gruppe = %+v", groups[0])
	}
	if groups[1].Start != 1 || groups[2].Start != 2 {
		t.Fatalf("Gruppenstarts = %+v", groups)
	}
}

func TestTicketDetailDecode(t *testing.T) {
	raw := `{
      "id": "T-3", "title": "Beträge", "status": "review", "body": "## Auftrag\n\nText",
      "assignee": "zap", "comments": [
        {"n": 1, "at": 10, "author": "ada", "text": "Gut", "mentions": ["zap"]}
      ],
      "checks": {"state": "pass", "head": "abc", "tail": "ok", "at": 20, "run_id": 7},
      "verdict": {"state": "pass", "by": "ada", "summary": "passt", "at": 30},
      "pr": {"url": "https://example.test/pr/1", "state": "open"},
      "attachments": [{"name": "a.png", "path": "/tmp/a.png", "at": 40}],
      "issue": 12
    }`
	var ticket TicketDetail
	if err := json.Unmarshal([]byte(raw), &ticket); err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	if ticket.ID != "T-3" || ticket.Body == "" {
		t.Fatalf("Ticket = %+v", ticket)
	}
	if len(ticket.Comments) != 1 || ticket.Comments[0].Mentions[0] != "zap" {
		t.Fatalf("Kommentare = %+v", ticket.Comments)
	}
	if ticket.Checks == nil || ticket.Checks.State != "pass" || ticket.Checks.RunID != 7 {
		t.Fatalf("Checks = %+v", ticket.Checks)
	}
	if ticket.Verdict == nil || ticket.Verdict.Summary != "passt" {
		t.Fatalf("Urteil = %+v", ticket.Verdict)
	}
	if ticket.PR == nil || ticket.PR.State != "open" {
		t.Fatalf("PR = %+v", ticket.PR)
	}
	if ticket.Issue == nil || *ticket.Issue != 12 {
		t.Fatalf("Issue = %v", ticket.Issue)
	}
}

func TestFilterValuesSortiertUndEindeutig(t *testing.T) {
	index := decodeFixture(t)
	values := index.Values()
	if len(values.Fabrics) != 1 || values.Fabrics[0] != "standard" {
		t.Fatalf("Fabrics = %v", values.Fabrics)
	}
	if len(values.Teams) != 2 || values.Teams[0] != "kasse" || values.Teams[1] != "laden" {
		t.Fatalf("Teams = %v", values.Teams)
	}
	if len(values.Assignees) != 2 || values.Assignees[0] != "ada" {
		t.Fatalf("Assignees = %v", values.Assignees)
	}
}
