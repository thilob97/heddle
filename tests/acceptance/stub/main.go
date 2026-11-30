// Command stub ist das eine Hilfsprogramm der Abnahmesuite. Es wird in
// TestMain gebaut und je Test unter dem Namen kopiert, den heddle aufruft:
// hc, herdr-app, gh, launchctl, systemctl, schtasks und git. Das Verhalten
// hängt am eigenen Namen und an Umgebungsvariablen; jede Fixture ist eine
// Datei oder ein Schalter, nie ein eigener Skripttext.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/filelock"
)

func main() {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	args := os.Args[1:]
	switch name {
	case "hc":
		os.Exit(hc(args))
	case "herdr-app":
		os.Exit(herdr(args))
	case "gh":
		os.Exit(gh(args))
	case "launchctl":
		logText("LAUNCHCTL_LOG", args)
		if os.Getenv("LAUNCHCTL_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "nicht geladen")
			os.Exit(1)
		}
		os.Exit(0)
	case "systemctl":
		logText("SYSTEMCTL_LOG", args)
		if os.Getenv("SYSTEMCTL_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "kein systemd")
			os.Exit(1)
		}
		os.Exit(0)
	case "schtasks":
		os.Exit(schtasks(args))
	case "git":
		os.Exit(gitStub(args))
	case "lock-holder":
		os.Exit(lockHolder())
	default:
		// `true` und jeder andere Alias sind ein stiller Erfolg.
		os.Exit(0)
	}
}

// lockHolder hält die Ablagesperre wie store.locked und wartet auf stdin.
// Er schreibt dieselbe Halterdatei, damit Meldungen PID und Befehl nennen.
func lockHolder() int {
	home := os.Getenv("HEDDLE_HOME")
	if home == "" {
		fmt.Fprintln(os.Stderr, "lock-holder: HEDDLE_HOME fehlt")
		return 1
	}
	handle, err := os.OpenFile(filepath.Join(home, "lock"),
		os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o666)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lock-holder:", err)
		return 1
	}
	defer handle.Close()
	if err := filelock.Lock(handle); err != nil {
		fmt.Fprintln(os.Stderr, "lock-holder:", err)
		return 1
	}
	defer filelock.Unlock(handle)
	holderPath := filepath.Join(home, "lock.holder")
	payload := map[string]any{
		"pid":     os.Getpid(),
		"command": strings.Join(os.Args, " "),
		"started": float64(time.Now().UnixNano()) / 1e9,
	}
	if data, err := json.Marshal(payload); err == nil {
		_ = os.WriteFile(holderPath, append(data, '\n'), 0o666)
	}
	defer os.Remove(holderPath)
	fmt.Println("locked")
	_ = os.Stdout.Sync()
	_, _ = io.Copy(io.Discard, os.Stdin)
	return 0
}

// logArgs schreibt den Aufruf als eine JSON-Zeile an das Protokoll.
func logArgs(variable string, args []string) {
	path := os.Getenv(variable)
	if path == "" {
		return
	}
	line, err := json.Marshal(args)
	if err != nil {
		return
	}
	handle, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return
	}
	defer handle.Close()
	_, _ = handle.Write(append(line, '\n'))
}

// logText schreibt den Aufruf als eine Zeile mit Leerzeichen, wie
// `printf '%s\n' "$*"` der Shell-Stubs.
func logText(variable string, args []string) {
	path := os.Getenv(variable)
	if path == "" {
		return
	}
	handle, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return
	}
	defer handle.Close()
	_, _ = handle.Write([]byte(strings.Join(args, " ") + "\n"))
}

// readJSON liest eine JSON-Datei; ein Fehler liefert den Vorgabewert.
func readJSON(path string) any {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil
	}
	return value
}

// writeJSON schreibt einen Wert als kompakte JSON-Zeile.
func writeJSON(value any) {
	data, err := json.Marshal(value)
	if err != nil {
		fmt.Println("{}")
		return
	}
	fmt.Println(string(data))
}

