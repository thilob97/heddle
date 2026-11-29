package roster

// Dieser Teil bildet die Helfer aus fablib/agents.py nach, die nur lesen:
// argv-Zerlegung, Terminalnamen und der Zustand des Team-Orchestrators.

import (
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	// LegacyOrchestrator ist das alte globale Orchestrator-Terminal.
	LegacyOrchestrator = "heddle-orchestrator"
	// OrchestratorSuffix endet jedes Team-Orchestrator-Terminal.
	OrchestratorSuffix = "-orchestrator"
	// NameLimit ist die Höchstlänge eines Terminalnamens.
	NameLimit = 32
)

var nameCleaner = regexp.MustCompile(`[^a-z0-9-]`)

// CleanName entspricht hc._clean: klein, nur a-z 0-9 und „-“, außen ohne „-“.
func CleanName(raw string) string {
	return strings.Trim(nameCleaner.ReplaceAllString(strings.ToLower(raw), "-"), "-")
}

// Digest entspricht hc._digest: die ersten sechs Stellen des SHA-1.
func Digest(raw string) string {
	sum := sha1.Sum([]byte(raw))
	return hex.EncodeToString(sum[:])[:6]
}

// OrchestratorName entspricht hc.orchestrator_name.
func OrchestratorName(team string) string {
	team = CleanName(team)
	raw := "heddle-" + team + OrchestratorSuffix
	if len(raw) <= NameLimit {
		return raw
	}
	room := NameLimit - len("heddle-") - len(OrchestratorSuffix) - 1 - 6
	if room < 1 {
		room = 1
	}
	if room > len(team) {
		room = len(team)
	}
	return "heddle-" + team[:room] + "-" + Digest(raw) + OrchestratorSuffix
}

// IsOrchestrator entspricht hc.is_orchestrator.
func IsOrchestrator(name string) bool {
	return name == LegacyOrchestrator || strings.HasSuffix(name, OrchestratorSuffix)
}

// SplitArgv entspricht agents.split_argv: Programm, Modell und übrige Flags.
func SplitArgv(argv []string) (program, model string, flags []string) {
	flags = []string{}
	if len(argv) == 0 {
		return "", "", flags
	}
	program = argv[0]
	for index := 1; index < len(argv); index++ {
		token := argv[index]
		if token == "--model" && index+1 < len(argv) {
			model = argv[index+1]
			index++
			continue
		}
		if strings.HasPrefix(token, "--model=") {
			model = strings.TrimPrefix(token, "--model=")
			continue
		}
		flags = append(flags, token)
	}
	return program, model, flags
}

// TeamAliases entspricht agents._team_names: aktueller Name und frühere Namen.
func (d *Data) TeamAliases(teamName string) []string {
	name := strings.TrimSpace(teamName)
	names := []string{}
	if name != "" {
		names = append(names, name)
	}
	existing := map[string]bool{}
	previous := []string{}
	for _, entry := range d.entries("teams") {
		if !entry.IsObject() {
			continue
		}
		other, err := orEmpty(entry.Obj.GetOr("name"))
		if err != nil {
			return names
		}
		if other != "" {
			existing[other] = true
		}
		if other != name {
			continue
		}
		for _, item := range entry.Obj.GetOr("previous_names").ItemsOrNil() {
			if item.Kind == StringKind {
				previous = append(previous, item.Text)
			}
		}
	}
	for _, item := range previous {
		candidate := strings.TrimSpace(item)
		if candidate == "" || contains(names, candidate) || existing[candidate] {
			continue
		}
		names = append(names, candidate)
	}
	return names
}

// OrchestratorTargets entspricht agents.orchestrator_targets.
func (d *Data) OrchestratorTargets(teamName string) []string {
	targets := []string{}
	aliases := d.TeamAliases(teamName)
	for _, alias := range aliases {
		target := OrchestratorName(alias)
		if !contains(targets, target) {
			targets = append(targets, target)
		}
	}
	legacy := d.legacyTeamName()
	if legacy != "" && contains(aliases, legacy) && !contains(targets, LegacyOrchestrator) {
		targets = append(targets, LegacyOrchestrator)
	}
	return targets
}

// OrchestratorState entspricht cli._orchestrator_state, soweit die
// Roster-Ansichten es ausgeben.
type OrchestratorState struct {
	Team     string
	Live     bool
	Name     string
	Terminal Value
}

// OrchestratorStatus fragt `hc ls --json` ab; ein Fehler von `hc` ergibt wie
// in der Python-CLI „läuft nicht“.
func OrchestratorStatus(d *Data, teamEntry Value) (OrchestratorState, error) {
	teamName, err := orEmpty(teamEntry.Obj.GetOr("name"))
	if err != nil {
		return OrchestratorState{}, err
	}
	targets := d.OrchestratorTargets(teamName)
	state := OrchestratorState{Team: teamName, Terminal: Nil()}
	if len(targets) > 0 {
		state.Name = targets[0]
	}
	rows, err := LsRows()
	if err != nil {
		rows = nil
	}
	live := Value{Kind: NullKind}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		rowName := row.Obj.GetOr("name")
		if rowName.Kind != StringKind || !contains(targets, rowName.Text) {
			continue
		}
		if !equalValues(row.Obj.GetOr("state"), String("live")) {
			continue
		}
		live = row
		state.Name = rowName.Text
	}
	if live.IsObject() {
		state.Live = true
		state.Terminal = live.Obj.GetOr("address")
	}
	return state, nil
}
