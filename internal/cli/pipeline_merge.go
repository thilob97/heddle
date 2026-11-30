// Testmuster und Merge-Stand-Prüfung für `handover`: was als Logik ohne Test
// gilt und ob der Branch konfliktfrei auf die Basis merged.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// testPolicy hält Test- und Logikpfade sowie die Herkunft der Richtlinie.
type testPolicy struct {
	logic  []string
	tests  []string
	source string
}

var defaultLogic = []string{"mods/*/**/*.js", "!mods/*/views/**"}
var defaultTests = []string{"mods/*/test/**"}

// loadTestPolicy liest die Prüfrichtlinie des Repos samt Fehlertexten.
func loadTestPolicy(repo string) (*testPolicy, error) {
	root, ok := reports.GitCheckout(repo)
	if !ok {
		root = repo
	}
	path := filepath.Join(root, ".fabric", "testpolicy.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &testPolicy{logic: append([]string(nil), defaultLogic...),
				tests: append([]string(nil), defaultTests...), source: "Standardmuster"}, nil
		}
		return nil, fmt.Errorf("Testmuster %s ist nicht lesbar: %v", path, err)
	}
	value, err := jsonv.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("Testmuster %s: ungültiges JSON (%v)", path, err)
	}
	if !value.IsObject() {
		return nil, fmt.Errorf("Testmuster %s: erwartet ein JSON-Objekt", path)
	}
	logic, err := policyPatterns(value, "logic", path)
	if err != nil {
		return nil, err
	}
	tests, err := policyPatterns(value, "tests", path)
	if err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = path
	}
	return &testPolicy{logic: logic, tests: tests, source: absolute}, nil
}

func policyPatterns(data jsonv.Value, key, path string) ([]string, error) {
	value, found := data.Obj.Get(key)
	if !found {
		if key == "logic" {
			return append([]string(nil), defaultLogic...), nil
		}
		return append([]string(nil), defaultTests...), nil
	}
	if !value.IsList() {
		return nil, fmt.Errorf("Testmuster %s: Feld %s muss eine Liste von Mustern sein", path, jsonv.Quote(key))
	}
	items := value.ItemsOrNil()
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.Kind != jsonv.StringKind {
			return nil, fmt.Errorf("Testmuster %s: Feld %s muss eine Liste von Mustern sein", path, jsonv.Quote(key))
		}
		out = append(out, item.Text)
	}
	return out, nil
}

// classifyPolicy teilt Pfade in Logik- und Testdateien.
func classifyPolicy(policy *testPolicy, paths []string) ([]string, []string) {
	var logic, tests []string
	for _, raw := range paths {
		path := normalizePolicyPath(raw)
		if path == "" {
			continue
		}
		if matchesPolicy(policy.logic, path) {
			logic = append(logic, raw)
		}
		if matchesPolicy(policy.tests, path) {
			tests = append(tests, raw)
		}
	}
	return logic, tests
}

func normalizePolicyPath(path string) string {
	value := strings.ReplaceAll(path, string(filepath.Separator), "/")
	for strings.HasPrefix(value, "./") {
		value = value[2:]
	}
	return value
}

func matchesPolicy(patterns []string, path string) bool {
	included := false
	for _, entry := range patterns {
		if entry == "" {
			continue
		}
		excluded := strings.HasPrefix(entry, "!")
		pattern := entry
		if excluded {
			pattern = entry[1:]
		}
		if pattern == "" {
			continue
		}
		if !translatePattern(pattern).MatchString(path) {
			continue
		}
		if excluded {
			return false
		}
		included = true
	}
	return included
}

var patternCache = map[string]*regexp.Regexp{}