func touch(path string) {
	if path == "" {
		return
	}
	handle, err := os.Create(path)
	if err == nil {
		handle.Close()
	}
}

func waitFor(path string) {
	if path == "" {
		return
	}
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ---------------------------------------------------------------------- hc

func hc(args []string) int {
	logArgs("HC_LOG", args)
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "ls":
		fixture := os.Getenv("HC_LS")
		if fixture != "" {
			if data, err := os.ReadFile(fixture); err == nil {
				_, _ = os.Stdout.Write(data)
				return 0
			}
		}
		fmt.Print(`{"terminals": []}`)
		return 0
	case "get":
		entries, _ := readJSON(os.Getenv("HC_GET")).(map[string]any)
		var row any
		if len(args) > 1 {
			row = entries[args[1]]
		}
		if row == nil {
			row = map[string]any{}
		}
		writeJSON(row)
		return 0
	case "read":
		entries, _ := readJSON(os.Getenv("HC_READ")).(map[string]any)
		text := ""
		if len(args) > 1 {
			if value, ok := entries[args[1]].(string); ok {
				text = value
			}
		}
		writeJSON(map[string]string{"text": text})
		return 0
	case "run":
		fail := os.Getenv("HC_RUN_FAIL") != ""
		left := 0
		if times := os.Getenv("HC_RUN_FAIL_TIMES"); times != "" {
			raw, err := os.ReadFile(times)
			if err == nil {
				if parsed, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
					left = parsed
				}
			}
		}
		if fail || left > 0 {
			if left > 0 {
				_ = os.WriteFile(os.Getenv("HC_RUN_FAIL_TIMES"), []byte(strconv.Itoa(left-1)), 0o666)
			}
			fmt.Fprintln(os.Stderr, "Start fehlgeschlagen")
			return 1
		}
		touch(os.Getenv("HC_RUN_STARTED"))
		if release := os.Getenv("HC_RUN_RELEASE"); release != "" {
			waitFor(release)
		}
		fmt.Println(`{"address": "t900", "name": "stub", "state": "live"}`)
		return 0
	case "send":
		marker := os.Getenv("HC_SEND_FAIL_ONCE")
		if marker != "" && !contains(args, "--force") {
			if _, err := os.Stat(marker); err != nil {
				touch(marker)
				fmt.Fprintln(os.Stderr, "hc send: blockiert")
				return 1
			}
		}
		return 0
	case "kill":
		if os.Getenv("HC_KILL_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "hc kill: Terminal beendet nicht")
			return 1
		}
		touch(os.Getenv("HC_KILL_STARTED"))
		if release := os.Getenv("HC_KILL_RELEASE"); release != "" {
			waitFor(release)
		}
		return 0
	}
	return 0
}

