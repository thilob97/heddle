// Kommandozeilen-Starter für die Abnahmesuite auf Windows.
//
// Windows führt Shebang-Skripte und `.cmd`-Shims nur über cmd.exe aus; cmd.exe
// kann Argumente mit Zeilenumbrüchen nicht weitergeben. Die Suite legt deshalb
// neben jedes Hilfsprogramm dieses Programm als `<name>.exe` und das Skript als
// `<name>.py` bzw. `<name>.sh`. CreateProcess reicht die Argumente dann
// unverändert an Python weiter.
//
// Für sh-Skripte muss die Kommandozeile jedes Argument in Anführungszeichen
// setzen: das MSYS-sh verwirft sonst unquoted `{`/`}` (etwa in
// `main^{commit}`) schon beim Start, bevor das Skript sie sieht.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "heddle-stub:", err)
		os.Exit(127)
	}
	base := strings.TrimSuffix(exe, filepath.Ext(exe))
	var cmd *exec.Cmd
	switch {
	case fileExists(base + ".py"):
		python := os.Getenv("HEDDLE_STUB_PYTHON")
		if python == "" {
			python = "python"
		}
		cmd = exec.Command(python, append([]string{base + ".py"}, os.Args[1:]...)...)
	case fileExists(base + ".sh"):
		cmd = shCommand(base+".sh", os.Args[1:])
	default:
		fmt.Fprintf(os.Stderr, "heddle-stub: kein Skript neben %s\n", exe)
		os.Exit(127)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "heddle-stub:", err)
		os.Exit(127)
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
