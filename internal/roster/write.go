// Schreibseite des Rosters: was fablib/teams.py und fablib/agents.py an
// Prüfungen und Umformungen brauchen, damit internal/config den Roster
// ändern kann. Die Regeln und Meldungen sind wortgleich mit der Python-CLI.
package roster

import (
	"regexp"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// Feste Werte aus fablib/teams.py, die nur die Schreibseite braucht.
const (
	DefaultTeam      = "herdr-app"
	DefaultRepo      = "~/.config/herdr-app"
	TickMaxMinutes   = 1440
	ContextShortHint = "[…] gekürzt"
	// ContextMinLimit ist `len(SHORT_HINT)` in Zeichen, wie Python zählt.
	ContextMinLimit = 11
)

// Colors sind die erlaubten Farben in fester Reihenfolge.
var Colors = []string{"c1", "c2", "c3", "c4", "c5", "c6"}

// Reserved sind die Namen, die kein Agent tragen darf.
var Reserved = []string{"orchestrator", "mensch", "heddle", "preamble"}

// KnownPlaceholders sind die Platzhalter, die agents.start_prompt füllt.
var KnownPlaceholders = []string{
	"id", "title", "agent", "role", "worktree", "branch", "base", "reviewer",
	"lessons", "context",
}

// NewData baut den Roster um ein bereits geparstes JSON-Objekt.
func NewData(root *Object) *Data { return &Data{root: root} }

// Root liefert das JSON-Objekt des Rosters.
func (d *Data) Root() *Object { return d.root }

// Migrated entspricht teams.is_migrated.
func (d *Data) Migrated() bool { return d.isMigrated() }

// Migrate entspricht teams.migrate: die Altform (agents/blueprints) einmalig
// im Speicher zu Blaupausen und Team `herdr-app` umschreiben. Das zweite
// Ergebnis ist falsch, wenn eine Umformung nur die Python-CLI kann.
func (d *Data) Migrate() (bool, error) {
	hasAgents := d.root.GetOr("agents").IsList()
	hasBlueprints := d.root.GetOr("blueprints").IsList()
	if !hasAgents && !hasBlueprints {
		return false, nil
	}
	if d.root.GetOr("teams").IsList() {
		// Auch ein leeres `teams` ist die neue Form.
		return false, nil
	}

	blueprints := append([]Value{}, d.entries("blueprints")...)
	known := map[string]bool{}
	for _, entry := range blueprints {
		if !entry.IsObject() {
			continue
		}
		name := entry.Obj.GetOr("name")
		if !name.Truthy() {
			continue
		}
		text, err := name.PyStr()
		if err != nil {
			return false, err
		}
		known[text] = true
	}
	members := []Value{}
	for _, entry := range d.entries("agents") {
		if !entry.IsObject() || !entry.Obj.GetOr("name").Truthy() {
			continue
		}
		raw, err := entry.Obj.GetOr("name").PyStr()
		if err != nil {
			return false, err
		}
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		members = append(members, Fields("blueprint", String(name)))
		if known[name] {
			continue
		}
		known[name] = true
		carried := NewObject()
		for _, key := range entry.Obj.Keys() {
			switch key {
			case "name", "role", "color", "prompt", "argv":
				continue
			}
			value, _ := entry.Obj.Get(key)
			carried.Set(key, value)
		}
		role, err := orEmpty(entry.Obj.GetOr("role"))
		if err != nil {
			return false, err
		}
		color, err := orEmpty(entry.Obj.GetOr("color"))
		if err != nil {
			return false, err
		}
		prompt, err := promptOf(entry, name)
		if err != nil {
			return false, err
		}
		argv, err := stringsOf(entry.Obj.GetOr("argv"))
		if err != nil {
			return false, err
		}
		carried.Set("name", String(name))
		carried.Set("role", String(role))
		carried.Set("color", String(color))
		carried.Set("prompt", String(prompt))
		carried.Set("argv", StringList(argv))
		blueprints = append(blueprints, ObjectValue(carried))
	}

	maxSessions := DefaultMaxSessions
	if rawLimit, ok := d.root.Get("max_sessions"); ok && rawLimit.Kind != NullKind {
		if value, err := checkSessions(rawLimit, "max_sessions"); err == nil {
			maxSessions = value
		}
	}
	total := maxSessions
	if rawTotal, ok := d.root.Get(GlobalKey); ok && rawTotal.Kind != NullKind {
		if value, err := checkTotalSessions(rawTotal); err == nil {
			total = value
		}
	}

	names := map[string]bool{}
	for _, member := range members {
		names[member.Obj.At("blueprint").Text] = true
	}
	reviewer, err := orEmpty(d.root.GetOr("reviewer"))
	if err != nil {
		return false, err
	}
	reviewer = strings.TrimSpace(reviewer)
	if !names[reviewer] {
		reviewer = ""
	}

	rawOrchestrator := d.root.GetOr("orchestrator")
	orchestrator := NewObject()
	if rawOrchestrator.IsObject() {
		orchestrator = rawOrchestrator.Obj
	}
	argv, err := stringsOf(orchestrator.GetOr("argv"))
	if err != nil {
		return false, err
	}
	prompt, err := orDefault(orchestrator.GetOr("prompt"), DefaultOrchestratorPrompt)
	if err != nil {
		return false, err
	}

	d.root.Set("blueprints", List(blueprints))
	d.root.Set("teams", List([]Value{Fields(
		"name", String(DefaultTeam),
		"repos", StringList([]string{mustNormalizeRepo(DefaultRepo)}),
		"orchestrator", Fields(
			"argv", StringList(argv),
			"prompt", String(prompt),
		),
		"members", List(members),
		"reviewer", String(reviewer),
		"max_sessions", Integer(maxSessions),
	)}))
	d.root.Set(GlobalKey, Integer(total))
	return true, nil
}

// Lookup entspricht teams.blueprint/teams.team: das Objekt zum Namen, sonst
// ein Fehler mit den vorhandenen Namen.
func (d *Data) Lookup(key, label string, name Value) (*Object, error) {
	entries := d.entries(key)
	for _, entry := range entries {
		if !entry.IsObject() {
			continue
		}
		candidate, ok := entry.Obj.Get("name")
		if ok && equalValues(candidate, name) {
			return entry.Obj, nil
		}
	}
	known := []string{}
	for _, entry := range entries {
		if !entry.IsObject() {
			continue
		}
		candidate := entry.Obj.GetOr("name")
		if !candidate.Truthy() {
			continue
		}
		text, err := candidate.PyStr()
		if err != nil {
			known = append(known, string(Dump(candidate)))
			continue
		}
		known = append(known, text)
	}
	if len(known) == 0 {
		known = []string{"leer"}
	}
	shown, err := name.PyStr()
	if err != nil {
		shown = string(Dump(name))
	}
	return nil, failf("%s: %s (vorhanden: %s)", label, shown, strings.Join(known, ", "))
}

// BlueprintObject entspricht teams.blueprint.
func (d *Data) BlueprintObject(name Value) (*Object, error) {
	return d.Lookup("blueprints", "Unbekannte Blaupause", name)
}

// TeamObject entspricht teams.team.
func (d *Data) TeamObject(name Value) (*Object, error) {
	return d.Lookup("teams", "Unbekanntes Team", name)
}

// FabricObject entspricht teams.fabric; Fabrics werden dabei normalisiert.
func (d *Data) FabricObject(name string) (*Object, error) {
	if err := d.EnsureFabrics(); err != nil {
		return nil, err
	}
	for _, entry := range d.root.GetOr("fabrics").ItemsOrNil() {
		if entry.IsObject() && entry.Obj.At("name").Text == name {
			return entry.Obj, nil
		}
	}
	return nil, failf("Unbekanntes Fabric: %s (vorhanden: %s)", name, strings.Join(d.fabricNamesOr(), ", "))
}

// FabricNames entspricht teams.fabric_names.
func (d *Data) FabricNames() []string {
	if err := d.EnsureFabrics(); err != nil {
		return nil
	}
	return d.fabricNamesOr()
}

func (d *Data) fabricNamesOr() []string {
	entries := d.root.GetOr("fabrics").ItemsOrNil()
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Obj.At("name").Text)
	}
	if len(names) == 0 {
		return []string{"leer"}
	}
	return names
}

