//go:build !windows

package proc

import "os/exec"

// Shell baut `sh -c <command>`: Prüfskripte und Pipeline-Schritte sind
// POSIX-Shell.
func Shell(command string) *exec.Cmd { return Command("sh", "-c", command) }
