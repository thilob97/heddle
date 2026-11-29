//go:build !windows

package proc

import (
	"context"
	"os/exec"
)

// platformCommand braucht auf Unix keine Sonderbehandlung.
func platformCommand(context.Context, string, []string) (*exec.Cmd, bool) {
	return nil, false
}