// FabricOfTeam entspricht teams.fabric_of_team.
func FabricOfTeam(entry Value) string { return fabricOfTeam(entry) }

// TeamOrchestrator entspricht teams._team_orchestrator: das
// Orchestrator-Objekt, notfalls neu angelegt.
func TeamOrchestrator(entry *Object) *Object {
	raw := entry.GetOr("orchestrator")
	if raw.IsObject() {
		return raw.Obj
	}
	created := NewObject()
	entry.Set("orchestrator", ObjectValue(created))
	return created
}

// ---- Prüfungen -----------------------------------------------------------

// namePattern entspricht teams.NAME_RE.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)

// CheckName entspricht teams.check_name.
func CheckName(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", &Error{Msg: "Der Agentname ist leer"}
	}
	lower := strings.ToLower(value)
	for _, reserved := range Reserved {
		if value == reserved || lower == reserved {
			return "", failf("Der Name „%s“ ist reserviert; erlaubt sind Agentennamen wie „zap“ oder „ada“", value)
		}
	}
	if !namePattern.MatchString(value) {
		return "", failf(
			"Agentname „%s“ ist ungültig: 1–16 Zeichen, nur Kleinbuchstaben, "+
				"Ziffern, „_“ und „-“, beginnend mit einem Buchstaben "+
				"(Muster ^[a-z][a-z0-9_-]{0,15}$)", value)
	}
	return value, nil
}

