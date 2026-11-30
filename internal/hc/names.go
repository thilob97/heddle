// Terminalnamen und Ticket-IDs.
package hc

import (
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	// Orchestrator ist das alte globale Orchestrator-Terminal.
	Orchestrator = "heddle-orchestrator"
	// OrchestratorSuffix endet jedes Team-Orchestrator-Terminal.
	OrchestratorSuffix = "-orchestrator"
	// NameLimit ist die Höchstlänge eines Terminalnamens.
	NameLimit = 32
)

var nameCleaner = regexp.MustCompile(`[^a-z0-9-]`)

// Clean macht aus einem Namen ein kleines, bindestrichgetrenntes Kürzel.
func Clean(raw string) string {
	return strings.Trim(nameCleaner.ReplaceAllString(strings.ToLower(raw), "-"), "-")
}

// digest liefert die ersten sechs Stellen des SHA-1.
func digest(raw string) string {
	sum := sha1.Sum([]byte(raw))
	return hex.EncodeToString(sum[:])[:6]
}

// TerminalName baut den Terminlnamen aus Agent, Ticket und Team.
func TerminalName(agent, tid string, team *string) string {
	tid = Clean(tid)
	agent = Clean(agent)
	teamName := ""
	if team != nil {
		teamName = Clean(*team)
	}
	raw := "heddle-" + agent + "-" + tid
	if teamName != "" {
		raw = "heddle-" + teamName + "-" + agent + "-" + tid
	}
	if len(raw) <= NameLimit {
		return raw
	}
	tail := "-" + digest(raw) + "-" + tid
	room := NameLimit - len("heddle-") - len(tail)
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
	return "heddle-" + core + tail
}

var ticketTail = regexp.MustCompile(`-t-(\d+)$`)

// TicketOf liest die Ticket-ID aus einem Terminlnamen.
func TicketOf(name string) (string, bool) {
	match := ticketTail.FindStringSubmatch(strings.ToLower(name))
	if match == nil {
		return "", false
	}
	return "T-" + match[1], true
}

// OrchestratorName baut den Terminlnamen des Orchestrators.
func OrchestratorName(team string) string {
	team = Clean(team)
	raw := "heddle-" + team + OrchestratorSuffix
	if len(raw) <= NameLimit {
		return raw
	}
	room := NameLimit - len("heddle-") - len(OrchestratorSuffix) - 1 - 6
	if room < 1 {
		room = 1
	}
	if len(team) < room {
		room = len(team)
	}
	return "heddle-" + team[:room] + "-" + digest(raw) + OrchestratorSuffix
}

// IsOrchestrator meldet, ob ein Name zum Orchestrator gehört.
func IsOrchestrator(name string) bool {
	return name == Orchestrator || strings.HasSuffix(name, OrchestratorSuffix)
}
