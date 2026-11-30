package acceptance_test

import (
	"sort"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	acc "github.com/thilob97/heddle/tests/acceptance"
)

func indexInboxKind(c *acc.Case, kind string) []map[string]any {
	out := []map[string]any{}
	for _, row := range acc.Objs(c.Index(), "inbox") {
		if acc.Str(row, "kind") == kind {
			out = append(out, row)
		}
	}
	return out
}

func TestIndex_struktur_und_ticket_eintraege(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Struktur")
	c.OK("index")
	payload := c.Index()
	c.Equal(1, acc.Int(payload, "version"))
	c.True(acc.Int(payload, "generated_at") >= 1, "generated_at fehlt")
	entries := acc.Objs(payload, "tickets")
	c.Equal(1, len(entries))
	entry := entries[0]
	c.Equal(tid, acc.Str(entry, "id"))
	c.Equal("Struktur", acc.Str(entry, "title"))
	c.Equal("draft", acc.Str(entry, "status"))
	for _, field := range []string{
		"assignee", "repo", "branch", "updated_at", "comment_count", "waiting",
		"blocked_by", "checks", "verdict", "last_comment", "sessions",
	} {
		if _, ok := entry[field]; !ok {
			t.Fatalf("Feld %s fehlt in %v", field, entry)
		}
	}
	if _, ok := entry["body"]; ok {
		t.Fatalf("body gehört nicht ins Lesemodell")
	}
	if _, ok := entry["comments"]; ok {
		t.Fatalf("comments gehören nicht ins Lesemodell")
	}
	c.Equal(1, acc.Int(entry, "comment_count"))
	c.Equal([]string{"orchestrator"}, acc.Strs(entry, "last_comment", "mentions"))
	rosterNames := []string{}
	for _, row := range acc.Objs(payload, "roster") {
		rosterNames = append(rosterNames, acc.Str(row, "name"))
	}
	sort.Strings(rosterNames)
	c.Equal([]string{"ada", "zap"}, rosterNames)
	teams := acc.Objs(payload, "teams")
	c.Equal(1, len(teams))
	c.Equal("herdr-app", acc.Str(teams[0], "name"))
	c.Equal(4, acc.Int(teams[0], "max_sessions"))
	roster := acc.Objs(payload, "roster")
	for _, row := range roster {
		if acc.Str(row, "name") == "zap" {
			c.Equal([]string{"herdr-app"}, acc.Strs(row, "teams"))
		}
	}
	events := acc.Objs(payload, "events")
	c.Equal(tid, acc.Str(events[len(events)-1], "ticket"))
}

func TestIndex_inbox_question_aus_waiting(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Frage")
	c.OK("comment", tid, "--from", "zap", "@mensch bitte entscheiden")
	c.OK("index")
	questions := indexInboxKind(c, "question")
	c.Equal(1, len(questions))
	c.Equal(tid, acc.Str(questions[0], "ticket"))
	c.Equal("zap", acc.Str(questions[0], "from"))
	c.Contains(acc.Str(questions[0], "text"), "bitte entscheiden")
	c.True(contains(acc.Strs(c.Ticket(tid), "waiting"), "mensch"), "mensch fehlt in waiting")
}

func TestIndex_inbox_review(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Prüfung")
	c.PatchTicket(tid, map[string]any{"status": "review"})
	c.OK("index")
	reviews := indexInboxKind(c, "review")
	c.Equal(1, len(reviews))
	c.Equal(tid, acc.Str(reviews[0], "ticket"))
}

func TestIndex_review_hat_genau_einen_inbox_eintrag(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.OK("verdict", tid, "pass", "--from", "ada", "gut")
	c.OK("handover", tid, "--from", "zap", "fertig")
	c.True(contains(acc.Strs(c.Ticket(tid), "waiting"), "mensch"), "mensch fehlt in waiting")
	c.OK("index")
	kinds := []string{}
	for _, row := range acc.Objs(c.Index(), "inbox") {
		if acc.Str(row, "ticket") == tid {
			kinds = append(kinds, acc.Str(row, "kind"))
		}
	}
	c.Equal([]string{"review"}, kinds)
}

