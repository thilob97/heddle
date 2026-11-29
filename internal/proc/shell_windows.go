//go:build windows

package proc

import "os/exec"

// Shell baut `sh -c <command>`. Git für Windows liefert sh mit; heddle
// braucht git ohnehin, und .fabric/verify.sh ist ein POSIX-Skript. Fehlt sh,
// meldet der Start einen klaren Fehler.
func Shell(command string) *exec.Cmd { return Command("sh", "-c", command) }
