// Terminalnamen und Ticket-IDs wie fablib/hc.py.
package hc

import (
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	// Orchestrator ist das alte globale Orchestrator-Terminal.
	Orchestrator = "fab-orchestrator"
	// OrchestratorSuffix endet jedes Team-Orchestrator-Terminal.
	OrchestratorSuffix = "-orchestrator"
	// NameLimit ist die Höchstlänge eines Terminalnamens.
	NameLimit = 32
)

var nameCleaner = regexp.MustCompile(`[^a-z0-9-]`)

// Clean entspricht hc._clean.
func Clean(raw string) string {
	return strings.Trim(nameCleaner.ReplaceAllString(strings.ToLower(raw), "-"), "-")
}

// digest entspricht hc._digest: die ersten sechs Stellen des SHA-1.
func digest(raw string) string {
	sum := sha1.Sum([]byte(raw))
	return hex.EncodeToString(sum[:])[:6]
}

// TerminalName entspricht hc.terminal_name.
func TerminalName(agent, tid string, team *string) string {
	tid = Clean(tid)
	agent = Clean(agent)
	teamName := ""
	if team != nil {
		teamName = Clean(*team)
	}
	raw := "fab-" + agent + "-" + tid
	if teamName != "" {
		raw = "fab-" + teamName + "-" + agent + "-" + tid
	}
	if len(raw) <= NameLimit {
		return raw
	}
	tail := "-" + digest(raw) + "-" + tid
	room := NameLimit - len("fab-") - len(tail)
	if room < 1 {
		room = 1
	}
	core := agent
	if teamName != "" {
		core = teamName + "-" + agent
	}
	if len(core) > room {
		core = core[:room]
	}
	core = strings.TrimRight(core, "-")
	return "fab-" + core + tail
}

var ticketTail = regexp.MustCompile(`-t-(\d+)$`)

// TicketOf entspricht hc.ticket_of.
func TicketOf(name string) (string, bool) {
	match := ticketTail.FindStringSubmatch(strings.ToLower(name))
	if match == nil {
		return "", false
	}
	return "T-" + match[1], true
}

// OrchestratorName entspricht hc.orchestrator_name.
func OrchestratorName(team string) string {
	team = Clean(team)
	raw := "fab-" + team + OrchestratorSuffix
	if len(raw) <= NameLimit {
		return raw
	}
	room := NameLimit - len("fab-") - len(OrchestratorSuffix) - 1 - 6
	if room < 1 {
		room = 1
	}
	if len(team) < room {
		room = len(team)
	}
	return "fab-" + team[:room] + "-" + digest(raw) + OrchestratorSuffix
}

// IsOrchestrator entspricht hc.is_orchestrator.
func IsOrchestrator(name string) bool {
	return name == Orchestrator || strings.HasSuffix(name, OrchestratorSuffix)
}