// CheckFabricName entspricht teams.check_fabric_name.
func CheckFabricName(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", &Error{Msg: "Der Fabric-Name ist leer"}
	}
	if !namePattern.MatchString(value) {
		return "", failf(
			"Fabric-Name „%s“ ist ungültig: 1–16 Zeichen, nur "+
				"Kleinbuchstaben, Ziffern, „_“ und „-“, beginnend mit einem "+
				"Buchstaben (Muster ^[a-z][a-z0-9_-]{0,15}$)", value)
	}
	return value, nil
}

// CheckColor entspricht teams.check_color.
func CheckColor(raw string) (string, error) {
	if !contains(Colors, raw) {
		return "", failf("Farbe „%s“ gibt es nicht; erlaubt sind %s", raw, strings.Join(Colors, ", "))
	}
	return raw, nil
}

// CheckRole entspricht teams.check_role.
func CheckRole(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", &Error{Msg: "Rolle fehlt: --role R, z. B. --role recherche"}
	}
	return value, nil
}

// PythonInt entspricht `int(text)` für ASCII-Ziffern samt Vorzeichen und
// einfachen Unterstrichen zwischen Ziffern.
func PythonInt(text string) (int, bool) { return pythonInt(text) }

// CheckSessionsText entspricht teams.check_sessions für einen Textwert.
func CheckSessionsText(raw, what string) (int, error) {
	return checkSessions(String(raw), what)
}

// CheckVerifyText entspricht teams.check_verify für einen Textwert.
func CheckVerifyText(raw, what string) (int, error) {
	return checkVerify(String(raw), what)
}

// CheckTotalSessionsText entspricht teams.check_total_sessions für einen
// Textwert.
func CheckTotalSessionsText(raw string) (int, error) {
	return checkTotalSessions(String(raw))
}

// CheckContextLimitText entspricht teams.check_context_limit für einen
// Textwert.
func CheckContextLimitText(raw string) (int, error) {
	return checkContextLimit(String(raw))
}

// ParseArgv entspricht teams.parse_argv: eine nicht-leere JSON-Liste aus
// nicht-leeren Strings. Ein JSON-Syntaxfehler bleibt der Python-CLI.
func ParseArgv(raw, what string) ([]string, error) {
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		if message := pyjson.SyntaxErrorMessage([]byte(raw), err); message != "" {
			return nil, failf("%s ist kein gültiges JSON: %s", what, message)
		}
		return nil, failf("%s ist kein gültiges JSON", what)
	}
	if !value.IsList() || len(value.Items) == 0 {
		return nil, failf("%s muss eine nicht-leere JSON-Liste sein, z. B. [\"omp\", \"--model=…\"]", what)
	}
	parts := make([]string, 0, len(value.Items))
	for _, item := range value.Items {
		if item.Kind != StringKind {
			text, ok := valueRepr(item)
			if !ok {
				text = string(Dump(item))
			}
			return nil, failf("%s enthält keinen String: %s", what, text)
		}
		if strings.TrimSpace(item.Text) == "" {
			return nil, failf("%s enthält einen leeren Eintrag", what)
		}
		parts = append(parts, item.Text)
	}
	return parts, nil
}

