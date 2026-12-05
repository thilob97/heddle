//go:build !windows

package cli

import "syscall"

// runTUIProcess ersetzt den laufenden Prozess durch heddle-tui; Terminal,
// Signale und Exit-Code gehen damit unmittelbar an die Oberfläche über.
func runTUIProcess(path string, args, environ []string, _ Env) error {
	return syscall.Exec(path, append([]string{path}, args...), environ)
}
