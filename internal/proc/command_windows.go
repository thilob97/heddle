//go:build windows

package proc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// platformCommand erkennt über PATH gefundene .cmd/.bat-Skripte und führt sie
// über cmd.exe aus. CreateProcess kann Batchdateien nicht direkt starten;
// ohne den Umweg scheiterten gerade die Test-Stubs (hc, herdr-app, gh).
func platformCommand(ctx context.Context, name string, args []string) (*exec.Cmd, bool) {
	path, batch := lookPathBatch(name)
	if !batch {
		return nil, false
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, comspec)
	} else {
		cmd = exec.Command(comspec)
	}
	cmd.Args = []string{comspec}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: batchCmdLine(path, args)}
	return cmd, true
}

// lookPathBatch sucht name wie cmd.exe/PATHEXT, prüft aber .cmd/.bat in jeder
// PATH-Zeile selbst. exec.LookPath hängt sich an PATHEXT; fehlt dort .CMD
// (etwa unter Git-Bash), fände es eine echte gh.exe in einem späteren
// Verzeichnis statt des Stubs im ersten.
func lookPathBatch(name string) (string, bool) {
	if strings.ContainsAny(name, `:\/`) {
		extension := strings.ToLower(filepath.Ext(name))
		return name, extension == ".cmd" || extension == ".bat"
	}
	for _, folder := range filepath.SplitList(os.Getenv("PATH")) {
		if folder == "" {
			folder = "."
		}
		for _, extension := range []string{".com", ".exe", ".bat", ".cmd"} {
			candidate := filepath.Join(folder, name+extension)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			return candidate, extension == ".bat" || extension == ".cmd"
		}
	}
	return "", false
}

// batchCmdLine baut die Zeile für `cmd.exe /d /s /c`: Die äußeren
// Anführungszeichen bleiben stehen, weil cmd sie bei /s nur einmal abzieht.
func batchCmdLine(path string, args []string) string {
	var out strings.Builder
	out.WriteString(`/d /s /c ""`)
	out.WriteString(path)
	out.WriteString(`"`)
	for _, arg := range args {
		out.WriteString(" ")
		out.WriteString(quoteBatchArg(arg))
	}
	out.WriteString(`"`)
	return out.String()
}

// quoteBatchArg setzt ein Argument nur bei Bedarf in Anführungszeichen; cmd
// kennt kein Backslash-Escaping, eingebettete Anführungszeichen werden
// verdoppelt.
func quoteBatchArg(arg string) string {
	if arg == "" {
		return `""`
	}
	// Auch Zeilenumbrüche: cmd zerlegt sonst eine mehrzeilige Argument
	// (etwa den PR-Text für `gh pr create`).
	if !strings.ContainsAny(arg, " \t\r\n\"&|<>^()") {
		return arg
	}
	return `"` + strings.ReplaceAll(arg, `"`, `""`) + `"`
}
