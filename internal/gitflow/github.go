// GitHub-Aufrufe über die GitHub-CLI (`gh`): Issues lesen, PRs anlegen,
// mergen und prüfen. Fehlende oder abgelehnte Aufrufe werden zu deutschen
// Fehlern.
package gitflow

import (
	"regexp"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/jsonv"
)

// timeoutDuration wandelt Sekunden in eine Dauer um.
func timeoutDuration(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

// githubURL erkennt GitHub-Remote-URLs.
var githubURL = regexp.MustCompile(`^(?:https?://(?:[^@/]+@)?github\.com/|ssh://(?:[^@/]+@)?github\.com/|(?:[^@/]+@)?github\.com:)`)

// prURLRE erkennt die URL eines Pull Requests.
var prURLRE = regexp.MustCompile(`https://\S+/pull/[0-9]+`)

// GitHubURL meldet, ob url auf github.com zeigt.
func GitHubURL(url string) bool {
	return url != "" && githubURL.MatchString(strings.TrimSpace(url))
}

// GitHubRemote liefert die Origin-URL, wenn sie auf github.com zeigt.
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

// Gh führt einen gh-Aufruf aus; das vierte Ergebnis meldet, ob gh überhaupt
// lief (fehlt es oder läuft es in ein Zeitlimit, ist es false).
func Gh(repo string, args []string, timeoutSeconds int) (string, string, int, bool) {
	return gh(repo, args, timeoutSeconds)
}

// GhJSON ruft gh mit JSON-Ausgabe auf und prüft Anmeldung und Origin.
func GhJSON(repo string, args []string, what string) (any, error) {
	return ghJSON(repo, args, what)
}

// gh führt einen gh-Aufruf aus und meldet, ob gh lief.
func gh(repo string, args []string, timeoutSeconds int) (string, string, int, bool) {
	stdout, stderr, code, err := command("gh", args, repo, timeoutDuration(timeoutSeconds))
	if err != nil {
		return "", "", -1, false
	}
	return stdout, stderr, code, true
}

// GhAuthenticated prüft, ob gh angemeldet ist.
func GhAuthenticated(repo string) bool {
	_, _, code, ok := gh(repo, []string{"auth", "status"}, 60)
	return ok && code == 0
}

// RequireGithubIssues prüft GitHub-Origin und gh-Anmeldung für Issues.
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

// ghJSON ruft gh auf und liest die JSON-Ausgabe.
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
	value, err := jsonv.Parse([]byte(text))
	if err != nil {
		return nil, failf("%s: gh lieferte kein gültiges JSON", what)
	}
	return value, nil
}

// GhIssueView liest ein Issue als Objekt.
func GhIssueView(repo string, number string) (*jsonv.Object, error) {
	payload, err := ghJSON(repo,
		[]string{"issue", "view", number, "--json", "number,title,body,url,state"},
		"Issue #"+number+" nicht lesbar")
	if err != nil {
		return nil, err
	}
	object, ok := payload.(*jsonv.Object)
	if !ok {
		return nil, failf("Issue #%s nicht lesbar: gh lieferte kein Objekt", number)
	}
	return object, nil
}

// GhIssueList liest die offenen Issues.
func GhIssueList(repo string) (jsonv.Array, error) {
	payload, err := ghJSON(repo,
		[]string{"issue", "list", "--state", "open", "--json", "number,title,url", "--limit", "1000"},
		"GitHub-Issues nicht lesbar")
	if err != nil {
		return nil, err
	}
	items, ok := payload.(jsonv.Array)
	if !ok {
		return nil, failf("GitHub-Issues nicht lesbar: gh lieferte keine Liste")
	}
	return items, nil
}

// GhPRURL liefert die URL des Pull Requests zum Branch.
func GhPRURL(repo, branch string) string {
	stdout, _, code, ok := gh(repo,
		[]string{"pr", "view", branch, "--json", "url", "--jq", ".url"}, 60)
	if !ok || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// GhPRState liefert den Zustand des Pull Requests.
func GhPRState(repo, url string) string {
	stdout, _, code, ok := gh(repo,
		[]string{"pr", "view", url, "--json", "state", "--jq", ".state"}, 60)
	if !ok || code != 0 {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// PRView ist das Ergebnis von GhPRView.
type PRView struct {
	State  string
	Number *int64
	Commit string
}

// GhPRView liest Zustand, Nummer und Merge-Commit eines Pull Requests.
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
	payload, parseErr := jsonv.Parse([]byte(text))
	if parseErr != nil {
		return PRView{}, failf("PR %s: gh lieferte kein gültiges JSON", url)
	}
	object, ok := payload.(*jsonv.Object)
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
		if mergeObject, ok := merge.(*jsonv.Object); ok {
			if oid, ok := mergeObject.Get("oid"); ok {
				if text, ok := oid.(string); ok {
					view.Commit = text
				}
			}
		}
	}
	return view, nil
}

// GhPRCreate legt einen Pull Request an und liefert seine URL.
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

// GhPRMerge mergt den Pull Request.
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
