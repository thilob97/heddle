package tui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestStoreSourceLiestDetailZusatzdaten(t *testing.T) {
	db := testStore(t)
	if _, err := db.SQL.Exec(
		`INSERT INTO tickets(id,number,data,title,status,updated_at,created_at)
		 VALUES('T-1',1,'{"id":"T-1","title":"Beleg","status":"review"}','Beleg','review',2000,1000)`); err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	if _, err := db.SQL.Exec(
		`INSERT INTO events(at,kind,ticket,actor,target,text,reason)
		 VALUES(1500,'wake','T-1','zap','','gestartet',''),
		       (1600,'status','T-1','zap','','review','')`); err != nil {
		t.Fatalf("Ereignisse: %v", err)
	}
	if _, err := db.SQL.Exec(
		`INSERT INTO attachments(ticket,position,name,path,at)
		 VALUES('T-1',1,'beleg.png','/tmp/beleg.png',1700)`); err != nil {
		t.Fatalf("Anhang: %v", err)
	}

	source := NewStoreSource(db)
	extras, err := source.LoadDetailExtras(context.Background(), "T-1", 1800)
	if err != nil {
		t.Fatalf("Zusatzdaten: %v", err)
	}
	if len(extras.Events) != 2 {
		t.Fatalf("Ereignisse = %+v", extras.Events)
	}
	if extras.Events[0].Kind != "wake" || extras.Events[0].Actor != "zap" ||
		extras.Events[1].Text != "review" {
		t.Fatalf("Ereignisse = %+v", extras.Events)
	}
	if len(extras.Attachments) != 1 || extras.Attachments[0].Name != "beleg.png" {
		t.Fatalf("Anhänge = %+v", extras.Attachments)
	}
	if extras.DiffErr == nil {
		t.Fatal("Diff ohne Repo sollte einen Fehler melden")
	}
}

func TestLoadDiffFileOhneTicket(t *testing.T) {
	db := testStore(t)
	source := NewStoreSource(db)
	if _, err := source.LoadDiffFile(context.Background(), "T-9", "a.go"); err == nil {
		t.Fatal("Diff ohne Ticket sollte fehlschlagen")
	}
}

func TestStoreSourceImDetail(t *testing.T) {
	db := testStore(t)
	if _, err := db.SQL.Exec(
		`INSERT INTO tickets(id,number,data,title,status,updated_at,created_at)
		 VALUES('T-1',1,'{"id":"T-1","title":"A","status":"review"}','A','review',1000,500)`); err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	if _, err := db.SQL.Exec(
		`INSERT INTO events(at,kind,ticket,actor,target,text,reason)
		 VALUES(1500,'wake','T-1','zap','','gestartet','')`); err != nil {
		t.Fatalf("Ereignis: %v", err)
	}
	writeModels(t, db, map[string]string{
		"index":      indexFixture,
		"ticket:T-1": `{"id":"T-1","title":"A","status":"review","body":"Text","comments":[{"at":1400,"author":"ada","text":"Gut"}]}`,
	})
	theme := NewTheme(false)
	model := NewModel(Options{
		Source:       NewStoreSource(db),
		Executor:     &fakeExecutor{},
		Theme:        &theme,
		PollInterval: time.Hour,
		Now:          func() time.Time { return time.UnixMilli(2000) },
	})
	model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	runCommand(t, model, model.loadIndexCmd())
	runCommand(t, model, model.openTicket("T-1"))
	view := allTicketLines(model)
	for _, want := range []string{"A", "Gut", "Wecken", "gestartet", "Änderungen"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Detail ohne %q:\n%s", want, view)
		}
	}
}

func TestStoreSourceLiestDiffAusGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git fehlt")
	}
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	git("init", "-b", "main")
	git("config", "commit.gpgsign", "false")
	git("config", "tag.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	git("commit", "-m", "erster Stand")
	git("checkout", "-b", "t-1")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n\n// neu\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-am", "a.go erweitert")

	db := testStore(t)
	data, err := json.Marshal(map[string]string{
		"id": "T-1", "title": "Beleg", "status": "review",
		"repo": repo, "base": "main", "branch": "t-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(
		`INSERT INTO tickets(id,number,data,title,status,updated_at,created_at)
		 VALUES('T-1',1,?,'Beleg','review',2000,1000)`, data); err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	source := NewStoreSource(db)
	extras, err := source.LoadDetailExtras(context.Background(), "T-1", 2000)
	if err != nil {
		t.Fatalf("Zusatzdaten: %v", err)
	}
	if extras.DiffErr != nil {
		t.Fatalf("Diff: %v", extras.DiffErr)
	}
	if extras.Diff == nil || len(extras.Diff.Files) != 1 ||
		extras.Diff.Files[0].Path != "a.go" || extras.Diff.Files[0].Added != 2 {
		t.Fatalf("Dateien = %+v", extras.Diff)
	}
	text, err := source.LoadDiffFile(context.Background(), "T-1", "a.go")
	if err != nil {
		t.Fatalf("Dateidiff: %v", err)
	}
	if !strings.Contains(text, "+// neu") {
		t.Fatalf("Diff-Text = %q", text)
	}
}