func translatePattern(pattern string) *regexp.Regexp {
	if compiled, ok := patternCache[pattern]; ok {
		return compiled
	}
	var out strings.Builder
	out.WriteString("^")
	index := 0
	for index < len(pattern) {
		switch {
		case strings.HasPrefix(pattern[index:], "**/"):
			out.WriteString("(?:.*/)?")
			index += 3
		case strings.HasPrefix(pattern[index:], "**"):
			out.WriteString(".*")
			index += 2
		case pattern[index] == '*':
			out.WriteString("[^/]*")
			index++
		case pattern[index] == '?':
			out.WriteString("[^/]")
			index++
		default:
			out.WriteString(regexp.QuoteMeta(string(pattern[index])))
			index++
		}
	}
	out.WriteString("$")
	compiled, err := regexp.Compile(out.String())
	if err != nil {
		compiled = regexp.MustCompile("a^")
	}
	patternCache[pattern] = compiled
	return compiled
}

// diffPaths liefert die geänderten Pfade zwischen Basis und Branch.
func diffPaths(repo, base, branch string) ([]string, error) {
	basis, err := mergeBase(repo, base, branch)
	if err != nil {
		return nil, err
	}
	out, code := gitText(repo, "diff", "--name-only", "-z", basis, branch)
	if code != 0 {
		return nil, fmt.Errorf("Dateien von %s sind nicht lesbar: %s", branch, gitDetail(out))
	}
	return nulPaths(out), nil
}

// mergeBase liefert die Merge-Basis von Basis und Branch.
func mergeBase(repo, base, branch string) (string, error) {
	out, code := gitText(repo, "merge-base", base, branch)
	basis := strings.TrimSpace(out)
	if code != 0 || basis == "" {
		return "", fmt.Errorf("Merge-Basis von %s und %s ist nicht bestimmbar: %s",
			base, branch, gitDetail(out))
	}
	return basis, nil
}

func gitDetail(out string) string {
	detail := strings.TrimSpace(out)
	if detail == "" {
		detail = "unbekannter Fehler"
	}
	return detail
}

func nulPaths(out string) []string {
	var paths []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			paths = append(paths, name)
		}
	}
	return paths
}

// mergeState liefert Tree und Konfliktdateien, ohne etwas zu schreiben.
func mergeState(repo, base, branch string) (string, []string, error) {
	out, code := gitText(repo, "merge-tree", "--write-tree", base, branch)
	lines := splitTextLines(out)
	if code == 0 {
		if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
			return "", nil, fmt.Errorf(
				"Merge-Prüfung von %s gegen %s lieferte keinen Tree: %s",
				branch, base, gitDetail(out))
		}
		return strings.TrimSpace(lines[0]), nil, nil
	}
	var paths []string
	for _, line := range lines {
		meta, path, found := strings.Cut(line, "\t")
		if !found || path == "" {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 || (fields[2] != "1" && fields[2] != "2" && fields[2] != "3") {
			continue
		}
		if !containsEqual(paths, path) {
			paths = append(paths, path)
		}
	}
	if len(paths) > 0 {
		return "", paths, nil
	}
	return "", nil, fmt.Errorf("Merge-Prüfung von %s gegen %s ist fehlgeschlagen: %s",
		branch, base, gitDetail(out))
}

func splitTextLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// revParse löst eine Referenz zum Commit-Hash auf.
func revParse(repo, ref string) (string, error) {
	out, code := gitText(repo, "rev-parse", "--verify", ref+"^{commit}")
	sha := strings.TrimSpace(out)
	if code != 0 || sha == "" {
		return "", fmt.Errorf("%s ist nicht auflösbar: %s", ref, gitDetail(out))
	}
	return sha, nil
}

// mergeCommit erzeugt den Merge-Commit aus Tree, Basis und Branch.
func mergeCommit(repo, tree, base, branch, message string) (string, error) {
	out, code := gitText(repo, "commit-tree", tree, "-p", base, "-p", branch, "-m", message)
	sha := strings.TrimSpace(out)
	if code != 0 || sha == "" {
		return "", fmt.Errorf("Merge-Commit für %s konnte nicht erzeugt werden: %s",
			tree, gitDetail(out))
	}
	return sha, nil
}

