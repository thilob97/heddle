// GitHub-Aufrufe der Python-CLI (`gh`): Issues lesen, PRs anlegen, mergen und
// prüfen. Fehlende oder abgelehnte Aufrufe werden wie dort zu deutschen
// Fehlern.
package gitflow

import (
	"regexp"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/pyjson"
)

// timeoutDuration bildet die Sekundengrenzen der Python-Aufrufe ab.
func timeoutDuration(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

// githubURL entspricht git.GITHUB_URL.
var githubURL = regexp.MustCompile(`^(?:https?://(?:[^@/]+@)?github\.com/|ssh://(?:[^@/]+@)?github\.com/|(?:[^@/]+@)?github\.com:)`)

// prURLRE entspricht dem URL-Muster in gh_pr_create.
var prURLRE = regexp.MustCompile(`https://\S+/pull/[0-9]+`)

// GitHubURL meldet, ob url auf github.com zeigt.
func GitHubURL(url string) bool {
	return url != "" && githubURL.MatchString(strings.TrimSpace(url))
}

// GitHubRemote entspricht git.github_remote: die Origin-URL, wenn sie auf
// github.com zeigt.
func GitHubRemote(repo string) string {
	stdout, code, err := gitText([]string{"config", "--get", "remote.origin.url"}, repo)
	if err != nil || code != 0 {
		stdout, code, err = gitText([]string{"remote", "get-url", "origin"}, repo)
	}
	if err != nil || code != 0 {
		return ""
	}
	url := strings.TrimSpace(stdout)
	if GitHubURL(url) {
		return url
	}
	return ""
}

// gh führt `gh args...` aus; ein fehlendes Programm oder Zeitlimit ergibt ok
// false.
// Gh führt einen gh-Aufruf aus; das vierte Ergebnis meldet, ob gh überhaupt
// lief (fehlt es oder läuft es in ein Zeitlimit, ist es false).
func Gh(repo string, args []string, timeoutSeconds int) (string, string, int, bool) {
	return gh(repo, args, timeoutSeconds)
}

// GhJSON entspricht git._gh_json samt Anmelde- und Origin-Prüfung.
func GhJSON(repo string, args []string, what string) (any, error) {
	return ghJSON(repo, args, what)
}

func gh(repo string, args []string, timeoutSeconds int) (string, string, int, bool) {
	stdout, stderr, code, err := command("gh", args, repo, timeoutDuration(timeoutSeconds))
	if err != nil {
		return "", "", -1, false
	}
	return stdout, stderr, code, true
}

// GhAuthenticated entspricht git.gh_authenticated.
func GhAuthenticated(repo string) bool {
	_, _, code, ok := gh(repo, []string{"auth", "status"}, 60)
	return ok && code == 0
}

// RequireGithubIssues entspricht git.require_github_issues.
func RequireGithubIssues(repo string) error {
	if GitHubRemote(repo) == "" {
		return failf("Kein GitHub-Origin in %s; GitHub-Issues brauchen einen "+
			"github.com-Remote (origin)", repo)
	}
	stdout, stderr, code, ok := gh(repo, []string{"auth", "status"}, 60)
	if !ok {
		return failf("gh ist nicht installiert; GitHub-Issues brauchen die GitHub-CLI")
	}
	if code != 0 {
		text := strings.TrimSpace(stderr)
		if text == "" {
			text = strings.TrimSpace(stdout)
		}
		detailText := ""
		if text != "" {
			detailText = " (" + text + ")"
		}
		return failf("gh ist nicht angemeldet%s; bitte `gh auth login` ausführen", detailText)
	}
	return nil
}

// ghJSON entspricht git._gh_json.
func ghJSON(repo string, args []string, what string) (any, error) {
	if err := RequireGithubIssues(repo); err != nil {
		return nil, err
	}
	stdout, stderr, code, ok := gh(repo, args, 60)
	if !ok {
		return nil, failf("gh ist nicht installiert; GitHub-Issues brauchen die GitHub-CLI")
	}
	if code != 0 {
		return nil, failf("%s: %s", what, detail(stdout, stderr))
	}
	text := stdout
	if strings.TrimSpace(text) == "" {
		text = "null"
	}
	value, err := pyjson.Parse([]byte(text))
	if err != nil {
		return nil, failf("%s: gh lieferte kein gültiges JSON", what)
	}
	return value, nil
}

// GhIssueView entspricht git.gh_issue_view.
func GhIssueView(repo string, number string) (*pyjson.Object, error) {
	payload, err := ghJSON(repo,
		[]string{"issue", "view", number, "--json", "number,title,body,url,state"},
		"Issue #"+number+" nicht lesbar")
	if err != nil {
		return nil, err
	}
	object, ok := payload.(*pyjson.Object)
	if !ok {
		return nil, failf("Issue #%s nicht lesbar: gh lieferte kein Objekt", number)
	}
	return object, nil
}

// GhIssueList entspricht git.gh_issue_list.
func GhIssueList(repo string) (pyjson.Array, error) {
	payload, err := ghJSON(repo,
		[]string{"issue", "list", "--state", "open", "--json", "number,title,url", "--limit", "1000"},
		"GitHub-Issues nicht lesbar")
	if err != nil {
		return nil, err
	}
	items, ok := payload.(pyjson.Array)
	if !ok {
		return nil, failf("GitHub-Issues nicht lesbar: gh lieferte keine Liste")
	}
	return items, nil
}

// GhPRURL entspricht git.gh_pr_url.
func GhPRURL(repo, branch string) string {
	stdout, _, code, ok := gh(repo,
		[]string{"pr", "view", branch, "--json", "url", "--jq", ".url"}, 60)
	if !ok || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// GhPRState entspricht git.gh_pr_state.
func GhPRState(repo, url string) string {
	stdout, _, code, ok := gh(repo,
		[]string{"pr", "view", url, "--json", "state", "--jq", ".state"}, 60)
	if !ok || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// PRView entspricht der Rückgabe von git.gh_pr_view.
type PRView struct {
	State  string
	Number *int64
	Commit string
}

// GhPRView entspricht git.gh_pr_view.
func GhPRView(repo, url string) (PRView, error) {
	stdout, stderr, code, ok := gh(repo,
		[]string{"pr", "view", url, "--json", "state,number,mergeCommit"}, 60)
	if !ok {
		return PRView{}, failf("gh ist nicht installiert; PR-Zustand nicht lesbar")
	}
	if code != 0 {
		return PRView{}, failf("PR %s ist nicht lesbar: %s", url, detail(stdout, stderr))
	}
	text := stdout
	if strings.TrimSpace(text) == "" {
		text = "null"
	}
	payload, parseErr := pyjson.Parse([]byte(text))
	if parseErr != nil {
		return PRView{}, failf("PR %s: gh lieferte kein gültiges JSON", url)
	}
	object, ok := payload.(*pyjson.Object)
	if !ok {
		return PRView{}, failf("PR %s: gh lieferte kein gültiges JSON", url)
	}
	view := PRView{}
	if state, ok := object.Get("state"); ok {
		if text, ok := state.(string); ok {
			view.State = text
		}
	}
	if number, ok := object.Get("number"); ok {
		if value, ok := number.(int64); ok {
			view.Number = &value
		}
	}
	if merge, ok := object.Get("mergeCommit"); ok {
		if mergeObject, ok := merge.(*pyjson.Object); ok {
			if oid, ok := mergeObject.Get("oid"); ok {
				if text, ok := oid.(string); ok {
					view.Commit = text
				}
			}
		}
	}
	return view, nil
}

// GhPRCreate entspricht git.gh_pr_create.
func GhPRCreate(repo, title, body, base, head string) (string, error) {
	stdout, stderr, code, ok := gh(repo,
		[]string{"pr", "create", "--title", title, "--body", body, "--base", base, "--head", head},
		600)
	if !ok || code != 0 {
		if url := GhPRURL(repo, head); url != "" {
			return url, nil
		}
		text := "gh ist nicht verfügbar"
		if ok {
			text = detail(stdout, stderr)
		}
		return "", failf("GitHub-PR konnte nicht angelegt werden: %s", text)
	}
	if match := prURLRE.FindString(stdout); match != "" {
		return match, nil
	}
	if url := GhPRURL(repo, head); url != "" {
		return url, nil
	}
	return "", failf("GitHub-PR angelegt, aber URL nicht erkannt: %s", detail(stdout, stderr))
}

// GhPRMerge entspricht git.gh_pr_merge.
func GhPRMerge(repo, url string) error {
	stdout, stderr, code, ok := gh(repo, []string{"pr", "merge", url, "--merge"}, 600)
	if ok && code == 0 {
		return nil
	}
	if GhPRState(repo, url) == "MERGED" {
		return nil
	}
	text := "gh ist nicht verfügbar"
	if ok {
		text = detail(stdout, stderr)
	}
	return failf("PR-Merge ist fehlgeschlagen: %s", text)
}
