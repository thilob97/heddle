//go:build windows

package cli

import (
	"errors"
	"os"
	"os/exec"
)

// runTUIProcess startet heddle-tui als Kindprozess; Windows kennt kein
// exec-Ersetzen. Ein- und Ausgaben bleiben am Terminal, der Exit-Code wird
// weitergereicht.
func runTUIProcess(path string, args, environ []string, env Env) error {
	command := exec.Command(path, args...)
	command.Env = environ
	command.Stdin = os.Stdin
	command.Stdout = env.Stdout
	command.Stderr = env.Stderr
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return ExitError{Code: exit.ExitCode()}
	}
	return err
}