// ParseMembers entspricht teams.parse_members. Ein JSON-Syntaxfehler bleibt
// der Python-CLI.
func ParseMembers(raw, what string) ([]Value, error) {
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		if message := pyjson.SyntaxErrorMessage([]byte(raw), err); message != "" {
			return nil, failf("%s ist kein gültiges JSON: %s", what, message)
		}
		return nil, failf("%s ist kein gültiges JSON", what)
	}
	if !value.IsList() {
		return nil, failf("%s muss eine JSON-Liste sein, z. B. [{\"blueprint\": \"zap\"}]", what)
	}
	members := []Value{}
	seen := map[string]bool{}
	for _, item := range value.Items {
		if !item.IsObject() {
			text, ok := valueRepr(item)
			if !ok {
				text = string(Dump(item))
			}
			return nil, failf("%s enthält kein Objekt: %s", what, text)
		}
		for _, key := range item.Obj.Keys() {
			if key != "blueprint" && key != "model" && key != "max_cost" {
				return nil, failf("%s: unbekannter Schlüssel „%s“ (erlaubt: blueprint, model, max_cost)", what, key)
			}
		}
		name := item.Obj.GetOr("blueprint")
		if name.Kind != StringKind || strings.TrimSpace(name.Text) == "" {
			return nil, failf("%s: „blueprint“ fehlt oder ist leer", what)
		}
		nameText := strings.TrimSpace(name.Text)
		if seen[nameText] {
			return nil, failf("%s: Blaupause „%s“ ist doppelt", what, nameText)
		}
		seen[nameText] = true
		member := Fields("blueprint", String(nameText))
		if model, ok := item.Obj.Get("model"); ok {
			if model.Kind != StringKind || strings.TrimSpace(model.Text) == "" {
				return nil, failf("%s: „model“ muss ein nicht-leerer String sein", what)
			}
			member.Obj.Set("model", String(strings.TrimSpace(model.Text)))
		}
		if cost, ok := item.Obj.Get("max_cost"); ok {
			checked, err := checkCost(cost, what)
			if err != nil {
				return nil, err
			}
			member.Obj.Set("max_cost", Integer(checked))
		}
		members = append(members, member)
	}
	return members, nil
}

// checkCost entspricht teams._check_cost.
func checkCost(raw Value, what string) (int, error) {
	invalid := failf("%s: „max_cost“ muss eine ganze Zahl ≥ 0 sein", what)
	if raw.Kind == BoolKind {
		return 0, invalid
	}
	var text string
	switch raw.Kind {
	case NumberKind:
		text = raw.Text
		if strings.ContainsAny(text, ".eE") {
			return 0, invalid
		}
	case StringKind:
		text = raw.Text
	default:
		return 0, invalid
	}
	value, ok := pythonInt(text)
	if !ok || value < 0 {
		return 0, invalid
	}
	return value, nil
}

// ValidateTeam entspricht teams.validate_team.
func ValidateTeam(d *Data, name string, repos []string, members []Value, reviewer string, maxSessions int, ignore string) error {
	if _, err := CheckName(name); err != nil {
		return err
	}
	if len(repos) == 0 {
		return &Error{Msg: "Team braucht mindestens ein Repo"}
	}
	seen := map[string]bool{}
	for _, repo := range repos {
		path, err := normalizeRepo(repo)
		if err != nil {
			return err
		}
		if seen[path] {
			return failf("Repo „%s“ ist im Team doppelt", path)
		}
		seen[path] = true
		owner, err := d.repoOwner(path, ignore)
		if err != nil {
			return err
		}
		if owner.IsObject() {
			return failf("Repo „%s“ gehört bereits zu Team %s", path, owner.Obj.At("name").Text)
		}
	}
	names := []string{}
	for _, entry := range members {
		if !entry.IsObject() || !entry.Obj.GetOr("blueprint").Truthy() {
			return failf("Mitglied ohne Blaupause: %s", string(Dump(entry)))
		}
		found, err := d.BlueprintObject(entry.Obj.GetOr("blueprint"))
		if err != nil {
			return err
		}
		names = append(names, found.At("name").Text)
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" || !contains(names, reviewer) {
		return &Error{Msg: "Prüfer muss Mitglied des Teams sein"}
	}
	if _, err := checkSessions(Integer(maxSessions), "max_sessions"); err != nil {
		return err
	}
	return nil
}

