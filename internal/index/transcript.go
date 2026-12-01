// Zuordnung von Arbeitsordnern zu den Protokollablagen von omp und Claude.
// costs.go nutzt dieselben Schlüssel für die Kosten; subagents liest damit die
// Subagenten-Protokolle einer laufenden Session.
package index

// OmpSessionsRoot liefert die omp-Protokollablage.
func OmpSessionsRoot() string {
	return rootFromEnv("HEDDLE_OMP_SESSIONS", "~/.omp/agent/sessions")
}

// ClaudeProjectsRoot liefert die Claude-Projektablage.
func ClaudeProjectsRoot() string {
	return rootFromEnv("HEDDLE_CLAUDE_PROJECTS", "~/.claude/projects")
}

// OmpSessionKey bildet den Ordnernamen einer omp-Session aus dem Arbeitsordner.
func OmpSessionKey(path string) string { return ompKey(path) }

// ClaudeProjectKey bildet den Ordnernamen eines Claude-Projekts aus dem
// Arbeitsordner.
func ClaudeProjectKey(path string) string { return claudeKey(path) }
