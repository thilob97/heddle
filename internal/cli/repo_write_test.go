// Tests für `repo add/set` und `knowledge …` über die CLI: Dateien, Commits,
// Ereignisse, Lesemodell und die Weitergabe an die Python-CLI.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// gitRepo legt ein Repo mit Branch main und einem leeren Startcommit an.
func gitRepo(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o777); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	run := func(args ...string) string {
		command := exec.Command("git", args...)
		command.Dir = path
		command.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Fabric", "GIT_AUTHOR_EMAIL=fabric@localhost",
			"GIT_COMMITTER_NAME=Fabric", "GIT_COMMITTER_EMAIL=fabric@localhost")
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		if err := command.Run(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, stderr.String())
		}
		return strings.TrimSpace(stdout.String())
	}
	run("init", "-q", "-b", "main")
	run("commit", "--allow-empty", "-m", "Initial commit")
	return path
}

func gitLog(t *testing.T, repo, format string) string {
	t.Helper()
	command := exec.Command("git", "log", "-1", "--pretty="+format)
	command.Dir = repo
	out, err := command.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func gitNames(t *testing.T, repo string) string {
	t.Helper()
	command := exec.Command("git", "show", "--name-only", "--format=", "HEAD")
	command.Dir = repo
	out, err := command.Output()
	if err != nil {
		t.Fatalf("git show: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestRepoSetSchreibtDateiUndCommit(t *testing.T) {
	db, home := prepareWriteDB(t)
	repo := gitRepo(t, filepath.Join(home, "repo"))

	for _, call := range []struct {
		kind    string
		text    string
		file    string
		subject string
		mode    os.FileMode
	}{
		{"verify", "#!/bin/sh\nexit 0\n", "verify.sh", "chore(fabric): Prüfskript gespeichert", 0o755},
		{"lessons", "# Lernnotizen\n- Erst prüfen.\n", "lessons.md", "chore(fabric): Lernnotizen gespeichert", 0o644},
		{"project", "# Steckbrief\n", "project.md", "chore(fabric): Steckbrief gespeichert", 0o644},
	} {
		stdout, _, err := runWrite(t, cmdRepo, "set", repo, call.kind,
			"--text", call.text, "--from", "mensch")
		if err != nil {
			t.Fatalf("%s: %v", call.kind, err)
		}
		target := filepath.Join(repo, ".fabric", call.file)
		if stdout != target+" gespeichert\n" {
			t.Fatalf("stdout = %q", stdout)
		}
		data, err := os.ReadFile(target)
		if err != nil || string(data) != call.text {
			t.Fatalf("%s = %q, %v", target, data, err)
		}
		info, err := os.Stat(target)
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != call.mode) {
			t.Fatalf("%s: Modus %v, %v", target, info.Mode().Perm(), err)
		}
		if subject := gitLog(t, repo, "%s"); subject != call.subject {
			t.Fatalf("Betreff = %q", subject)
		}
		if files := gitNames(t, repo); files != ".fabric/"+call.file {
			t.Fatalf("Dateien = %q", files)
		}
	}

	var text string
	if err := db.SQL.QueryRow(
		"SELECT text FROM events WHERE kind='config' ORDER BY id DESC LIMIT 1").Scan(&text); err != nil {
		t.Fatal(err)
	}
	if text != ".fabric/project.md in "+repo+" gespeichert" {
		t.Fatalf("Ereignis = %q", text)
	}
	var model string
	if err := db.SQL.QueryRow(
		"SELECT value FROM read_models WHERE key='index'").Scan(&model); err != nil {
		t.Fatalf("Lesemodell: %v", err)
	}
	if !strings.Contains(model, `"tickets"`) {
		t.Fatalf("Lesemodell = %q", model)
	}
}

func TestKnowledgeAddNoteRemove(t *testing.T) {
	db, home := prepareWriteDB(t)
	repo := gitRepo(t, filepath.Join(home, "repo"))
	source := filepath.Join(home, "quellen", "x.pdf")
	if err := os.MkdirAll(filepath.Dir(source), 0o777); err != nil {
		t.Fatal(err)
	}
	content := []byte("%PDF-1.4\nNi\xc3\x9f\n\x00\x01\x02")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runWrite(t, cmdKnowledge, "add", repo, source, "--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo, ".fabric", "knowledge", "x.pdf")
	if stdout != target+" hinzugefügt\n" {
		t.Fatalf("stdout = %q", stdout)
	}
	if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, content) {
		t.Fatalf("Datei = %q, %v", data, err)
	}
	if subject := gitLog(t, repo, "%s"); subject != "chore(fabric): Wissensdatei x.pdf hinzugefügt" {
		t.Fatalf("Betreff = %q", subject)
	}

	// Ein zweiter Lauf ohne --force scheitert und lässt die Datei stehen.
	if _, _, err := runWrite(t, cmdKnowledge, "add", repo, source, "--from", "mensch"); err == nil {
		t.Fatal("zweites add ohne --force gelang")
	} else if !strings.Contains(err.Error(), "existiert schon") {
		t.Fatalf("Fehler = %v", err)
	}

	stdout, _, err = runWrite(t, cmdKnowledge, "note", repo, "handbuch",
		"--text", "Inhalt.\n", "--from", "mensch")
	if err != nil || stdout != filepath.Join(repo, ".fabric", "knowledge", "handbuch.md")+" angelegt\n" {
		t.Fatalf("note = %q, %v", stdout, err)
	}
	if subject := gitLog(t, repo, "%s"); subject != "chore(fabric): Wissensnotiz handbuch.md angelegt" {
		t.Fatalf("Betreff = %q", subject)
	}

	// `list` zeigt Name, Größe und Typ, auch als JSON.
	stdout, _, err = runWrite(t, cmdKnowledge, "list", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "x.pdf · 17 · PDF") || !strings.Contains(stdout, "handbuch.md · 8 · Notiz") {
		t.Fatalf("list = %q", stdout)
	}
	stdout, _, err = runWrite(t, cmdKnowledge, "list", repo, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, `"name": "x.pdf"`) || !strings.Contains(stdout, `"kind": "PDF"`) {
		t.Fatalf("list --json = %q", stdout)
	}

	stdout, _, err = runWrite(t, cmdKnowledge, "rm", repo, "x.pdf", "--from", "mensch")
	if err != nil || stdout != target+" entfernt\n" {
		t.Fatalf("rm = %q, %v", stdout, err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Datei existiert noch: %v", err)
	}
	if subject := gitLog(t, repo, "%s"); subject != "chore(fabric): Wissensdatei x.pdf entfernt" {
		t.Fatalf("Betreff = %q", subject)
	}
	var count int
	if err := db.SQL.QueryRow(
		"SELECT COUNT(*) FROM events WHERE kind='config' AND text LIKE '%.fabric/knowledge/%'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("Ereignisse = %d", count)
	}
}

func TestRepoAddLegtRepoUndTeamEintrag(t *testing.T) {
	_, home := prepareWriteDB(t)
	path := filepath.Join(home, "neues-repo")
	stdout, _, err := runWrite(t, cmdRepo, "add", path, "--team", "herdr-app",
		"--new", "--json", "--from", "mensch")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(resolved)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{
		`"path": ` + string(quoted), `"team": "herdr-app"`,
		`"created": true`, `"initialized": true`, `"branch": "main"`,
	} {
		if !strings.Contains(stdout, wanted) {
			t.Fatalf("json = %q ohne %q", stdout, wanted)
		}
	}
	if subject := gitLog(t, path, "%s"); subject != "Initial commit" {
		t.Fatalf("Betreff = %q", subject)
	}
	if branch := gitLog(t, path, "%D"); !strings.Contains(branch, "main") {
		t.Fatalf("Branch = %q", branch)
	}
}

func TestRepoSchreibbefehleOhneAkteurGehenAnPython(t *testing.T) {
	env := Env{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}
	calls := []struct {
		name string
		args []string
	}{
		{"repo", []string{"add", "/tmp/x", "--team", "herdr-app", "--new"}},
		{"repo", []string{"add", "/tmp/x", "--team", "herdr-app", "--new", "--init", "--from", "mensch"}},
		{"repo", []string{"set", "/tmp/x", "verify", "--text", "x"}},
		{"repo", []string{"set", "/tmp/x", "anderes", "--text", "x", "--from", "mensch"}},
		{"knowledge", []string{"add", "/tmp/x", "/tmp/y"}},
		{"knowledge", []string{"note", "/tmp/x", "n"}},
		{"knowledge", []string{"rm", "/tmp/x", "n"}},
		{"knowledge", []string{"list"}},
		{"knowledge", []string{"add", "/tmp/x", "/tmp/y", "--from", "mensch", "--nope"}},
	}
	for _, call := range calls {
		var err error
		if call.name == "repo" {
			err = cmdRepo(call.args, env)
		} else {
			err = cmdKnowledge(call.args, env)
		}
		if !errors.Is(err, errUsage) {
			t.Errorf("%s %v = %v, will Weitergabe", call.name, call.args, err)
		}
	}
}