// repoOwner entspricht teams.repo_owner.
func (d *Data) repoOwner(repo, ignore string) (Value, error) {
	target, err := normalizeRepo(repo)
	if err != nil {
		return Nil(), err
	}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		name, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil {
			return Nil(), err
		}
		if ignore != "" && name == ignore {
			continue
		}
		candidates, err := stringsOf(entry.Obj.GetOr("repos"))
		if err != nil {
			return Nil(), err
		}
		for _, candidate := range candidates {
			path, err := normalizeRepo(candidate)
			if err != nil {
				continue
			}
			if sameRepoPath(path, target) {
				return entry, nil
			}
		}
	}
	return Nil(), nil
}

// NormalizeRepo entspricht teams.normalize_repo.
func NormalizeRepo(raw string) (string, error) { return normalizeRepo(raw) }

// PathEqual vergleicht zwei normalisierte Repo-Pfade; unter Windows ohne
// Rücksicht auf Groß-/Kleinschreibung und Kurznamen.
func PathEqual(a, b string) bool { return sameRepoPath(a, b) }

// mustNormalizeRepo löst einen festen Pfad auf; der Fehlerfall (leer) kann
// bei den Vorgaben nicht eintreten.
func mustNormalizeRepo(raw string) string {
	path, err := normalizeRepo(raw)
	if err != nil {
		return raw
	}
	return path
}

// TeamRepos entspricht config._team_repos.
func TeamRepos(entry Value) ([]string, error) {
	raw := Value{}
	if entry.IsObject() {
		raw = entry.Obj.GetOr("repos")
	}
	candidates, err := stringsOf(raw)
	if err != nil {
		return nil, err
	}
	repos := make([]string, len(candidates))
	for index, candidate := range candidates {
		path, err := normalizeRepo(candidate)
		if err != nil {
			return nil, err
		}
		repos[index] = path
	}
	return repos, nil
}

// MemberNames entspricht config._member_names.
func MemberNames(members []Value) ([]string, error) {
	names := []string{}
	for _, member := range members {
		if !member.IsObject() {
			continue
		}
		name := member.Obj.GetOr("blueprint")
		if !name.Truthy() {
			continue
		}
		text, err := name.PyStr()
		if err != nil {
			return nil, err
		}
		names = append(names, text)
	}
	return names, nil
}

// MemberDescriptions entspricht config._member_descriptions.
func MemberDescriptions(members []Value) ([]string, error) {
	rows := []string{}
	for _, member := range members {
		if !member.IsObject() || !member.Obj.GetOr("blueprint").Truthy() {
			continue
		}
		extras := []string{}
		if model := member.Obj.GetOr("model"); model.Truthy() {
			text, err := model.PyStr()
			if err != nil {
				return nil, err
			}
			extras = append(extras, "modell "+text)
		}
		if cost := member.Obj.GetOr("max_cost"); cost.Kind != NullKind {
			text, err := cost.PyStr()
			if err != nil {
				return nil, err
			}
			extras = append(extras, "max-cost "+text)
		}
		suffix := ""
		if len(extras) > 0 {
			suffix = " (" + strings.Join(extras, ", ") + ")"
		}
		row, err := member.Obj.GetOr("blueprint").PyStr()
		if err != nil {
			return nil, err
		}
		rows = append(rows, row+suffix)
	}
	return rows, nil
}

// NextColor entspricht config._next_color.
func NextColor(entries []Value) (string, error) {
	used := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsObject() {
			continue
		}
		value := entry.Obj.GetOr("color")
		if !value.Truthy() {
			used[""] = true
			continue
		}
		text, err := value.PyStr()
		if err != nil {
			return "", err
		}
		used[text] = true
	}
	for _, color := range Colors {
		if !used[color] {
			return color, nil
		}
	}
	return "", failf("Alle Farben %s sind belegt; gib eine Farbe mit --color an", strings.Join(Colors, ", "))
}

// UnknownPlaceholders entspricht prompts.unknown_placeholders.
func UnknownPlaceholders(text string) []string {
	unknown := []string{}
	for _, name := range Placeholders(text) {
		if !contains(KnownPlaceholders, name) {
			unknown = append(unknown, name)
		}
	}
	return unknown
}

// ResolvePrompt entspricht prompts._resolve.
func (d *Data) ResolvePrompt(expansion *Expansion, name, team string) (string, error) {
	return d.resolvePrompt(expansion, name, team)
}

// ValidateTemplateName entspricht templates.validate_name.
func ValidateTemplateName(name string) (string, error) {
	value := strings.TrimSpace(name)
	if !templateNamePattern.MatchString(value) {
		return "", failf("Ungültiger Vorlagename: „%s“ (erlaubt: Buchstabe, dann Buchstaben, Ziffern, _ und -)", name)
	}
	return value, nil
}

