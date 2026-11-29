// `repo add`: Ordner anlegen, als Git-Repo vorbereiten und einem Team
// zuordnen (fablib.cli._repo_add_path/_repo_add_team/_repo_add_apply).
package repowrite

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// AddResult ist das Ergebnis von `repo add`.
type AddResult struct {
	Path        string
	Team        string
	Created     bool
	Initialized bool
	Branch      string
}

// AddRepo führt `repo add` aus: Pfad prüfen, Team prüfen, Ordner und Commit
// vorbereiten und zuletzt den Team-Eintrag schreiben.
func AddRepo(db *store.DB, actor, rawPath, team string, newRepo, init bool) (AddResult, error) {
	path, err := addPath(rawPath, newRepo)
	if err != nil {
		return AddResult{}, err
	}
	teamName, current, err := checkTeam(db, team, path)
	if err != nil {
		return AddResult{}, err
	}
	created, initialized, err := apply(newRepo, init, path)
	if err != nil {
		return AddResult{}, err
	}
	repos := append(append([]string{}, current...), path)
	if _, err := config.EditTeam(db, actor, teamName, nil, repos,
		nil, nil, nil, nil, nil, nil, nil); err != nil {
		return AddResult{}, err
	}
	return AddResult{
		Path:        path,
		Team:        teamName,
		Created:     created,
		Initialized: initialized,
		Branch:      branch(path),
	}, nil
}

// addPath entspricht cli._repo_add_path: absoluten Pfad prüfen; `--new` löst
// über den vorhandenen Überordner auf.
func addPath(raw string, newRepo bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", failf("Repo-Pfad ist leer")
	}
	absolute := absPath(expandUser(value))
	if !newRepo {
		return resolvePath(absolute), nil
	}
	parent, base := filepath.Split(absolute)
	parent = strings.TrimRight(parent, string(filepath.Separator))
	if parent == "" {
		parent = string(filepath.Separator)
	}
	if base == "" {
		return "", failf("Repo-Pfad „%s“ hat keinen Ordnernamen", raw)
	}
	if !isDir(parent) {
		return "", failf("Überordner gibt es nicht: %s", parent)
	}
	if _, err := os.Stat(absolute); err == nil && !isDir(absolute) {
		return "", failf("%s ist kein Ordner", absolute)
	}
	return filepath.Join(resolvePath(parent), base), nil
}

// checkTeam entspricht cli._repo_add_team: Team-Eintrag und dessen Repos
// prüfen; liefert den Teamnamen und die vorhandenen Repos.
func checkTeam(db *store.DB, name, path string) (string, []string, error) {
	teamName := strings.TrimSpace(name)
	if teamName == "" {
		return "", nil, failf("Fehlt: --team NAME")
	}
	data, err := config.Load(db)
	if err != nil {
		return "", nil, err
	}
	entry, err := data.TeamObject(roster.String(teamName))
	if err != nil {
		return "", nil, err
	}
	current, err := roster.TeamRepos(roster.ObjectValue(entry))
	if err != nil {
		return "", nil, err
	}
	for _, repo := range current {
		if repo == path {
			return "", nil, failf("Repo „%s“ gehört schon zu Team %s", path, teamName)
		}
	}
	owner, err := repoOwner(data, path)
	if err != nil {
		return "", nil, err
	}
	if owner != "" {
		return "", nil, failf("Repo „%s“ gehört bereits zu Team %s", path, owner)
	}
	limit := roster.DefaultMaxSessions
	rawLimit := entry.GetOr("max_sessions")
	if rawLimit.Kind != roster.NullKind {
		text, err := rawLimit.PyStr()
		if err != nil {
			return "", nil, failf("max_sessions ist kein Text: %s", err.Error())
		}
		limit, err = roster.CheckSessionsText(text, "max_sessions")
		if err != nil {
			return "", nil, err
		}
	}
	members, err := teamMembers(entry)
	if err != nil {
		return "", nil, err
	}
	reviewer, err := optionalString(entry.GetOr("reviewer"))
	if err != nil {
		return "", nil, failf("reviewer ist kein Text: %s", err.Error())
	}
	if err := roster.ValidateTeam(data, teamName, append(append([]string{}, current...), path),
		members, reviewer, limit, teamName); err != nil {
		return "", nil, err
	}
	return teamName, current, nil
}

