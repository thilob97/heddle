// Git-Aufrufe für die lesenden Befehle: nur lesende Unterbefehle, Ausgabe
// als Text, Fehler als deutsche Meldungen.
package reports

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/proc"
)

// Error ist ein erwarteter Fehler; die CLI meldet ihn wie `heddle`.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func failf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

const gitTimeout = 120 * time.Second

// gitOutput vereinheitlicht Zeilenenden: CRLF und CR werden zu LF.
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
		if errors.Is(err, exec.ErrNotFound) {
			return "", "", -1, failf("git ist nicht installiert")
		}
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

// Toplevel liefert die Git-Wurzel des Ordners oder einen leeren Text.
func Toplevel(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, _, code, err := git([]string{"rev-parse", "--show-toplevel"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return filepath.Clean(filepath.FromSlash(strings.TrimSpace(stdout)))
}

// MainToplevel liefert den Haupt-Checkout eines verlinkten Worktrees, sonst
// die Git-Wurzel.
func MainToplevel(path string) string {
	top := Toplevel(path)
	if top == "" {
		return ""
	}
	stdout, _, code, err := git([]string{"rev-parse", "--path-format=absolute", "--git-common-dir"}, top)
	if err != nil || code != 0 {
		return top
	}
	common := filepath.Clean(filepath.FromSlash(strings.TrimSpace(stdout)))
	if common == "" {
		return top
	}
	main := common
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	if isDir(main) && Toplevel(main) != "" {
		return main
	}
	return top
}

// Head liefert den SHA des aktuellen Commits.
func Head(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, _, code, err := git([]string{"rev-parse", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// Branch liefert den Namen des aktuellen Branches.
func Branch(path string) string {
	stdout, _, code, err := git([]string{"rev-parse", "--abbrev-ref", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// ResolveHead liefert den Commit-SHA und bevorzugt dabei den Worktree.
func ResolveHead(repo, branch, worktree string) (string, error) {
	if worktree != "" && isDir(worktree) {
		if sha := Head(worktree); sha != "" {
			return sha, nil
		}
	}
	stdout, stderr, code, err := git([]string{"rev-parse", "--verify", branch}, repo)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(stdout)
	if code != 0 || sha == "" {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		if detail == "" {
			detail = "unbekannter Fehler"
		}
		return "", failf("Branch %s ist nicht auflösbar: %s", branch, detail)
	}
	return sha, nil
}

// MergeBase liefert die Merge-Basis von Basis und Branch.
func MergeBase(repo, base, branch string) (string, error) {
	stdout, stderr, code, err := git([]string{"merge-base", base, branch}, repo)
	if err != nil {
		return "", err
	}
	basis := strings.TrimSpace(stdout)
	if code != 0 || basis == "" {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		if detail == "" {
			detail = "unbekannter Fehler"
		}
		return "", failf("Merge-Basis von %s und %s ist nicht bestimmbar: %s",
			base, branch, detail)
	}
	return basis, nil
}

// Numstat ist eine Zeile aus `git diff --numstat`.
type Numstat struct {
	Path    string
	Added   int64
	Deleted int64
	Binary  bool
}

// DiffNumstat liest die geänderten Dateien samt Zeilenzahlen.
func DiffNumstat(repo, base, branch string) ([]Numstat, error) {
	stdout, stderr, code, err := git([]string{
		"diff", "--numstat", "--no-renames", "-z", base + "..." + branch,
	}, repo)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, failf("Änderungen von %s sind nicht lesbar: %s", branch, gitDetail(stdout, stderr))
	}
	var files []Numstat
	for _, entry := range strings.Split(stdout, "\x00") {
		if entry == "" {
			continue
		}
		fields := strings.SplitN(entry, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		added, deleted, path := fields[0], fields[1], fields[2]
		binary := added == "-" || deleted == "-"
		file := Numstat{Path: path, Binary: binary}
		if !binary {
			file.Added, _ = strconv.ParseInt(added, 10, 64)
			file.Deleted, _ = strconv.ParseInt(deleted, 10, 64)
		}
		files = append(files, file)
	}
	return files, nil
}

// Commit ist eine Zeile aus `git log`.
type Commit struct {
	Hash    string
	Short   string
	Subject string
	Author  string
	At      string
}

// DiffCommits liest die Commits des Branches, neueste zuerst.
func DiffCommits(repo, base, branch string) ([]Commit, error) {
	stdout, stderr, code, err := git([]string{
		"log", "-z", "--format=%H%x1f%h%x1f%an%x1f%aI%x1f%s", base + ".." + branch,
	}, repo)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, failf("Commits von %s sind nicht lesbar: %s", branch, gitDetail(stdout, stderr))
	}
	var commits []Commit
	for _, record := range strings.Split(stdout, "\x00") {
		if strings.TrimSpace(record) == "" {
			continue
		}
		fields := strings.SplitN(record, "\x1f", 5)
		if len(fields) != 5 {
			continue
		}
		commits = append(commits, Commit{
			Hash:    fields[0],
			Short:   fields[1],
			Author:  fields[2],
			At:      fields[3],
			Subject: fields[4],
		})
	}
	return commits, nil
}

// DiffText liefert den farbfreien Diff einer Datei gegen die Merge-Basis.
func DiffText(repo, base, branch, path string) (string, error) {
	stdout, stderr, code, err := git([]string{
		"diff", "--no-color", "--no-ext-diff", base + "..." + branch, "--", path,
	}, repo)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", failf("Diff für %s ist nicht lesbar: %s", path, gitDetail(stdout, stderr))
	}
	return stdout, nil
}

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

// isDir prüft, ob der Pfad auf ein Verzeichnis verweist.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