func TestIndex_inbox_attention_pingpong_und_erloeschen(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Ping")
	now := acc.Now()
	seeds := make([]acc.EventSeed, 0, 9)
	for range 9 {
		seeds = append(seeds, acc.EventSeed{At: now - 1000, Kind: "wake", Ticket: tid,
			Actor: "zap", Target: "ada", Text: "geweckt"})
	}
	c.AddEvents(seeds)
	c.SetLive(map[string]string{"heddle-ada-t-1": "t1"})
	c.OK("comment", tid, "--from", "zap", "@ada nochmal")
	c.OK("index")
	attention := indexInboxKind(c, "attention")
	c.Equal(1, len(attention))
	c.Equal("heddle", acc.Str(attention[0], "from"))
	c.Contains(acc.Str(attention[0], "text"), "Ping-Pong zwischen zap und ada")
	// Eine neue Handlung im Ticket räumt den Hinweis ab.
	c.OK("comment", tid, "--from", "ada", "erledigt")
	c.OK("index")
	c.Equal(0, len(indexInboxKind(c, "attention")))
}

func TestIndex_hoechstens_300_ereignisse_und_unter_1_mib(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	now := acc.Now()
	seeds := make([]acc.EventSeed, 0, 305)
	for i := range 305 {
		seeds = append(seeds, acc.EventSeed{At: now + int64(i), Kind: "comment", Ticket: "T-9",
			Actor: "mensch", Text: "zeile " + itoa(i)})
	}
	c.AddEvents(seeds)
	c.OK("index")
	payload := c.Index()
	events := acc.Objs(payload, "events")
	c.Equal(300, len(events))
	c.Equal("zeile 5", acc.Str(events[0], "text"))
	c.Equal("zeile 304", acc.Str(events[len(events)-1], "text"))
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	var raw string
	if err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", "index").Scan(&raw); err != nil {
		t.Fatalf("Lesemodell: %v", err)
	}
	c.True(len(raw) < 1024*1024, "Index ist %d Bytes groß", len(raw))
}

func TestIndex_inbox_eintraege_haben_stabile_ids(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	question := c.New("Frage mit Id")
	lesson := c.New("Lehre mit Id")
	c.OK("comment", question, "--from", "zap", "@mensch bitte entscheiden")
	c.OK("lesson", "propose", lesson, "Immer zuerst lesen.", "--from", "zap")
	c.OK("index")
	first := acc.Objs(c.Index(), "inbox")
	kinds := map[string]bool{}
	for _, row := range first {
		kinds[acc.Str(row, "kind")] = true
	}
	c.Equal(map[string]bool{"question": true, "lesson": true}, kinds)
	ids := []string{}
	seen := map[string]bool{}
	for _, row := range first {
		id := acc.Str(row, "id")
		c.True(id != "", "leere Id")
		c.False(seen[id], "doppelte Id %s", id)
		seen[id] = true
		ids = append(ids, id)
	}
	for _, row := range first {
		if acc.Str(row, "kind") == "question" {
			c.Contains(acc.Str(row, "id"), "question:"+question+":")
		}
		if acc.Str(row, "kind") == "lesson" {
			c.Regex("^lesson:"+lesson+":", acc.Str(row, "id"))
		}
	}
	c.OK("index")
	second := []string{}
	for _, row := range acc.Objs(c.Index(), "inbox") {
		second = append(second, acc.Str(row, "id"))
	}
	sort.Strings(ids)
	sort.Strings(second)
	c.Equal(ids, second)
}

func TestIndex_index_wird_nach_jeder_aenderung_geschrieben(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	tid := c.New("Folge")
	c.OK("index")
	first := acc.Int(c.Index(), "generated_at")
	c.True(first >= 1, "generated_at fehlt")
	c.OK("comment", tid, "--from", "zap", "neu", "--no-wake")
	c.OK("index")
	c.Equal(2, acc.Int(acc.Objs(c.Index(), "tickets")[0], "comment_count"))
}