// teamMembers entspricht `entry.get("members") or []`.
func teamMembers(entry *roster.Object) ([]roster.Value, error) {
	raw := entry.GetOr("members")
	if !raw.Truthy() {
		return nil, nil
	}
	if !raw.IsList() {
		return nil, failf("Team braucht eine Mitgliederliste")
	}
	return raw.Items, nil
}

// optionalString entspricht `str(wert or "")`.
func optionalString(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "", nil
	}
	return value.PyStr()
}

// repoOwner entspricht teams.repo_owner: das Team, dem der Checkout gehört.
func repoOwner(data *roster.Data, repo string) (string, error) {
	target, err := roster.NormalizeRepo(repo)
	if err != nil {
		return "", err
	}
	for _, entry := range data.Root().GetOr("teams").ItemsOrNil() {
		if !entry.IsObject() {
			continue
		}
		candidates, err := stringsOf(entry.Obj.GetOr("repos"))
		if err != nil {
			return "", err
		}
		for _, candidate := range candidates {
			path, err := roster.NormalizeRepo(candidate)
			if err != nil {
				continue
			}
			if roster.PathEqual(path, target) {
				name, err := optionalString(entry.Obj.GetOr("name"))
				if err != nil {
					return "", failf("Team-Name ist kein Text: %s", err.Error())
				}
				return name, nil
			}
		}
	}
	return "", nil
}

// stringsOf entspricht `[str(teil) for teil in (wert or [])]`.
func stringsOf(value roster.Value) ([]string, error) {
	if !value.Truthy() {
		return nil, nil
	}
	if !value.IsList() {
		return nil, failf("Wert muss eine JSON-Liste sein")
	}
	out := make([]string, 0, len(value.Items))
	for _, item := range value.Items {
		text, err := item.PyStr()
		if err != nil {
			return nil, failf("Listeneintrag ist kein Text: %s", err.Error())
		}
		out = append(out, text)
	}
	return out, nil
}

// apply entspricht cli._repo_add_apply: Ordner und Git-Repo vorbereiten;
// liefert (created, initialized).
func apply(newRepo, init bool, path string) (bool, bool, error) {
	if newRepo {
		_, statErr := os.Stat(path)
		exists := statErr == nil
		if exists {
			entries, err := os.ReadDir(path)
			if err != nil {
				return false, false, err
			}
			if len(entries) > 0 {
				return false, false, failf("%s ist nicht leer; --new legt nur einen "+
					"neuen oder leeren Ordner an", path)
			}
		}
		if !exists {
			if err := os.MkdirAll(path, 0o777); err != nil {
				return false, false, failf("Ordner %s nicht anlegbar: %v", path, err)
			}
		}
		if err := initRepo(path); err != nil {
			return false, false, err
		}
		if err := initialCommit(path); err != nil {
			return false, false, err
		}
		return !exists, true, nil
	}
	if !isDir(path) {
		return false, false, failf("Ordner gibt es nicht: %s", path)
	}
	if top := tlevel(path); top != "" {
		top = resolvePath(top)
		if top != path {
			return false, false, failf("%s liegt im Repo %s; wähle dessen Wurzel "+
				"oder lege mit --new ein eigenes Repo an", path, top)
		}
		if head(path) != "" {
			return false, false, nil
		}
		if !init {
			return false, false, failf("%s ist ein Git-Repo ohne Commit; mit --init "+
				"den ersten Commit anlegen", path)
		}
		if err := initialCommit(path); err != nil {
			return false, false, err
		}
		return false, true, nil
	}
	if !init {
		return false, false, failf("%s ist kein Git-Repo; mit --init initialisieren", path)
	}
	if err := initRepo(path); err != nil {
		return false, false, err
	}
	if err := initialCommit(path); err != nil {
		return false, false, err
	}
	return false, true, nil
}