// ---- Laufendes -----------------------------------------------------------

// TeamLive entspricht agents.team_live: die Live-Terminals eines Teams samt
// früherer Namen; ein Fehler von `hc` ergibt eine leere Menge.
func TeamLive(db *store.DB, d *Data, teamName string) (map[string]Value, error) {
	live, err := Live()
	if err != nil {
		live = map[string]Value{}
	}
	names := d.TeamAliases(teamName)
	owners, err := d.sessionTeams(db)
	if err != nil {
		return nil, err
	}
	orchestrators := map[string]bool{}
	for _, alias := range names {
		orchestrators[OrchestratorName(alias)] = true
	}
	legacy := d.legacyTeamName()
	if legacy != "" && contains(names, legacy) {
		orchestrators[LegacyOrchestrator] = true
	}
	owner := strings.TrimSpace(teamName)
	pairs := d.prefixOwners()
	rows := map[string]Value{}
	for name, row := range live {
		labelTeam := ""
		if row.IsObject() {
			if labels := row.Obj.GetOr("labels"); labels.IsObject() {
				labelTeam, _ = orEmpty(labels.Obj.GetOr("heddle.team"))
			}
		}
		if orchestrators[name] ||
			contains(names, labelTeam) ||
			owners[name] == owner ||
			prefixOwner(name, pairs) == owner {
			rows[name] = row
		}
	}
	return rows, nil
}

// sessionTeams entspricht agents._session_teams: Terminalname → Team für
// Sessions, die in Tickets vermerkt sind.
func (d *Data) sessionTeams(db *store.DB) (map[string]string, error) {
	owners := map[string]string{}
	rows, err := db.SQL.Query(
		"SELECT t.id, COALESCE(t.repo,''), s.data FROM tickets t " +
			"LEFT JOIN sessions s ON s.ticket = t.id " +
			"ORDER BY t.number, s.position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, repo string
		var data *string
		if err := rows.Scan(&id, &repo, &data); err != nil {
			return nil, err
		}
		if data == nil {
			continue
		}
		entry, err := d.TicketTeam(Ticket{ID: id, Repo: repo})
		if err != nil {
			return nil, err
		}
		if !entry.IsObject() {
			continue
		}
		session, err := Decode([]byte(*data))
		if err != nil || !session.IsObject() {
			continue
		}
		name, err := orEmpty(session.Obj.GetOr("name"))
		if err != nil {
			return nil, err
		}
		if name == "" {
			continue
		}
		teamName, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil {
			return nil, err
		}
		owners[name] = teamName
	}
	return owners, rows.Err()
}

// prefixOwners entspricht agents._prefix_owners.
func (d *Data) prefixOwners() [][2]string {
	pairs := [][2]string{}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		owner, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil || owner == "" {
			continue
		}
		for _, alias := range d.TeamAliases(owner) {
			pairs = append(pairs, [2]string{alias, owner})
		}
	}
	return pairs
}

// prefixOwner entspricht agents._prefix_owner: Team mit dem längsten
// passenden `heddle-<alias>-`-Präfix, sonst "".
func prefixOwner(terminal string, pairs [][2]string) string {
	bestAlias := -1
	bestOwner := ""
	for _, pair := range pairs {
		alias, owner := pair[0], pair[1]
		if len(alias) > bestAlias && strings.HasPrefix(terminal, "heddle-"+alias+"-") {
			bestAlias = len(alias)
			bestOwner = owner
		}
	}
	return bestOwner
}

// valueRepr entspricht `repr(value)` für JSON-Werte, soweit es die
// Fehlermeldungen brauchen. Objekte und Listen bleiben der Python-CLI.
func valueRepr(value Value) (string, bool) {
	switch value.Kind {
	case NullKind:
		return "None", true
	case BoolKind:
		if value.Flag {
			return "True", true
		}
		return "False", true
	case NumberKind:
		return value.Text, true
	case StringKind:
		return pyjson.Repr(value.Text), true
	}
	return "", false
}

// OrchestratorObject legt das Legacy-Orchestrator-Objekt an, wenn es fehlt.
func OrchestratorObject(root *Object) *Object {
	raw := root.GetOr("orchestrator")
	if raw.IsObject() {
		return raw.Obj
	}
	created := NewObject()
	root.Set("orchestrator", ObjectValue(created))
	return created
}