func contains(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ herdr

func herdr(args []string) int {
	logArgs("HERDR_LOG", args)
	if os.Getenv("HERDR_APP_FAIL") != "" {
		fmt.Fprintln(os.Stderr, "herdr-app: kein Fenster")
		return 1
	}
	if len(args) > 0 && args[0] == "check" {
		if os.Getenv("HERDR_CHECK_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "mod rot")
			return 1
		}
		return 0
	}
	if len(args) > 1 && args[0] == "shot" {
		path, err := filepath.Abs(args[1])
		if err != nil {
			path = args[1]
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			fmt.Fprintln(os.Stderr, "herdr-app: kein Verzeichnis")
			return 1
		}
		if err := os.WriteFile(path, append([]byte("\x89PNG\r\n\x1a\n"), []byte("stub")...), 0o666); err != nil {
			fmt.Fprintln(os.Stderr, "herdr-app: kein Bild")
			return 1
		}
		fmt.Println(path)
		return 0
	}
	if len(args) == 0 {
		if os.Getenv("HERDR_APP_SLEEP") != "" {
			time.Sleep(60 * time.Second)
		}
		return 0
	}
	if args[0] == "ls" {
		fixture := os.Getenv("HERDR_LS")
		if fixture != "" {
			if data, err := os.ReadFile(fixture); err == nil {
				_, _ = os.Stdout.Write(data)
				return 0
			}
		}
		fmt.Print(`{"spaces": []}`)
		return 0
	}
	if args[0] == "do" {
		fmt.Println(`{"ok": true}`)
		return 0
	}
	return 0
}

// --------------------------------------------------------------------- gh

const ghURL = "https://github.com/test/repo/pull/7"

type ghState struct {
	path string
}

func (s ghState) read() string {
	if s.path == "" {
		return ""
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (s ghState) write(value string) {
	if s.path == "" {
		return
	}
	_ = os.WriteFile(s.path, []byte(value), 0o666)
}

func bareHead(name string) string {
	bare := os.Getenv("GH_BARE")
	if bare == "" || name == "" {
		return ""
	}
	out, err := exec.Command("git", "--git-dir", bare, "rev-parse", "refs/heads/"+name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// mergeIntoBare bringt das Bare-main auf den gemergten Stand; mit
// GH_MERGE_COMMIT entsteht ein echter Merge-Commit.
func mergeIntoBare() {
	bare := os.Getenv("GH_BARE")
	head := bareHead(os.Getenv("GH_HEAD"))
	if bare == "" || head == "" {
		return
	}
	base := bareHead("main")
	target := head
	if os.Getenv("GH_MERGE_COMMIT") != "" && base != "" {
		tree, err := exec.Command("git", "--git-dir", bare, "merge-tree", "--write-tree", base, head).Output()
		if err == nil {
			treeSHA := strings.TrimSpace(strings.SplitN(string(tree), "\n", 2)[0])
			if treeSHA != "" {
				commit, err := exec.Command("git", "--git-dir", bare,
					"-c", "user.name=Test", "-c", "user.email=test@example.com",
					"commit-tree", treeSHA, "-p", base, "-p", head, "-m", "Merge PR").Output()
				if err == nil {
					target = strings.TrimSpace(string(commit))
				}
			}
		}
	}
	_ = exec.Command("git", "--git-dir", bare, "update-ref", "refs/heads/main", target).Run()
}

func gh(args []string) int {
	logArgs("GH_LOG", args)
	state := ghState{path: os.Getenv("GH_STATE")}
	has := func(prefix ...string) bool {
		if len(args) < len(prefix) {
			return false
		}
		for index, word := range prefix {
			if args[index] != word {
				return false
			}
		}
		return true
	}
	fields := func() []string {
		for index, arg := range args {
			if arg == "--json" && index+1 < len(args) {
				return strings.Split(args[index+1], ",")
			}
		}
		return nil
	}
	hasField := func(name string) bool {
		for _, field := range fields() {
			if field == name {
				return true
			}
		}
		return false
	}
	switch {
	case has("auth", "status"):
		if os.Getenv("GH_AUTH_FAIL") != "" {
			return 1
		}
		return 0
	case has("pr", "view"):
		if os.Getenv("GH_VIEW_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "PR-Ansicht nicht verfügbar")
			return 1
		}
		current := state.read()
		if current == "" {
			if fallback := os.Getenv("GH_STATE_DEFAULT"); fallback != "" {
				current = fallback
			} else {
				fmt.Fprintln(os.Stderr, "no pull requests found")
				return 1
			}
		}
		if hasField("mergeCommit") {
			oid := os.Getenv("GH_MERGE_OID")
			if oid == "" {
				oid = os.Getenv("GH_COMMIT")
			}
			if oid == "" && os.Getenv("GH_MERGE_COMMIT") != "" {
				oid = bareHead("main")
			}
			if oid == "" {
				oid = bareHead(os.Getenv("GH_HEAD"))
			}
			payload := map[string]any{"state": current, "number": 7, "mergeCommit": nil}
			if oid != "" {
				payload["mergeCommit"] = map[string]string{"oid": oid}
			}
			writeJSON(payload)
			return 0
		}
		if hasField("url") {
			fmt.Println(ghURL)
			return 0
		}
		if hasField("state") {
			fmt.Println(current)
			return 0
		}
		if len(args) > 0 {
			switch args[len(args)-1] {
			case ".url":
				fmt.Println(ghURL)
				return 0
			case ".state":
				fmt.Println(current)
				return 0
			}
		}
		writeJSON(map[string]any{"state": current, "number": 7, "mergeCommit": nil})
		return 0
	case has("pr", "create"):
		if os.Getenv("GH_CREATE_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "create abgelehnt")
			return 1
		}
		touch(os.Getenv("GH_CREATE_STARTED"))
		if release := os.Getenv("GH_CREATE_RELEASE"); release != "" {
			waitFor(release)
		}
		state.write("OPEN")
		fmt.Println(ghURL)
		return 0
	case has("pr", "merge"):
		if os.Getenv("GH_MERGE_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "merge abgelehnt")
			return 1
		}
		state.write("MERGED")
		mergeIntoBare()
		fmt.Println("merged")
		return 0
	case has("issue", "view"):
		number := 0
		if len(args) > 2 {
			number, _ = strconv.Atoi(args[2])
		}
		stateName := os.Getenv("GH_ISSUE_STATE")
		if stateName == "" {
			stateName = "OPEN"
		}
		title := os.Getenv("GH_ISSUE_TITLE")
		if title == "" {
			title = "Issue Titel"
		}
		body := os.Getenv("GH_ISSUE_BODY")
		if body == "" {
			body = "Issue Body"
		}
		writeJSON(map[string]any{
			"number": number,
			"title":  title,
			"body":   body,
			"url":    fmt.Sprintf("https://github.com/test/repo/issues/%d", number),
			"state":  stateName,
		})
		return 0
	case has("issue", "list"):
		writeJSON([]map[string]any{
			{"number": 12, "title": "Erster Fehler", "url": "https://github.com/test/repo/issues/12"},
			{"number": 13, "title": "Zweiter Fehler", "url": "https://github.com/test/repo/issues/13"},
		})
		return 0
	}
	return 0
}

// --------------------------------------------------------------- schtasks

func schtasks(args []string) int {
	logText("SCHTASKS_LOG", args)
	joined := strings.Join(args, " ")
	task := os.Getenv("SCHTASKS_TASK")
	switch {
	case strings.Contains(joined, "/Query"):
		if task == "" {
			return 1
		}
		if _, err := os.Stat(task); err != nil {
			return 1
		}
	case strings.Contains(joined, "/Create"):
		touch(task)
	case strings.Contains(joined, "/Delete"):
		if task != "" {
			_ = os.Remove(task)
		}
	}
	return 0
}

// ------------------------------------------------------------------- git

func gitStub(args []string) int {
	real := os.Getenv("GIT_REAL")
	if len(args) >= 2 && args[0] == "branch" && args[1] == "-D" &&
		os.Getenv("GIT_FAIL_BRANCH_DELETE") != "" {
		fmt.Fprintln(os.Stderr, "Branch kann nicht gelöscht werden")
		return 1
	}
	if len(args) >= 3 && args[0] == "push" && args[2] == "--delete" &&
		os.Getenv("GIT_FAIL_PUSH_DELETE") != "" {
		fmt.Fprintln(os.Stderr, "Aufräumen verweigert")
		return 1
	}
	if len(args) >= 2 && args[0] == "worktree" && args[1] == "add" {
		if release := os.Getenv("GIT_WORKTREE_RELEASE"); release != "" {
			touch(os.Getenv("GIT_WORKTREE_STARTED"))
			waitFor(release)
		}
	}
	if real == "" {
		fmt.Fprintln(os.Stderr, "git-Stub: GIT_REAL fehlt")
		return 1
	}
	command := exec.Command(real, args...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		return 1
	}
	return 0
}
