// Package gitflow bildet die Git-Abläufe der Python-CLI nach: Branches und
// Worktrees anlegen, Merge-Stände prüfen, mergen, pushen und aufräumen.
// Aufrufe, Argumente und Fehlertexte sind die von fablib/git.py.
package gitflow

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Error ist ein erwarteter Fehler; die CLI zeigt ihn als „Fehler: …“.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func failf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

const (
	gitTimeout  = 120 * time.Second
	ghTimeout   = 60 * time.Second
	pushTimeout = 600 * time.Second
)

// gitOutput entspricht Pythons Textmodus: CRLF und CR werden zu LF.
func gitOutput(raw []byte) string {
	text := string(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// command führt ein Programm aus und liefert Ausgabe und Exit-Code. Ein
// fehlendes Programm oder ein Zeitlimit ergibt err.
func command(program string, args []string, cwd string, timeout time.Duration) (string, string, int, error) {
	cmd := exec.Command(program, args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || os.IsNotExist(err) {
			return "", "", -1, errNotFound{program: program}
		}
		return "", "", -1, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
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
	case <-time.After(timeout):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		<-done
		return "", "", -1, errTimeout{program: program, args: args}
	}
}

type errNotFound struct{ program string }

func (e errNotFound) Error() string { return e.program + " fehlt" }

type errTimeout struct {
	program string
	args    []string
}

func (e errTimeout) Error() string {
	return e.program + " " + strings.Join(e.args, " ") + " hat zu lange gedauert"
}

// Git führt `git args...` in cwd aus und liefert Ausgabe und Exit-Code.
func Git(args []string, cwd string) (string, string, int, error) {
	stdout, stderr, code, err := command("git", args, cwd, gitTimeout)
	if err != nil {
		if _, ok := err.(errNotFound); ok {
			return "", "", -1, failf("git ist nicht installiert")
		}
		if _, ok := err.(errTimeout); ok {
			return "", "", -1, failf("git %s hat zu lange gedauert", strings.Join(args, " "))
		}
		return "", "", -1, err
	}
	return stdout, stderr, code, nil
}

// gitTimeoutRun führt mit einem eigenen Zeitlimit aus.
func gitTimeoutRun(args []string, cwd string, timeout time.Duration) (string, string, int, error) {
	stdout, stderr, code, err := command("git", args, cwd, timeout)
	if err != nil {
		if _, ok := err.(errNotFound); ok {
			return "", "", -1, failf("git ist nicht installiert")
		}
		if _, ok := err.(errTimeout); ok {
			return "", "", -1, failf("git %s hat zu lange gedauert", strings.Join(args, " "))
		}
		return "", "", -1, err
	}
	return stdout, stderr, code, nil
}

// gitText entspricht `result.stdout`; ein Fehler des Starts ergibt err.
func gitText(args []string, cwd string) (string, int, error) {
	stdout, _, code, err := Git(args, cwd)
	return stdout, code, err
}

// detail entspricht `stderr.strip() or stdout.strip() or "unbekannter Fehler"`.
func detail(stdout, stderr string) string {
	text := strings.TrimSpace(stderr)
	if text == "" {
		text = strings.TrimSpace(stdout)
	}
	if text == "" {
		text = "unbekannter Fehler"
	}
	return text
}

// Toplevel entspricht git.toplevel.
func Toplevel(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, code, err := gitText([]string{"rev-parse", "--show-toplevel"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// MainToplevel entspricht git.main_toplevel: Haupt-Checkout eines verlinkten
// Worktrees, sonst Toplevel.
func MainToplevel(path string) string {
	top := Toplevel(path)
	if top == "" {
		return ""
	}
	stdout, code, err := gitText([]string{"rev-parse", "--path-format=absolute", "--git-common-dir"}, top)
	if err != nil || code != 0 {
		return top
	}
	common := strings.TrimSpace(stdout)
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

// Head entspricht git.head.
func Head(path string) string {
	if path == "" || !isDir(path) {
		return ""
	}
	stdout, code, err := gitText([]string{"rev-parse", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// Branch entspricht git.branch.
func Branch(path string) string {
	stdout, code, err := gitText([]string{"rev-parse", "--abbrev-ref", "HEAD"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// Dirty entspricht git.dirty: uncommittete Änderungen ohne unversionierte
// Dateien.
func Dirty(path string) string {
	stdout, code, err := gitText([]string{"status", "--porcelain", "--untracked-files=no"}, path)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// PendingPaths entspricht git.pending_paths: uncommittete Dateien inklusive
// Umbenennungs- und Kopierquellen.
func PendingPaths(path string) []string {
	stdout, code, err := gitText([]string{"status", "--porcelain", "-z", "--untracked-files=no"}, path)
	if err != nil || code != 0 {
		return nil
	}
	fields := strings.Split(stdout, "\x00")
	paths := []string{}
	index := 0
	for index < len(fields) {
		entry := fields[index]
		index++
		if entry == "" {
			continue
		}
		if len(entry) >= 3 {
			paths = append(paths, entry[3:])
		}
		prefix := entry
		if len(prefix) > 2 {
			prefix = prefix[:2]
		}
		if strings.Contains(prefix, "R") || strings.Contains(prefix, "C") {
			if index < len(fields) && fields[index] != "" {
				paths = append(paths, fields[index])
			}
			index++
		}
	}
	return paths
}

// BranchExists entspricht git.branch_exists.
func BranchExists(repo, name string) bool {
	_, code, err := gitText([]string{"show-ref", "--verify", "--quiet", "refs/heads/" + name}, repo)
	return err == nil && code == 0
}

// MergeBase entspricht git.merge_base.
func MergeBase(repo, base, branch string) (string, error) {
	stdout, stderr, code, err := Git([]string{"merge-base", base, branch}, repo)
	if err != nil {
		return "", err
	}
	basis := strings.TrimSpace(stdout)
	if code != 0 || basis == "" {
		return "", failf("Merge-Basis von %s und %s ist nicht bestimmbar: %s",
			base, branch, detail(stdout, stderr))
	}
	return basis, nil
}

// CommitCount entspricht git.commit_count.
func CommitCount(repo, base, branch string) (int, error) {
	stdout, stderr, code, err := Git([]string{"rev-list", "--count", base + ".." + branch}, repo)
	if err != nil {
		return 0, err
	}
	if code != 0 {
		return 0, failf("git rev-list --count %s..%s ist fehlgeschlagen: %s",
			base, branch, detail(stdout, stderr))
	}
	value, convErr := strconv.Atoi(strings.TrimSpace(stdout))
	if convErr != nil {
		return 0, failf("git rev-list --count %s..%s lieferte keine Zahl: %s",
			base, branch, pyRepr(strings.TrimSpace(stdout)))
	}
	return value, nil
}

// DiffPaths entspricht git.diff_paths.
func DiffPaths(repo, base, branch string) ([]string, error) {
	basis, err := MergeBase(repo, base, branch)
	if err != nil {
		return nil, err
	}
	stdout, stderr, code, err := Git([]string{"diff", "--name-only", "-z", basis, branch}, repo)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, failf("Dateien von %s sind nicht lesbar: %s", branch, detail(stdout, stderr))
	}
	return workflowNulPaths(stdout), nil
}

// DiffRangePaths entspricht git.diff_range_paths.
func DiffRangePaths(repo, older, newer string) ([]string, error) {
	stdout, stderr, code, err := Git([]string{"diff", "--name-only", "-z", older, newer}, repo)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, failf("git diff %s %s ist fehlgeschlagen: %s", older, newer, detail(stdout, stderr))
	}
	return workflowNulPaths(stdout), nil
}

// ResolveHead entspricht git.resolve_head: Branch-Spitze, bevorzugt aus dem
// Worktree.
func ResolveHead(repo, branch, worktree string) (string, error) {
	if worktree != "" && isDir(worktree) {
		if sha := Head(worktree); sha != "" {
			return sha, nil
		}
	}
	stdout, stderr, code, err := Git([]string{"rev-parse", "--verify", branch}, repo)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(stdout)
	if code != 0 || sha == "" {
		return "", failf("Branch %s ist nicht auflösbar: %s", branch, detail(stdout, stderr))
	}
	return sha, nil
}

// MergeState entspricht git.merge_state: (tree, Konfliktdateien); schreibt
// nichts.
func MergeState(repo, base, branch string) (string, []string, error) {
	stdout, stderr, code, err := gitTimeoutRun([]string{"merge-tree", "--write-tree", base, branch}, repo, pushTimeout)
	if err != nil {
		return "", nil, err
	}
	if code == 0 {
		lines := splitLines(stdout)
		if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
			return "", nil, failf("Merge-Prüfung von %s gegen %s lieferte keinen Tree: %s",
				branch, base, detail(stdout, stderr))
		}
		return strings.TrimSpace(lines[0]), nil, nil
	}
	paths := []string{}
	for _, line := range splitLines(stdout) {
		meta, path, found := strings.Cut(line, "\t")
		if !found || path == "" {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 || (fields[2] != "1" && fields[2] != "2" && fields[2] != "3") {
			continue
		}
		if !containsString(paths, path) {
			paths = append(paths, path)
		}
	}
	if len(paths) > 0 {
		return "", paths, nil
	}
	return "", nil, failf("Merge-Prüfung von %s gegen %s ist fehlgeschlagen: %s",
		branch, base, detail(stdout, stderr))
}

// MergeConflicts entspricht git.merge_conflicts.
func MergeConflicts(repo, base, branch string) ([]string, error) {
	_, paths, err := MergeState(repo, base, branch)
	return paths, err
}

// RevParse entspricht git.rev_parse.
func RevParse(repo, ref string) (string, error) {
	stdout, stderr, code, err := Git([]string{"rev-parse", "--verify", ref + "^{commit}"}, repo)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(stdout)
	if code != 0 || sha == "" {
		return "", failf("%s ist nicht auflösbar: %s", ref, detail(stdout, stderr))
	}
	return sha, nil
}

// TreeSHA entspricht git.tree_sha.
func TreeSHA(repo, ref string) (string, error) {
	stdout, stderr, code, err := Git([]string{"rev-parse", "--verify", ref + "^{tree}"}, repo)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(stdout)
	if code != 0 || sha == "" {
		return "", failf("Tree von %s ist nicht auflösbar: %s", ref, detail(stdout, stderr))
	}
	return sha, nil
}

// MergeCommit entspricht git.merge_commit.
func MergeCommit(repo, tree, base, branch, message string) (string, error) {
	stdout, stderr, code, err := Git([]string{"commit-tree", tree, "-p", base, "-p", branch, "-m", message}, repo)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(stdout)
	if code != 0 || sha == "" {
		return "", failf("Merge-Commit für %s konnte nicht erzeugt werden: %s", tree, detail(stdout, stderr))
	}
	return sha, nil
}

// CreateDetachedWorktree entspricht git.create_detached_worktree.
func CreateDetachedWorktree(repo, folder, commit string) error {
	folder = absUserPath(folder)
	if err := os.MkdirAll(filepath.Dir(folder), 0o777); err != nil {
		return err
	}
	stdout, stderr, code, err := Git([]string{"worktree", "add", "--detach", folder, commit}, repo)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("Worktree %s konnte nicht angelegt werden: %s", folder, detail(stdout, stderr))
	}
	return nil
}

// BaseBranch entspricht git.base_branch.
func BaseBranch(path string) string {
	top := Toplevel(path)
	if top == "" {
		return ""
	}
	stdout, code, err := gitText([]string{"symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"}, top)
	name := ""
	if err == nil && code == 0 {
		name = strings.TrimSpace(stdout)
	}
	if name != "" {
		if index := strings.Index(name, "/"); index >= 0 {
			name = name[index+1:]
		}
		if name != "" && BranchExists(top, name) {
			return name
		}
	}
	if BranchExists(top, "main") {
		return "main"
	}
	if BranchExists(top, "master") {
		return "master"
	}
	return ""
}

// CreateWorktree entspricht git.create_worktree; ein schon passender Worktree
// wird weiterverwendet.
func CreateWorktree(repo, folder, branch, start string) (string, error) {
	folder = absUserPath(folder)
	if isDir(folder) {
		if Branch(folder) == branch {
			return folder, nil
		}
		entries, err := os.ReadDir(folder)
		if err == nil && len(entries) > 0 {
			return "", failf("Worktree-Pfad ist belegt: %s", folder)
		}
	}
	if err := os.MkdirAll(filepath.Dir(folder), 0o777); err != nil {
		return "", err
	}
	var args []string
	if BranchExists(repo, branch) {
		args = []string{"worktree", "add", folder, branch}
	} else {
		args = []string{"worktree", "add", "-b", branch, folder, start}
	}
	stdout, stderr, code, err := Git(args, repo)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", failf("Worktree %s konnte nicht angelegt werden: %s", folder, detail(stdout, stderr))
	}
	return folder, nil
}

// RemoveWorktree entspricht git.remove_worktree.
func RemoveWorktree(repo, folder string) error {
	if folder != "" && isDir(folder) {
		stdout, stderr, code, err := Git([]string{"worktree", "remove", "--force", folder}, repo)
		if err != nil {
			return err
		}
		if code != 0 {
			return failf("Worktree %s konnte nicht entfernt werden: %s", folder, detail(stdout, stderr))
		}
	}
	_, _, _, _ = Git([]string{"worktree", "prune"}, repo)
	return nil
}

// mergeWorktreeRE entspricht git._MERGE_WORKTREE.
var mergeWorktreeRE = regexp.MustCompile(`^heddle-merge-.+-([0-9]+)-([0-9]+)$`)

// MergeWorktreeMaxAge entspricht git.MERGE_WORKTREE_MAX_AGE.
const MergeWorktreeMaxAge = 12 * 3600

// pidAlive entspricht git._pid_alive.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	if errors.Is(err, syscall.EPERM) {
		return true
	}
	return false
}

// PruneMergeWorktrees entspricht git.prune_merge_worktrees.
func PruneMergeWorktrees(repo string, now float64) int {
	stdout, _, code, err := Git([]string{"worktree", "list", "--porcelain"}, repo)
	if err != nil || code != 0 {
		return 0
	}
	removed := 0
	for _, line := range splitLines(stdout) {
		if !strings.HasPrefix(line, "worktree ") {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		match := mergeWorktreeRE.FindStringSubmatch(filepath.Base(path))
		if match == nil {
			continue
		}
		pid, _ := strconv.Atoi(match[1])
		stamp, _ := strconv.ParseInt(match[2], 10, 64)
		age := now - float64(stamp)/1e9
		if pidAlive(pid) && age < MergeWorktreeMaxAge {
			continue
		}
		_, _, _, _ = Git([]string{"worktree", "remove", "--force", path}, repo)
		removed++
	}
	if removed > 0 {
		_, _, _, _ = Git([]string{"worktree", "prune"}, repo)
	}
	return removed
}

// DeleteBranch entspricht git.delete_branch.
func DeleteBranch(repo, branch string) error {
	stdout, stderr, code, err := Git([]string{"branch", "-D", branch}, repo)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("Branch %s konnte nicht gelöscht werden: %s", branch, detail(stdout, stderr))
	}
	return nil
}

// MergeNoFF entspricht git.merge_no_ff.
func MergeNoFF(repo, branch, message string) (string, error) {
	stdout, stderr, code, err := gitTimeoutRun([]string{"merge", "--no-ff", "-m", message, branch}, repo, pushTimeout)
	if err != nil {
		return "", err
	}
	if code != 0 {
		out, _, _, _ := Git([]string{"diff", "--name-only", "--diff-filter=U"}, repo)
		files := []string{}
		for _, line := range splitLines(out) {
			if strings.TrimSpace(line) != "" {
				files = append(files, line)
			}
		}
		_, _, _, _ = Git([]string{"merge", "--abort"}, repo)
		if len(files) > 0 {
			return "", failf("Merge von %s scheiterte an Konflikten in %s; der Merge wurde abgebrochen",
				branch, strings.Join(files, ", "))
		}
		return "", failf("Merge von %s scheiterte: %s", branch, detail(stdout, stderr))
	}
	return Head(repo), nil
}

// ResetKeep entspricht git.reset_keep.
func ResetKeep(repo, commit string) (string, error) {
	stdout, stderr, code, err := gitTimeoutRun([]string{"reset", "--keep", commit}, repo, pushTimeout)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", failf("git reset --keep %s ist fehlgeschlagen: %s", commit, detail(stdout, stderr))
	}
	return Head(repo), nil
}

// Revert entspricht git.revert.
func Revert(repo, commit string) (string, error) {
	stdout, stderr, code, err := Git([]string{"rev-list", "--parents", "-n", "1", commit}, repo)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", failf("git rev-list %s ist fehlgeschlagen: %s", commit, detail(stdout, stderr))
	}
	fields := strings.Fields(stdout)
	args := []string{"revert", "--no-edit", commit}
	if len(fields) >= 3 {
		args = []string{"revert", "-m", "1", "--no-edit", commit}
	}
	stdout, stderr, code, err = gitTimeoutRun(args, repo, pushTimeout)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", failf("git revert %s ist fehlgeschlagen: %s", commit, detail(stdout, stderr))
	}
	return Head(repo), nil
}

// Fetch entspricht git.fetch.
func Fetch(repo, remote string) error {
	stdout, stderr, code, err := gitTimeoutRun([]string{"fetch", remote}, repo, pushTimeout)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("git fetch %s ist fehlgeschlagen: %s", remote, detail(stdout, stderr))
	}
	return nil
}

// BaseRef entspricht git.base_ref: lokal, sonst origin/<base>.
func BaseRef(repo, base string) (string, error) {
	stdout, _, code, err := Git([]string{"rev-parse", "--verify", base + "^{commit}"}, repo)
	if err == nil && code == 0 && strings.TrimSpace(stdout) != "" {
		return base, nil
	}
	if remote := RemoteRef(repo, "origin", base); remote != "" {
		return "origin/" + base, nil
	}
	return "", failf("Basis %s ist weder lokal noch als origin/%s vorhanden", base, base)
}

// RemoteRef entspricht git.remote_ref.
func RemoteRef(repo, remote, branch string) string {
	stdout, code, err := gitText([]string{"rev-parse", "--verify", "refs/remotes/" + remote + "/" + branch}, repo)
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// IsAncestor entspricht git.is_ancestor.
func IsAncestor(repo, ancestor, descendant string) bool {
	_, code, err := gitText([]string{"merge-base", "--is-ancestor", ancestor, descendant}, repo)
	return err == nil && code == 0
}

// Push entspricht git.push.
func Push(repo, remote, branch string) error {
	stdout, stderr, code, err := gitTimeoutRun([]string{"push", remote, branch}, repo, pushTimeout)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("git push %s %s ist fehlgeschlagen: %s", remote, branch, detail(stdout, stderr))
	}
	return nil
}

// PushDelete entspricht git.push_delete.
func PushDelete(repo, remote, branch string) error {
	stdout, stderr, code, err := gitTimeoutRun([]string{"push", remote, "--delete", branch}, repo, pushTimeout)
	if err != nil {
		return err
	}
	if code != 0 {
		text := detail(stdout, stderr)
		if strings.Contains(text, "remote ref does not exist") {
			return nil
		}
		return failf("git push %s --delete %s ist fehlgeschlagen: %s", remote, branch, text)
	}
	return nil
}

// Rebase entspricht git.rebase.
func Rebase(repo, upstream string) error {
	stdout, stderr, code, err := gitTimeoutRun([]string{"rebase", upstream}, repo, pushTimeout)
	if err != nil {
		return err
	}
	if code == 0 {
		return nil
	}
	_, _, _, _ = gitTimeoutRun([]string{"rebase", "--abort"}, repo, pushTimeout)
	return failf("git rebase %s ist fehlgeschlagen: %s", upstream, detail(stdout, stderr))
}

// MergeFFOnly entspricht git.merge_ff_only.
func MergeFFOnly(repo, ref string) error {
	stdout, stderr, code, err := gitTimeoutRun([]string{"merge", "--ff-only", ref}, repo, pushTimeout)
	if err != nil {
		return err
	}
	if code != 0 {
		return failf("Merge --ff-only %s ist fehlgeschlagen: %s", ref, detail(stdout, stderr))
	}
	return nil
}

// CommitPaths entspricht git.commit_paths: nur genannte Dateien committen,
// wenn der Basisbranch ausgecheckt ist.
func CommitPaths(path string, files []string, message string) bool {
	_, _, _, _ = Git([]string{"rev-parse", "--verify", "HEAD"}, path)
	folder := path
	if !isDir(folder) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return false
		}
		folder = filepath.Dir(absolute)
	}
	top := Toplevel(folder)
	if top == "" {
		return false
	}
	base := BaseBranch(top)
	if base == "" || Branch(top) != base {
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
	if _, _, code, err := Git(append([]string{"add", "--"}, rels...), top); err != nil || code != 0 {
		return false
	}
	_, _, code, err := Git(append([]string{"commit", "-m", message, "--"}, rels...), top)
	return err == nil && code == 0
}

// expandUser entspricht os.path.expanduser für `~` und `~/…`.
func expandUser(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + path[1:]
		}
	}
	return path
}

// absUserPath entspricht os.path.abspath(os.path.expanduser(path)).
func absUserPath(path string) string {
	absolute, err := filepath.Abs(expandUser(path))
	if err != nil {
		return expandUser(path)
	}
	return absolute
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func resolvePath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func workflowNulPaths(text string) []string {
	paths := []string{}
	for _, name := range strings.Split(text, "\x00") {
		if name != "" {
			paths = append(paths, name)
		}
	}
	return paths
}

func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// pyRepr entspricht pythons repr() für einfache Zeichenketten.
func pyRepr(text string) string {
	var out strings.Builder
	out.WriteByte('\'')
	for _, runeValue := range text {
		switch runeValue {
		case '\\':
			out.WriteString(`\\`)
		case '\'':
			out.WriteString(`\'`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			out.WriteRune(runeValue)
		}
	}
	out.WriteByte('\'')
	return out.String()
}
