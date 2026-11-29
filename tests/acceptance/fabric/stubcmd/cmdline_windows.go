//go:build windows

package main

import (
	"os/exec"
	"strings"
	"syscall"
)

// shCommand startet ein sh-Skript mit einer Kommandozeile, in der jedes
// Argument in Anführungszeichen steht. Ohne die Quotes verwirft das MSYS-sh
// unquoted `{`/`}` (etwa in `main^{commit}`) schon beim Start.
func shCommand(script string, args []string) *exec.Cmd {
	cmd := exec.Command("sh")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: quotedCommandLine(
		cmd.Path, append([]string{script}, args...))}
	return cmd
}

// quotedCommandLine folgt der Windows-Regel für Backslashes vor
// Anführungszeichen, die auch Cygwin/MSYS beim Start anwendet.
func quotedCommandLine(program string, args []string) string {
	var out strings.Builder
	out.WriteString(quoteArg(program))
	for _, arg := range args {
		out.WriteByte(' ')
		out.WriteString(quoteArg(arg))
	}
	return out.String()
}

func quoteArg(arg string) string {
	var out strings.Builder
	out.WriteByte('"')
	slashes := 0
	for index := 0; index < len(arg); index++ {
		switch arg[index] {
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				out.WriteString(`\\`)
			}
			out.WriteString(`\"`)
		default:
			for ; slashes > 0; slashes-- {
				out.WriteByte('\\')
			}
			out.WriteByte(arg[index])
		}
	}
	for ; slashes > 0; slashes-- {
		out.WriteString(`\\`)
	}
	out.WriteByte('"')
	return out.String()
}