// createDetachedWorktree legt einen abgelösten Worktree für den Commit an.
func createDetachedWorktree(repo, folder, commit string) error {
	if err := os.MkdirAll(filepath.Dir(folder), 0o777); err != nil {
		return err
	}
	out, code := gitText(repo, "worktree", "add", "--detach", folder, commit)
	if code != 0 {
		return fmt.Errorf("Worktree %s konnte nicht angelegt werden: %s", folder, gitDetail(out))
	}
	return nil
}

// removeWorktree entfernt den Worktree; ein Fehler genügt für prune.
func removeWorktree(repo, folder string) {
	if folder != "" {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			out, code := gitText(repo, "worktree", "remove", "--force", folder)
			if code != 0 {
				// Ein Fehler beim Entfernen wird übergangen; prune räumt den Rest auf.
				_ = out
			}
		}
	}
	_, _ = gitText(repo, "worktree", "prune")
}

var mergeWorktreeRE = regexp.MustCompile(`^heddle-merge-.+-(\d+)-(\d+)$`)

// pruneMergeWorktrees räumt alte Merge-Worktrees auf und liefert deren Anzahl.
func pruneMergeWorktrees(repo string, now float64) int {
	out, code := gitText(repo, "worktree", "list", "--porcelain")
	if code != 0 {
		return 0
	}
	removed := 0
	for _, line := range splitTextLines(out) {
		if !strings.HasPrefix(line, "worktree ") {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		match := mergeWorktreeRE.FindStringSubmatch(filepath.Base(path))
		if match == nil {
			continue
		}
		pid, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		ns, err := strconv.ParseInt(match[2], 10, 64)
		if err != nil {
			continue
		}
		age := now - float64(ns)/1e9
		if pidAlive(pid) && age < 12*3600 {
			continue
		}
		_, _ = gitText(repo, "worktree", "remove", "--force", path)
		removed++
	}
	if removed > 0 {
		_, _ = gitText(repo, "worktree", "prune")
	}
	return removed
}

func pidAlive(pid int) bool { return proc.Alive(pid) }

// verifyMergeState prüft die Pipeline im temporären Merge-Worktree, der immer
// aufgeräumt wird.
func verifyMergeState(db *store.DB, shell *ticketShell, ref, tree string) (pipeline.Result, error) {
	repo := shell.repo
	pruneMergeWorktrees(repo, float64(time.Now().UnixNano())/1e9)
	commit, err := mergeCommit(repo, tree, ref, textField(shell.ticket, "branch"),
		"heddle: Merge-Stand "+shell.id+" prüfen")
	if err != nil {
		return pipeline.Result{}, err
	}
	folder := filepath.Join(os.TempDir(), fmt.Sprintf("heddle-merge-%s-%d-%d",
		shell.id, os.Getpid(), time.Now().UnixNano()))
	defer removeWorktree(repo, folder)
	if err := createDetachedWorktree(repo, folder, commit); err != nil {
		return pipeline.Result{}, err
	}
	return pipeline.Run(db, folder, pipeline.RunOptions{
		Trigger: "verify",
		Ticket:  &shell.id,
		Repo:    shell.repo,
	})
}

// mergeRecord baut den Merge-Eintrag des Tickets aus Tree, Head und Bericht.
func mergeRecord(shell *ticketShell, ref, tree, head string, report pipeline.Result) (*jsonv.Object, error) {
	repo := shell.repo
	base, err := revParse(repo, ref)
	if err != nil {
		return nil, err
	}
	at, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	remoteBase := ""
	if out, code := gitText(repo, "rev-parse", "--verify",
		"refs/remotes/origin/"+textField(shell.ticket, "base")); code == 0 {
		remoteBase = strings.TrimSpace(out)
	}
	return jsonv.New().
		Set("tree", tree).
		Set("base", base).
		Set("base_ref", ref).
		Set("remote_base", strings.TrimSpace(remoteBase)).
		Set("branch", head).
		Set("state", report.State).
		Set("at", at).
		Set("tail", report.Tail), nil
}
