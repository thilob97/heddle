// Git-Schreibschritte wie fablib.git: Repo anlegen, ersten Commit bauen und
// einzelne Dateien committen. Lesende Helfer (Toplevel, Head, Branch) kommen
// aus internal/reports.
package repowrite

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/proc"
)

const gitTimeout = 120 * time.Second

// gitOutput übersetzt wie Pythons Textmodus: CRLF und CR werden zu LF.
func gitOutput(raw []byte) string {
	text := string(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// git führt `git args...` in cwd aus und liefert Ausgabe und Exit-Code.
func git(args []string, cwd string) (string, string, int, error) {
	command := proc.Command("git", args...)
	command.Dir = cwd
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	done := make(chan error, 1)
	if err := command.Start(); err != nil {
		return "", "", -1, failf("git ist nicht installiert")
	}
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				code = -1
			}
		}
		return gitOutput(stdout.Bytes()), gitOutput(stderr.Bytes()), code, nil
	case <-time.After(gitTimeout):
		_ = command.Process.Kill()
		<-done
		return "", "", -1, failf("git %s hat zu lange gedauert", strings.Join(args, " "))
	}
}

// gitDetail entspricht `stderr.strip() or stdout.strip() or "unbekannter Fehler"`.
func gitDetail(stdout, stderr string) string {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		detail = "unbekannter Fehler"
	}
	return detail
}

// initRepo entspricht git.init_repo: leeres Repo mit Branch `main`.
func initRepo(path string) error {
	stdout, stderr, code, err := git([]string{"init", "-b", "main"}, path)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("git init in %s fehlgeschlagen: %s", path, gitDetail(stdout, stderr))
	}
	return nil
}

// configValue entspricht git._config_value.
func configValue(path, key string) string {
	stdout, _, code, err := git([]string{"config", "--get", key}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// initialCommit entspricht git.initial_commit: ein leerer erster Commit; eine
// fehlende Identität gilt nur für diesen Commit.
func initialCommit(path string) error {
	args := []string{}
	if configValue(path, "user.name") == "" {
		args = append(args, "-c", "user.name=Fabric")
	}
	if configValue(path, "user.email") == "" {
		args = append(args, "-c", "user.email=fabric@localhost")
	}
	args = append(args, "commit", "--allow-empty", "-m", "Initial commit")
	stdout, stderr, code, err := git(args, path)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("Erster Commit in %s fehlgeschlagen: %s", path, gitDetail(stdout, stderr))
	}
	return nil
}

// branchExists entspricht git.branch_exists.
func branchExists(repo, name string) bool {
	_, _, code, err := git([]string{"show-ref", "--verify", "--quiet", "refs/heads/" + name}, repo)
	return err == nil && code == 0
}

// baseBranch entspricht git.base_branch: origin/HEAD, sonst main, sonst master.
func baseBranch(path string) string {
	top := tlevel(path)
	if top == "" {
		return ""
	}
	stdout, _, code, err := git([]string{"symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"}, top)
	name := ""
	if err == nil && code == 0 {
		name = strings.TrimSpace(stdout)
	}
	if name != "" {
		if index := strings.Index(name, "/"); index >= 0 {
			name = name[index+1:]
		}
		if name != "" && branchExists(top, name) {
			return name
		}
	}
	if branchExists(top, "main") {
		return "main"
	}
	if branchExists(top, "master") {
		return "master"
	}
	return ""
}

// tlevel entspricht git.toplevel für einen Ordner.
func tlevel(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, _, code, err := git([]string{"rev-parse", "--show-toplevel"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// head entspricht git.head.
func head(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, _, code, err := git([]string{"rev-parse", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// branch entspricht git.branch.
func branch(path string) string {
	stdout, _, code, err := git([]string{"rev-parse", "--abbrev-ref", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// commitPaths entspricht git.commit_paths: nur die genannten Dateien committen,
// wenn der Basisbranch ausgecheckt ist. Jeder Fehler ergibt false.
func commitPaths(path string, files []string, message string) bool {
	folder := path
	if !isDir(folder) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return false
		}
		folder = filepath.Dir(absolute)
	}
	top := tlevel(folder)
	if top == "" {
		return false
	}
	base := baseBranch(top)
	if base == "" || branch(top) != base {
		return false
	}
	root := resolvePath(top)
	rels := []string{}
	for _, name := range files {
		rel, err := filepath.Rel(root, resolvePath(name))
		if err != nil {
			return false
		}
		rel = filepath.ToSlash(rel)
		if rel == ".." || strings.HasPrefix(rel, "../") {
			return false
		}
		if !containsString(rels, rel) {
			rels = append(rels, rel)
		}
	}
	addArgs := append([]string{"add", "--"}, rels...)
	if _, _, code, err := git(addArgs, top); err != nil || code != 0 {
		return false
	}
	commitArgs := append([]string{"commit", "-m", message, "--"}, rels...)
	_, _, code, err := git(commitArgs, top)
	return err == nil && code == 0
}

// commit entspricht repos._commit: eine .fabric-Datei in einem eigenen Commit.
func commit(top, target, reason string) bool {
	return commitPaths(top, []string{target}, "chore(fabric): "+reason)
}

// containsString meldet, ob die Liste den Wert enthält.
func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// fileExists entspricht os.path.isfile.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
