// Package proc kapselt die Prozess- und Shell-Eigenheiten der Systeme:
// Start von Kommandozeilen-Stubs, Ablösen vom Elternprozess, Beenden ganzer
// Prozessbäume und die Frage, ob eine PID noch lebt.
package proc

import (
	"context"
	"os/exec"
)

// Command entspricht exec.Command, startet unter Windows aber ein über PATH
// gefundenes .cmd/.bat-Skript über cmd.exe: CreateProcess kann Batchdateien
// nicht selbst ausführen.
func Command(name string, args ...string) *exec.Cmd {
	if cmd, ok := platformCommand(nil, name, args); ok {
		return cmd
	}
	return exec.Command(name, args...)
}

// CommandContext entspricht exec.CommandContext mit derselben Batch-Behandlung
// wie Command.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	if cmd, ok := platformCommand(ctx, name, args); ok {
		return cmd
	}
	return exec.CommandContext(ctx, name, args...)
}
