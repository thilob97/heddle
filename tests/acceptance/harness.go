// Package acceptance ist die Go-Fassung der Abnahmesuite: jeder Test treibt
// ausschließlich die gebaute heddle-Binary in einem eigenen temporären Home.
// Dieses Paket liefert die Fixture-Hilfen; die Testdateien liegen im
// Schwesterpaket acceptance_test (schwarzer Kasten).
package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// Die von TestMain einmal gebauten Programme.
var (
	HeddleBin    string
	HeddlewBin   string
	StubBin      string
	RealGit      string
	TemplateRepo string
)

// Windows unterscheidet sich in Pfaden, Symlinks und Programmsuffixen.
const isWindows = runtime.GOOS == "windows"

// Result ist ein abgeschlossener CLI-Aufruf.
type Result struct {
	Stdout string
	Stderr string
	// Code ist der Exit-Code; endete der Prozess durch ein Signal, ist er
	// negativ.
	Code int
	// Signal ist die Signalnummer bei einem Signalende, sonst 0.
	Signal int
}

// OK schlägt fehl, wenn der Aufruf nicht mit 0 endet.
func (r Result) OK(t *testing.T) Result {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("Exit %d\nstdout:\n%s\nstderr:\n%s", r.Code, r.Stdout, r.Stderr)
	}
	return r
}

// Failed schlägt fehl, wenn der Aufruf mit 0 endet.
func (r Result) Failed(t *testing.T) Result {
	t.Helper()
	if r.Code == 0 {
		t.Fatalf("unerwartet Exit 0\nstdout:\n%s\nstderr:\n%s", r.Stdout, r.Stderr)
	}
	return r
}

// Combined liefert beide Ausgabeströme zusammen.
func (r Result) Combined() string { return r.Stdout + r.Stderr }

const defaultTimeout = 120 * time.Second

// Case ist der Fixture-Zustand eines Tests: temporäres Home, Roster,
// Stubs und Umgebung.
type Case struct {
	T *testing.T

	Tmp       string
	Home      string
	FakeHome  string
	Config    string
	RosterDir string
	Bin       string
	TmpDir    string

	HCLog      string
	LSJSON     string
	GetJSON    string
	ReadJSON   string
	ClaudeJSON string
	HerdrLog   string
	HerdrLS    string
	GhLog      string
	GhState    string

	RosterPath string

	env        map[string]string
	ownedRepos []string
}

// NewCase legt den Fixture-Zustand an. Der Aufrufer ruft danach meist
// t.Parallel().
func NewCase(t *testing.T) *Case {
	t.Helper()
	root, err := os.MkdirTemp("", "fabtest-")
	if err != nil {
		t.Fatalf("Temp-Ordner: %v", err)
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	c := &Case{T: t, Tmp: root}
	t.Cleanup(func() { removeTree(root) })

	c.Home = c.Path("data")
	c.FakeHome = c.Path("home")
	c.Config = c.Path("config.toml")
	c.RosterDir = c.Path("fabric")
	c.Bin = c.Path("bin")
	c.TmpDir = c.Path("tmp")
	for _, folder := range []string{
		c.Home, c.FakeHome, filepath.Join(c.RosterDir, "prompts"), c.Bin, c.TmpDir,
	} {
		if err := os.MkdirAll(folder, 0o777); err != nil {
			t.Fatalf("Ordner %s: %v", folder, err)
		}
	}

	c.WriteFile(filepath.Join(c.RosterDir, "prompts", "preamble.md"), preamble)
	c.WriteFile(filepath.Join(c.RosterDir, "prompts", "orchestrator.md"),
		"Orchestrator-Rolle: formuliere aus und verteile.\n")
	c.WriteFile(filepath.Join(c.RosterDir, "prompts", "zap.md"),
		"Zap-Rolle: setze das Ticket um.\n")
	c.WriteFile(filepath.Join(c.RosterDir, "prompts", "ada.md"),
		"Ada-Rolle: prüfe das Ticket.\n")
	c.RosterPath = filepath.Join(c.RosterDir, "roster.json")

	c.HCLog = c.Path("hc.log")
	c.LSJSON = c.Path("ls.json")
	c.GetJSON = c.Path("get.json")
	c.ReadJSON = c.Path("read.json")
	c.ClaudeJSON = c.Path("claude.json")
	c.HerdrLog = c.Path("herdr.log")
	c.HerdrLS = c.Path("herdr-ls.json")
	c.WriteFile(c.HCLog, "")
	c.WriteFile(c.HerdrLog, "")
	c.setLiveMaps(map[string]string{})
	c.setJSON(c.GetJSON, map[string]any{})
	c.WriteFile(c.ReadJSON, "{}")
	c.WriteFile(c.HerdrLS, `{"spaces": [{"id": "sp-fabric", "name": "Fabric"}]}`)

	// Datenbank samt Vorgaben anlegen und die Fixtures übernehmen.
	if err := store.Ensure(c.Home); err != nil {
		t.Fatalf("Ablage anlegen: %v", err)
	}
	c.seedPrompts()
	c.WriteRoster(nil)

	c.InstallStub("hc")
	c.InstallStub("herdr-app")
	c.InstallStub("true")

	c.env = c.baseEnv()
	return c
}

const preamble = ("# Ticket {id}: {title}\n\n" +
	"Du bist {agent} ({role}) im Worktree {worktree} auf {branch} (Basis {base}). " +
	"Prüferin ist {reviewer}.\n")

// ------------------------------------------------------------------ Pfade

// Path hängt Teile an den Testordner.
func (c *Case) Path(parts ...string) string {
	return filepath.Join(append([]string{c.Tmp}, parts...)...)
}

// Attachment liefert den Standardpfad einer Cache-Datei.
func (c *Case) Attachment(tid, name string) string {
	return filepath.Join(c.Home, "cache", "attachments", tid, name)
}

// StandardHome ist der eingebaute Datenordner des Systems unter dem Fake-Home.
func (c *Case) StandardHome() string {
	if isWindows {
		return filepath.Join(c.FakeHome, "AppData", "Local", "heddle")
	}
	return filepath.Join(c.FakeHome, ".local", "share", "heddle")
}

// UnixStandardHome ist der Unix-Datenordner, auch unter Windows.
func (c *Case) UnixStandardHome() string {
	return filepath.Join(c.FakeHome, ".local", "share", "heddle")
}

// WriteFile legt eine Textdatei mit LF an.
func (c *Case) WriteFile(path, text string) {
	c.T.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		c.T.Fatalf("Ordner für %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		c.T.Fatalf("schreibe %s: %v", path, err)
	}
}

// ReadFile liest eine Textdatei.
func (c *Case) ReadFile(path string) string {
	c.T.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		c.T.Fatalf("lese %s: %v", path, err)
	}
	return string(data)
}

// Exists meldet, ob ein Pfad existiert.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Symlink setzt einen Symlink; nicht mögliche Plattformen überspringen.
func (c *Case) Symlink(target, link string) {
	c.T.Helper()
	if err := os.Symlink(target, link); err != nil {
		c.T.Skipf("Symlink nicht möglich (%v)", err)
	}
}

// AssertMode prüft Unix-Dateirechte; Windows kennt nur Read-only.
func (c *Case) AssertMode(path string, mode os.FileMode) {
	c.T.Helper()
	if isWindows {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		c.T.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != mode {
		c.T.Fatalf("%s hat Modus %o, erwartet %o", path, got, mode)
	}
}

// ---------------------------------------------------------------- Programme

// InstallStub kopiert das Stub-Programm unter `name` in den PATH-Ordner.
func (c *Case) InstallStub(name string) string {
	return c.InstallStubAt(c.Bin, name)
}

// stubPath nennt den Ablageort eines Stubs im PATH-Ordner.
func stubPath(folder, name string) string {
	target := filepath.Join(folder, name)
	if isWindows {
		target += ".exe"
	}
	return target
}

// InstallStubAt kopiert das Stub-Programm in einen beliebigen Ordner.
func (c *Case) InstallStubAt(folder, name string) string {
	c.T.Helper()
	if err := os.MkdirAll(folder, 0o777); err != nil {
		c.T.Fatalf("Ordner %s: %v", folder, err)
	}
	target := stubPath(folder, name)
	if err := copyFile(StubBin, target); err != nil {
		c.T.Fatalf("Stub %s: %v", name, err)
	}
	return target
}

// RemoveProgram nimmt ein Hilfsprogramm samt Plattform-Suffixen aus PATH.
func (c *Case) RemoveProgram(name string) {
	c.T.Helper()
	for _, candidate := range []string{
		filepath.Join(c.Bin, name),
		filepath.Join(c.Bin, name+".exe"),
		filepath.Join(c.Bin, name+".sh"),
		filepath.Join(c.Bin, name+".cmd"),
	} {
		_ = os.Remove(candidate)
	}
}

// WriteShellProgram legt ein POSIX-Shell-Hilfsprogramm an (Unix). Auf
// Windows wird es über Git-sh gestartet; die Suite braucht das nur noch für
// Sonderfälle — Stubs sind der Normalfall.
func (c *Case) WriteShellProgram(path, text string) {
	c.T.Helper()
	if !isWindows {
		c.WriteFile(path, text)
		if err := os.Chmod(path, 0o755); err != nil {
			c.T.Fatalf("chmod %s: %v", path, err)
		}
		return
	}
	shell, err := exec.LookPath("sh")
	if err != nil {
		c.T.Skip("sh fehlt (Git für Windows installieren)")
	}
	script := path + ".sh"
	c.WriteFile(script, text)
	c.WriteFile(path+".cmd", fmt.Sprintf("@echo off\r\n\"%s\" \"%%~dp0%s\" %%*\r\nexit /b %%ERRORLEVEL%%\r\n",
		shell, filepath.Base(script)))
}

// InstallGitShim legt den git-Stub nach PATH und merkt sich das echte git.
// Fehlerverhalten steuern GIT_FAIL_BRANCH_DELETE und GIT_FAIL_PUSH_DELETE.
func (c *Case) InstallGitShim() {
	c.T.Helper()
	c.InstallStub("git")
	if RealGit == "" {
		c.T.Fatal("git nicht gefunden")
	}
	c.env["GIT_REAL"] = RealGit
}

// LaunchctlStub installiert den launchctl-Stub und liefert den Log-Pfad.
func (c *Case) LaunchctlStub() string {
	c.InstallStub("launchctl")
	return c.Path("launchctl.log")
}

// SystemctlStub installiert den systemctl-Stub und liefert den Log-Pfad.
func (c *Case) SystemctlStub() string {
	c.InstallStub("systemctl")
	return c.Path("systemctl.log")
}

// SchtasksStub installiert den schtasks-Stub und liefert Log und Task-Datei.
func (c *Case) SchtasksStub() (log, task string) {
	c.InstallStub("schtasks")
	return c.Path("schtasks.log"), c.Path("schtasks.task")
}

// HomebrewBinary simuliert eine Homebrew-Installation: Binary im Cellar und
// ein Link unter opt/.
func (c *Case) HomebrewBinary() (binary, opt string) {
	c.T.Helper()
	prefix := c.Path("homebrew")
	cellar := filepath.Join(prefix, "Cellar", "heddle", "0.3.0", "bin")
	if err := os.MkdirAll(cellar, 0o777); err != nil {
		c.T.Fatalf("Cellar: %v", err)
	}
	binary = filepath.Join(cellar, "heddle")
	if err := copyFile(HeddleBin, binary); err != nil {
		c.T.Fatalf("Homebrew-Binary: %v", err)
	}
	optDir := filepath.Join(prefix, "opt", "heddle", "bin")
	if err := os.MkdirAll(optDir, 0o777); err != nil {
		c.T.Fatalf("opt: %v", err)
	}
	opt = filepath.Join(optDir, "heddle")
	if err := os.Symlink(binary, opt); err != nil {
		c.T.Fatalf("opt-Link: %v", err)
	}
	return binary, opt
}

// ---------------------------------------------------------------- Aufrufe

// Run führt heddle im Testordner aus.
func (c *Case) Run(args ...string) Result {
	return c.RunEnv(nil, args...)
}

// RunEnv führt heddle mit zusätzlichen Umgebungswerten aus.
func (c *Case) RunEnv(extra map[string]string, args ...string) Result {
	return c.RunEnvIn(extra, c.Tmp, args...)
}

// RunIn führt heddle in einem bestimmten Ordner aus.
func (c *Case) RunIn(dir string, args ...string) Result {
	return c.RunEnvIn(nil, dir, args...)
}

// RunEnvIn ist Run mit Umgebung und Arbeitsordner.
func (c *Case) RunEnvIn(extra map[string]string, dir string, args ...string) Result {
	c.T.Helper()
	return c.Exec(HeddleBin, extra, dir, args...)
}

// RunInput wie Run, mit Standardeingabe.
func (c *Case) RunInput(text string, args ...string) Result {
	c.T.Helper()
	cmd := c.command(HeddleBin, nil, c.Tmp, args)
	cmd.Stdin = strings.NewReader(text)
	return c.finish(cmd)
}

// Exec startet ein beliebiges Programm mit der Fixture-Umgebung.
func (c *Case) Exec(binary string, extra map[string]string, dir string, args ...string) Result {
	c.T.Helper()
	return c.finish(c.command(binary, extra, dir, args))
}

// OK führt aus und verlangt Exit 0.
func (c *Case) OK(args ...string) Result {
	c.T.Helper()
	return c.Run(args...).OK(c.T)
}

// OKEnv wie OK mit zusätzlicher Umgebung.
func (c *Case) OKEnv(extra map[string]string, args ...string) Result {
	c.T.Helper()
	return c.RunEnv(extra, args...).OK(c.T)
}

// OKIn wie OK in einem Arbeitsordner.
func (c *Case) OKIn(dir string, args ...string) Result {
	c.T.Helper()
	return c.RunIn(dir, args...).OK(c.T)
}

// Fail führt aus und verlangt einen Fehler-Exit.
func (c *Case) Fail(args ...string) Result {
	c.T.Helper()
	return c.Run(args...).Failed(c.T)
}

// FailEnv wie Fail mit zusätzlicher Umgebung.
func (c *Case) FailEnv(extra map[string]string, args ...string) Result {
	c.T.Helper()
	return c.RunEnv(extra, args...).Failed(c.T)
}

// ExecOK startet ein Programm und verlangt Exit 0.
func (c *Case) ExecOK(binary string, extra map[string]string, dir string, args ...string) Result {
	c.T.Helper()
	return c.Exec(binary, extra, dir, args...).OK(c.T)
}

// lockedBuffer sammelt Ausgaben, während der Prozess läuft, und erlaubt
// gleichzeitiges Lesen (etwa auf "locked" warten).
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Proc ist ein gestarteter Hintergrundprozess.
type Proc struct {
	cmd    *exec.Cmd
	stdout *lockedBuffer
	stderr *lockedBuffer
	stdin  io.WriteCloser
}

// Start startet heddle im Hintergrund (etwa zwei parallele Ticks).
func (c *Case) Start(args ...string) *Proc {
	return c.StartEnv(nil, args...)
}

// StartEnv startet heddle im Hintergrund mit zusätzlicher Umgebung.
func (c *Case) StartEnv(extra map[string]string, args ...string) *Proc {
	c.T.Helper()
	return c.startCommand(c.command(HeddleBin, extra, c.Tmp, args), false)
}

// StartEnvIn startet heddle im Hintergrund in einem bestimmten Ordner.
func (c *Case) StartEnvIn(extra map[string]string, dir string, args ...string) *Proc {
	c.T.Helper()
	return c.startCommand(c.command(HeddleBin, extra, dir, args), false)
}

// StartStub startet den Stub unter `name` im Hintergrund, mit stdin-Rohr.
// Damit lassen sich Sperrhalter und blockierende Aufrufe nachbilden.
func (c *Case) StartStub(name string, extra map[string]string, args ...string) *Proc {
	c.T.Helper()
	binary := filepath.Join(c.Bin, name)
	if isWindows {
		binary += ".exe"
	}
	return c.startCommand(c.command(binary, extra, c.Tmp, args), true)
}

// StartLockHolder hält die Ablagesperre, bis stdin geschlossen wird.
func (c *Case) StartLockHolder() *Proc {
	c.InstallStub("lock-holder")
	return c.StartStub("lock-holder", nil)
}

func (c *Case) startCommand(cmd *exec.Cmd, stdinPipe bool) *Proc {
	c.T.Helper()
	proc := &Proc{cmd: cmd, stdout: &lockedBuffer{}, stderr: &lockedBuffer{}}
	cmd.Stdout = proc.stdout
	cmd.Stderr = proc.stderr
	if stdinPipe {
		pipe, err := cmd.StdinPipe()
		if err != nil {
			c.T.Fatalf("stdin: %v", err)
		}
		proc.stdin = pipe
	}
	if err := cmd.Start(); err != nil {
		c.T.Fatalf("start %v: %v", cmd.Args, err)
	}
	return proc
}

// Output ist die bisherige Standardausgabe.
func (p *Proc) Output() string { return p.stdout.String() }

// Errors ist die bisherige Fehlerausgabe.
func (p *Proc) Errors() string { return p.stderr.String() }

// CloseStdin beendet einen Halter, der auf stdin wartet.
func (p *Proc) CloseStdin() {
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
}

// PID ist die Prozess-ID, solange der Prozess gestartet ist (sonst 0).
func (p *Proc) PID() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Signal schickt ein Signal an den Prozess. Unter Windows unterstützt Go nur
// os.Kill; andere Signale liefern dort einen Fehler.
func (p *Proc) Signal(sig os.Signal) error {
	if p.cmd.Process == nil {
		return os.ErrProcessDone
	}
	return p.cmd.Process.Signal(sig)
}

// Kill beendet den Prozess hart.
func (p *Proc) Kill() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

// WaitForOutput prüft alle 50 ms, bis die Ausgabe den Text enthält.
func (p *Proc) WaitForOutput(text string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if strings.Contains(p.Output(), text) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Wait wartet und liefert das Ergebnis.
func (p *Proc) Wait(t *testing.T) Result {
	t.Helper()
	err := p.cmd.Wait()
	code, signal := 0, 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			signal = exitSignal(exit.ProcessState)
			if signal > 0 {
				code = -signal
			} else {
				code = exit.ExitCode()
			}
		} else {
			t.Fatalf("Prozess: %v", err)
		}
	}
	return Result{Stdout: p.stdout.String(), Stderr: p.stderr.String(), Code: code, Signal: signal}
}

func (c *Case) command(binary string, extra map[string]string, dir string, args []string) *exec.Cmd {
	c.T.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = c.environ(extra)
	return cmd
}

func (c *Case) finish(cmd *exec.Cmd) Result {
	c.T.Helper()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		c.T.Fatalf("start %s: %v", strings.Join(cmd.Args, " "), err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code, signal := 0, 0
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				signal = exitSignal(exit.ProcessState)
				if signal > 0 {
					code = -signal
				} else {
					code = exit.ExitCode()
				}
			} else {
				c.T.Fatalf("Prozess %s: %v", strings.Join(cmd.Args, " "), err)
			}
		}
		return Result{Stdout: stdout.String(), Stderr: stderr.String(), Code: code, Signal: signal}
	case <-time.After(defaultTimeout):
		_ = cmd.Process.Kill()
		<-done
		c.T.Fatalf("Zeitlimit: %s", strings.Join(cmd.Args, " "))
		return Result{}
	}
}

// SetEnv setzt einen Basiswert für alle folgenden Aufrufe.
func (c *Case) SetEnv(key, value string) { c.env[key] = value }

// EnvValue liest einen Basiswert.
func (c *Case) EnvValue(key string) string { return c.env[key] }

// BaseEnv kopiert die Basisumgebung.
func (c *Case) BaseEnv() map[string]string {
	out := make(map[string]string, len(c.env))
	for key, value := range c.env {
		out[key] = value
	}
	return out
}

func (c *Case) baseEnv() map[string]string {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		env[key] = value
	}
	// Alles entfernen, was aus der echten Sitzung stören könnte.
	for key := range env {
		switch {
		case key == "HEDDLE_HOME", key == "HEDDLE_CONFIG", key == "XDG_CONFIG_HOME",
			key == "HEDDLE_NOW", key == "HEDDLE_STUB_EXE",
			key == "HEDDLE_CLAUDE_JSON", key == "HEDDLE_TEST_ROOT",
			key == "HEDDLE_TICK_AUTOSTART", key == "HEDDLE_LAUNCH_AGENTS_DIR",
			key == "HEDDLE_SYSTEMD_USER_DIR", key == "LAUNCHCTL_LOG",
			key == "SYSTEMCTL_LOG", key == "SCHTASKS_LOG", key == "SCHTASKS_TASK",
			key == "GIT_REAL", key == "HEDDLE_HC", key == "HEDDLE_HERDR_APP":
			delete(env, key)
		case strings.HasPrefix(key, "HC_"), strings.HasPrefix(key, "HERDR_"),
			strings.HasPrefix(key, "GH_"), strings.HasPrefix(key, "GIT_FAIL_"),
			strings.HasPrefix(key, "GIT_WORKTREE_"),
			strings.HasPrefix(key, "HEDDLE_TICK_NO_"):
			delete(env, key)
		}
	}
	localApp := filepath.Join(c.FakeHome, "AppData", "Local")
	roamingApp := filepath.Join(c.FakeHome, "AppData", "Roaming")
	env["HOME"] = c.FakeHome
	env["USERPROFILE"] = c.FakeHome
	env["LOCALAPPDATA"] = localApp
	env["APPDATA"] = roamingApp
	env["HEDDLE_HOME"] = c.Home
	env["HEDDLE_CONFIG"] = c.Config
	env["HEDDLE_CLAUDE_JSON"] = c.ClaudeJSON
	env["HC_LOG"] = c.HCLog
	env["HC_LS"] = c.LSJSON
	env["HC_GET"] = c.GetJSON
	env["HC_READ"] = c.ReadJSON
	env["HERDR_LOG"] = c.HerdrLog
	env["HERDR_LS"] = c.HerdrLS
	env["HEDDLE_HC"] = stubPath(c.Bin, "hc")
	env["HEDDLE_HERDR_APP"] = stubPath(c.Bin, "herdr-app")
	env["HEDDLE_TICK_AUTOSTART"] = "0"
	env["HEDDLE_TEST_GUARD"] = "1"
	env["HEDDLE_TEST_ROOT"] = c.Tmp
	env["TMPDIR"] = c.TmpDir
	env["TMP"] = c.TmpDir
	env["TEMP"] = c.TmpDir
	env["GIT_CONFIG_NOSYSTEM"] = "1"
	if global := os.Getenv("GIT_CONFIG_GLOBAL"); global != "" {
		env["GIT_CONFIG_GLOBAL"] = global
	}
	env["PATH"] = c.Bin + string(os.PathListSeparator) + env["PATH"]
	return env
}

func (c *Case) environ(extra map[string]string) []string {
	merged := make(map[string]string, len(c.env)+len(extra))
	for key, value := range c.env {
		merged[key] = value
	}
	for key, value := range extra {
		merged[key] = value
	}
	keys := make([]string, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+merged[key])
	}
	return out
}

// --------------------------------------------------------------- Prüfungen

// Contains verlangt einen Teilstring.
func (c *Case) Contains(haystack, needle string) {
	c.T.Helper()
	if !strings.Contains(haystack, needle) {
		c.T.Fatalf("erwartet %q in:\n%s", needle, haystack)
	}
}

// NotContains verlangt das Fehlen eines Teilstrings.
func (c *Case) NotContains(haystack, needle string) {
	c.T.Helper()
	if strings.Contains(haystack, needle) {
		c.T.Fatalf("unerwartet %q in:\n%s", needle, haystack)
	}
}

// Equal vergleicht zwei Werte tief.
func (c *Case) Equal(want, got any) {
	c.T.Helper()
	if !reflect.DeepEqual(want, got) {
		c.T.Fatalf("erwartet %#v, bekommen %#v", want, got)
	}
}

// True verlangt eine wahre Bedingung.
func (c *Case) True(cond bool, format string, args ...any) {
	c.T.Helper()
	if !cond {
		c.T.Fatalf(format, args...)
	}
}

// False verlangt eine falsche Bedingung.
func (c *Case) False(cond bool, format string, args ...any) {
	c.T.Helper()
	if cond {
		c.T.Fatalf(format, args...)
	}
}

// NotEqual verlangt Ungleichheit.
func (c *Case) NotEqual(want, got any) {
	c.T.Helper()
	if reflect.DeepEqual(want, got) {
		c.T.Fatalf("unerwartet gleich: %#v", got)
	}
}

// Regex verlangt einen Treffer.
func (c *Case) Regex(pattern, text string) {
	c.T.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		c.T.Fatalf("%q passt nicht auf:\n%s", pattern, text)
	}
}

// WaitFor prüft alle 50 ms, bis die Bedingung wahr wird.
func (c *Case) WaitFor(predicate func() bool, timeout time.Duration) bool {
	c.T.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if predicate() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Now liefert die aktuelle Zeit in Millisekunden.
func Now() int64 {
	value, err := clock.NowMS()
	if err != nil {
		return time.Now().UnixMilli()
	}
	return value
}

// Ago liegt `minutes` Minuten zurück.
func Ago(minutes float64) int64 { return Now() - int64(minutes*60000) }

// ---------------------------------------------------------------- JSON-Hilfen

// DecodeJSON liest JSON aus einer Ausgabe; Zahlen bleiben json.Number.
func DecodeJSON[T any](c *Case, r Result) T {
	c.T.Helper()
	var value T
	decoder := json.NewDecoder(strings.NewReader(r.Stdout))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		c.T.Fatalf("JSON lesen: %v\n%s", err, r.Stdout)
	}
	return value
}

// DecodeAny liest beliebiges JSON; Zahlen bleiben json.Number.
func DecodeAny(c *Case, text string) any {
	c.T.Helper()
	return DecodeText(c.T, text)
}

// DecodeText liest beliebiges JSON ohne Fixture-Bezug.
func DecodeText(t *testing.T, text string) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("JSON lesen: %v\n%s", err, text)
	}
	return value
}

// Get wandert durch Objekte (string) und Listen (int).
func Get(value any, path ...any) any {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, ok := value.(map[string]any)
			if !ok {
				return nil
			}
			value = object[key]
		case int:
			list, ok := value.([]any)
			if !ok || key < 0 || key >= len(list) {
				return nil
			}
			value = list[key]
		}
	}
	return value
}

// Str liefert einen String-Wert oder "".
func Str(value any, path ...any) string {
	text, _ := Get(value, path...).(string)
	return text
}

// Bool liefert einen Wahrheitswert.
func Bool(value any, path ...any) bool {
	flag, _ := Get(value, path...).(bool)
	return flag
}

// Int liefert eine Zahl als int.
func Int(value any, path ...any) int {
	switch typed := Get(value, path...).(type) {
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	}
	return 0
}

// List liefert eine Liste.
func List(value any, path ...any) []any {
	list, _ := Get(value, path...).([]any)
	return list
}

// Obj liefert ein Objekt.
func Obj(value any, path ...any) map[string]any {
	object, _ := Get(value, path...).(map[string]any)
	return object
}

// Objs liefert eine Liste von Objekten.
func Objs(value any, path ...any) []map[string]any {
	list := List(value, path...)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

// Strs liefert eine Liste von Strings.
func Strs(value any, path ...any) []string {
	list := List(value, path...)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// --------------------------------------------------------------- Ablage

func (c *Case) openDB() *store.DB {
	c.T.Helper()
	db, err := store.OpenHome(c.Home)
	if err != nil {
		c.T.Fatalf("Ablage öffnen: %v", err)
	}
	return db
}

// Ticket liest das Ticket direkt aus der Ablage (wie store.load, ohne
// Lesemodell). Für die Variante mit `waits`, `cost` und Anhang-Cachefeldern
// TicketModel benutzen.
func (c *Case) Ticket(tid string) map[string]any {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	row, err := db.TicketData(tid)
	if err != nil {
		c.T.Fatalf("Ticket %s: %v", tid, err)
	}
	ticket, err := index.Ticket(row)
	if err != nil {
		c.T.Fatalf("Ticket %s: %v", tid, err)
	}
	text, err := jsonv.MarshalString(ticket)
	if err != nil {
		c.T.Fatalf("Ticket %s: %v", tid, err)
	}
	return DecodeAny(c, text).(map[string]any)
}

// TicketModel liest read_models["ticket:<tid>"]: das gespeicherte
// Lesemodell mit `waits`, `cost` und den Anhangfeldern
// (`cache_path`, `mime`, ggf. aktualisierter `path`). Fehlt es, schlägt der
// Test fehl; ein Befehl wie `new`, `show` oder `index` schreibt es.
func (c *Case) TicketModel(tid string) map[string]any {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	var text string
	err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", "ticket:"+tid).Scan(&text)
	if err != nil {
		c.T.Fatalf("Ticket %s hat kein Lesemodell (%v)", tid, err)
	}
	text = strings.TrimSuffix(text, "\n")
	return DecodeAny(c, text).(map[string]any)
}

// PatchTicket überschreibt Felder direkt in der Ablage und frischt das
// Ticket-Lesemodell `ticket:<tid>` auf. Den Index baut weiterhin `index` bzw.
// der nächste CLI-Befehl.
func (c *Case) PatchTicket(tid string, fields map[string]any) map[string]any {
	return c.patchTicket(tid, fields)
}

// PatchTicketDrop wie PatchTicket, entfernt zusätzlich Felder.
func (c *Case) PatchTicketDrop(tid string, fields map[string]any, drop ...string) map[string]any {
	return c.patchTicket(tid, fields, drop...)
}

func (c *Case) patchTicket(tid string, fields map[string]any, drop ...string) map[string]any {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	// Roster vor der Sperre normalisieren: index.Reviewer würde im Lock sonst
	// eine Altform migrieren und die Sperre rekursiv anfordern.
	_, _ = roster.Load(db)
	err := db.Locked(func(tx *store.Tx) error {
		row, err := db.TicketData(tid)
		if err != nil {
			return err
		}
		ticket, err := index.Ticket(row)
		if err != nil {
			return err
		}
		for key, value := range fields {
			ticket.Set(key, toPyJSON(value))
		}
		for _, key := range drop {
			ticket.Delete(key)
		}
		if err := store.WriteTicket(tx, row.ID, ticket); err != nil {
			return err
		}
		// Wie store.save: das Ticket-Lesemodell in derselben Transaktion
		// auffrischen. Den Index baut weiterhin `heddle index` bzw. der Befehl.
		reviewer, err := index.Reviewer(db)
		if err != nil {
			return err
		}
		return lifecycle.WriteTicketModel(db, tx, row.ID, reviewer)
	})
	if err != nil {
		c.T.Fatalf("Ticket %s ändern: %v", tid, err)
	}
	return c.Ticket(tid)
}

// Index liest das Index-Lesemodell (`heddle index` schreibt es).
func (c *Case) Index() map[string]any {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	var text string
	err := db.SQL.QueryRow("SELECT value FROM read_models WHERE key=?", "index").Scan(&text)
	if err != nil {
		c.T.Fatalf("Index-Lesemodell fehlt (%v); vorher `heddle index` laufen lassen", err)
	}
	return DecodeAny(c, text).(map[string]any)
}

// Meta liest einen Wert aus meta ("" wenn er fehlt).
func (c *Case) Meta(key string) string {
	value, _ := c.MetaOK(key)
	return value
}

// MetaOK liest einen Wert und meldet, ob er existiert.
func (c *Case) MetaOK(key string) (string, bool) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	value, found, err := db.MetaValue(key)
	if err != nil {
		c.T.Fatalf("meta %s: %v", key, err)
	}
	return value, found
}

// SetLastTick setzt `meta.last_tick`.
func (c *Case) SetLastTick(at int64) {
	c.T.Helper()
	c.SetMeta("last_tick", fmt.Sprintf("%d", at))
}

// SetMeta schreibt einen Wert in meta.
func (c *Case) SetMeta(key, value string) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		_, err := tx.Exec("INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("meta %s: %v", key, err)
	}
}

// TickDisabledAt meldet die Wächter-Abmeldung (`meta.tick_off`) eines Homs.
func (c *Case) TickDisabledAt(home string) bool {
	c.T.Helper()
	db, err := store.OpenHome(home)
	if err != nil {
		c.T.Fatalf("Ablage %s: %v", home, err)
	}
	defer db.Close()
	_, found, err := db.MetaValue("tick_off")
	if err != nil {
		c.T.Fatalf("meta: %v", err)
	}
	return found
}

// ConfigGet liest einen Rohwert aus config.
func (c *Case) ConfigGet(key string) string {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	value, _, err := db.ConfigGet(key)
	if err != nil {
		c.T.Fatalf("config %s: %v", key, err)
	}
	return value
}

// RosterConfig liefert den gespeicherten Roster als JSON-Text.
func (c *Case) RosterConfig() string { return c.ConfigGet(store.RosterKey) }

// PromptGet liest einen Prompt aus der Ablage.
func (c *Case) PromptGet(path string) (string, bool) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	text, found, err := db.PromptGet(path)
	if err != nil {
		c.T.Fatalf("Prompt %s: %v", path, err)
	}
	return text, found
}

// TemplateGet liest eine Vorlage aus der Ablage.
func (c *Case) TemplateGet(name string) (string, bool) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	text, found, err := db.TemplateGet(name)
	if err != nil {
		c.T.Fatalf("Vorlage %s: %v", name, err)
	}
	return text, found
}

// SetConfigText schreibt einen Rohwert in config samt Index-Auffrischung.
func (c *Case) SetConfigText(key, value string) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		if _, err := db.ConfigSet(tx, key, value); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("config %s: %v", key, err)
	}
}

// SetPrompt schreibt einen Prompt in die Ablage.
func (c *Case) SetPrompt(path, text string) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		if err := db.PromptSet(tx, path, text); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("Prompt %s: %v", path, err)
	}
}

// SetTemplate schreibt eine Vorlage in die Ablage.
func (c *Case) SetTemplate(name, text string) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		if err := db.TemplateSet(tx, name, text); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("Vorlage %s: %v", name, err)
	}
}

// Event ist eine Zeile der Ereignisablage.
type Event struct {
	At     int64
	Kind   string
	Ticket string
	Actor  string
	Target string
	Text   string
	Reason string
}

// EventSeed ist ein einzufügendes Ereignis; At=0 heißt jetzt.
type EventSeed struct {
	At     int64
	Kind   string
	Ticket string
	Actor  string
	Target string
	Text   string
	Reason string
}

// Events liest alle Ereignisse.
func (c *Case) Events() []Event {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	rows, err := db.EventRows()
	if err != nil {
		c.T.Fatalf("Ereignisse: %v", err)
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventOf(row))
	}
	return out
}

func eventOf(row store.Event) Event {
	return Event{
		At:     row.At.Int64,
		Kind:   row.Kind.String,
		Ticket: row.Ticket.String,
		Actor:  row.Actor.String,
		Target: row.Target.String,
		Text:   row.Text.String,
		Reason: row.Reason.String,
	}
}

// AddEvents fügt Ereignisse ein (wie store.event_append mit at).
func (c *Case) AddEvents(rows []EventSeed) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		for _, row := range rows {
			at := row.At
			if at == 0 {
				at = Now()
			}
			if _, err := tx.Exec(
				"INSERT INTO events(at,kind,ticket,actor,target,text,reason) VALUES (?,?,?,?,?,?,?)",
				at, row.Kind, row.Ticket, row.Actor, row.Target, row.Text, row.Reason); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("Ereignisse schreiben: %v", err)
	}
}

// ClearEvents leert die Ereignisablage.
func (c *Case) ClearEvents() {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	err := db.Locked(func(tx *store.Tx) error {
		if _, err := tx.Exec("DELETE FROM events"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		c.T.Fatalf("Ereignisse leeren: %v", err)
	}
}

// Mark ist die Zahl der bisherigen Ereignisse.
func (c *Case) Mark() int { return len(c.Events()) }

// EventsSince liefert neue Ereignisse ab Mark, optional nur einer Art.
func (c *Case) EventsSince(mark int, kind string) []Event {
	rows := c.Events()
	if mark > len(rows) {
		return nil
	}
	rows = rows[mark:]
	if kind == "" {
		return rows
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		if row.Kind == kind {
			out = append(out, row)
		}
	}
	return out
}

// WakeSince liefert Weck-Ereignisse ab Mark, optional nur eines Tickets.
func (c *Case) WakeSince(mark int, ticket string) []Event {
	rows := c.EventsSince(mark, "wake")
	if ticket == "" {
		return rows
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		if row.Ticket == ticket {
			out = append(out, row)
		}
	}
	return out
}

// WakeEvents liefert alle Weck-Ereignisse, optional eines Tickets.
func (c *Case) WakeEvents(ticket string) []Event {
	out := []Event{}
	for _, row := range c.Events() {
		if row.Kind == "wake" && (ticket == "" || row.Ticket == ticket) {
			out = append(out, row)
		}
	}
	return out
}

// Attention liefert die Aufmerksamkeits-Einträge des Index.
func (c *Case) Attention() []map[string]any {
	out := []map[string]any{}
	for _, row := range Objs(c.Index(), "inbox") {
		if Str(row, "kind") == "attention" {
			out = append(out, row)
		}
	}
	return out
}

// ---------------------------------------------------------------- Roster

// WriteRoster schreibt die Roster-Fixture (wie support.write_roster) in
// Datei und Ablage.
func (c *Case) WriteRoster(overrides map[string]any) map[string]any {
	c.T.Helper()
	data := map[string]any{
		"max_sessions": 4,
		"reviewer":     "ada",
		// Abnahmekriterien vor dispatch prüft criteria_test.go eigens.
		"require_criteria": false,
		"orchestrator": map[string]any{
			"argv":   []any{"true"},
			"prompt": "prompts/orchestrator.md",
		},
		"agents": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": []any{"true"}},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
				"prompt": "prompts/ada.md", "argv": []any{"true"}},
		},
	}
	for key, value := range overrides {
		data[key] = value
	}
	// Die Fixture liegt in der aktuellen Form (Blaupausen + Teams) vor.
	if !hasKey(data, "blueprints") {
		agents := Objs(data, "agents")
		blueprints := make([]any, 0, len(agents))
		members := make([]any, 0, len(agents))
		for _, entry := range agents {
			blueprints = append(blueprints, entry)
			members = append(members, map[string]any{"blueprint": Str(entry, "name")})
		}
		data["blueprints"] = blueprints
		if !hasKey(data, "teams") {
			data["teams"] = []any{map[string]any{
				"name":         "herdr-app",
				"repos":        toAnyStrings(c.teamRepos()),
				"orchestrator": data["orchestrator"],
				"members":      members,
				"reviewer":     data["reviewer"],
				"max_sessions": data["max_sessions"],
			}}
		}
	}
	if _, ok := data["max_sessions_total"]; !ok {
		data["max_sessions_total"] = data["max_sessions"]
	}
	c.writeRosterData(data)
	return data
}

func hasKey(data map[string]any, key string) bool {
	_, ok := data[key]
	return ok
}

func (c *Case) writeRosterData(data map[string]any) {
	c.T.Helper()
	text, err := jsonv.MarshalString(toPyJSON(data))
	if err != nil {
		c.T.Fatalf("Roster schreiben: %v", err)
	}
	c.WriteFile(c.RosterPath, text)
	c.SetConfigText(store.RosterKey, text+"\n")
}

func (c *Case) teamRepos() []string {
	repos := []string{filepath.Join(c.FakeHome, ".config", "herdr-app")}
	if resolved, err := filepath.EvalSymlinks(repos[0]); err == nil {
		repos[0] = resolved
	}
	repos[0] = absolute(repos[0])
	for _, path := range c.ownedRepos {
		if !containsString(repos, path) {
			repos = append(repos, path)
		}
	}
	return repos
}

func (c *Case) seedPrompts() {
	c.T.Helper()
	c.SetPrompt("prompts/preamble.md", preamble)
	c.SetPrompt("prompts/orchestrator.md", "Orchestrator-Rolle: formuliere aus und verteile.\n")
	c.SetPrompt("prompts/zap.md", "Zap-Rolle: setze das Ticket um.\n")
	c.SetPrompt("prompts/ada.md", "Ada-Rolle: prüfe das Ticket.\n")
}

// OwnRepo schlägt ein Repo dem Fixture-Team zu; danach ist es routingfähig.
func (c *Case) OwnRepo(repo string, team ...string) string {
	c.T.Helper()
	name := "herdr-app"
	if len(team) > 0 {
		name = team[0]
	}
	path := absolute(realPath(repo))
	if !containsString(c.ownedRepos, path) {
		c.ownedRepos = append(c.ownedRepos, path)
	}
	c.OK("roster", "--json")
	data := DecodeAny(c, c.RosterConfig()).(map[string]any)
	if len(Objs(data, "teams")) == 0 {
		agents := Objs(data, "agents")
		blueprints := make([]any, 0, len(agents))
		members := make([]any, 0, len(agents))
		for _, entry := range agents {
			blueprints = append(blueprints, entry)
			members = append(members, map[string]any{"blueprint": Str(entry, "name")})
		}
		data["blueprints"] = blueprints
		data["teams"] = []any{map[string]any{
			"name":         name,
			"repos":        toAnyStrings(c.teamRepos()),
			"orchestrator": data["orchestrator"],
			"members":      members,
			"reviewer":     data["reviewer"],
			"max_sessions": data["max_sessions"],
		}}
		if _, ok := data["max_sessions_total"]; !ok {
			data["max_sessions_total"] = data["max_sessions"]
		}
	}
	var entry map[string]any
	for _, candidate := range Objs(data, "teams") {
		if Str(candidate, "name") == name {
			entry = candidate
		}
	}
	if entry == nil {
		c.T.Fatalf("Team %s fehlt im Roster", name)
	}
	repos := Strs(entry, "repos")
	for _, candidate := range append([]string{path}, c.teamRepos()...) {
		if !containsString(repos, candidate) {
			repos = append(repos, candidate)
		}
	}
	entry["repos"] = toAnyStrings(repos)
	c.writeRosterData(data)
	return path
}

// DefaultRepo ist `<FakeHome>/.config/herdr-app`, bei Bedarf als Git-Repo.
func (c *Case) DefaultRepo() string {
	c.T.Helper()
	path := filepath.Join(c.FakeHome, ".config", "herdr-app")
	if !Exists(filepath.Join(path, ".git")) {
		c.InitRepo(path)
	}
	return path
}

// New legt ein Ticket im Standard-Repo an und liefert die ID.
func (c *Case) New(sentence string) string {
	return c.NewIn(sentence, "", "")
}

// NewIn legt ein Ticket an; leeres Repo heißt Standard-Repo.
func (c *Case) NewIn(sentence, repo, author string) string {
	c.T.Helper()
	explicit := repo != ""
	if !explicit {
		repo = c.DefaultRepo()
	} else {
		c.OwnRepo(repo)
	}
	args := []string{"new", sentence, "--repo", repo}
	if author != "" {
		args = append(args, "--from", author)
	}
	result := c.OK(args...)
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// ---------------------------------------------------------------- Git

// Git führt echtes git im Repo aus; PATH-Hilfsprogramme bleiben außen vor.
func (c *Case) Git(repo string, args ...string) Result {
	c.T.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	cmd.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			c.T.Fatalf("git %v: %v", args, err)
		}
	}
	return Result{Stdout: stdout.String(), Stderr: stderr.String(), Code: code}
}

// GitOut verlangt Exit 0 und liefert die getrimmte Ausgabe.
func (c *Case) GitOut(repo string, args ...string) string {
	c.T.Helper()
	result := c.Git(repo, args...)
	if result.Code != 0 {
		c.T.Fatalf("git %v: Exit %d\n%s", args, result.Code, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

// MakeRepo legt ein Fixture-Repo unter dem Testordner an.
func (c *Case) MakeRepo(name string) string {
	return c.InitRepo(c.Path(name))
}

// InitRepo kopiert das vorbereitete Template-Repo.
func (c *Case) InitRepo(path string) string {
	c.T.Helper()
	if err := os.MkdirAll(path, 0o777); err != nil {
		c.T.Fatalf("Repo-Ordner %s: %v", path, err)
	}
	if err := copyTree(TemplateRepo, path); err != nil {
		c.T.Fatalf("Template kopieren: %v", err)
	}
	return path
}

// CommitIn committet eine Datei im Worktree.
func (c *Case) CommitIn(worktree, name, text string) {
	c.T.Helper()
	c.WriteFile(filepath.Join(worktree, name), text)
	c.GitOut(worktree, "add", name)
	result := c.Git(worktree, "commit", "-qm", "ändere "+name)
	if result.Code != 0 {
		c.T.Fatalf("commit: %s", result.Stderr)
	}
}

// Liste ist die Vorlage für die geteilte Datei.
const Liste = "zeile 1\nzeile 2\nzeile 3\nzeile 4\nzeile 5\nzeile 6\nzeile 7\nzeile 8\n"

// ReadyTicket legt Repo, verteiltes Ticket und Worktree an.
func (c *Case) ReadyTicket(title string) (repo, tid, worktree string) {
	c.T.Helper()
	repo = c.MakeRepo("repo")
	tid = c.NewIn(title, repo, "")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.OK("edit", tid, "--body",
		"## Ziel\nEtwas tun.\n\n## Abnahmekriterien\n- [ ] es läuft\n\n## Grenzen\nkeine",
		"--from", "mensch")
	started := c.OK("dispatch", tid, "--from", "mensch")
	c.Contains(started.Stdout, "verteilt")
	matches, err := filepath.Glob(filepath.Join(c.FakeHome, ".herdr", "worktrees", "repo", "heddle-"+tid+"-*"))
	if err == nil && len(matches) > 0 {
		worktree = matches[0]
	} else {
		worktree = filepath.Join(c.FakeHome, ".herdr", "worktrees", "repo",
			"heddle-"+tid+"-"+slugify(title))
	}
	if !Exists(worktree) {
		c.T.Fatalf("Worktree %s fehlt", worktree)
	}
	return repo, tid, worktree
}

func slugify(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	var out strings.Builder
	lastDash := false
	for _, char := range text {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			out.WriteRune(char)
			lastDash = false
		case char == 'ä':
			out.WriteString("ae")
			lastDash = false
		case char == 'ö':
			out.WriteString("oe")
			lastDash = false
		case char == 'ü':
			out.WriteString("ue")
			lastDash = false
		case char == 'ß':
			out.WriteString("ss")
			lastDash = false
		default:
			if !lastDash && out.Len() > 0 {
				out.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(out.String(), "-")
}

// ReviewTicket legt ein Ticket in review an: Änderung, grünes Prüfskript,
// verify, Urteil und Handover.
func (c *Case) ReviewTicket(title string) (repo, tid, worktree string) {
	c.T.Helper()
	repo, tid, worktree = c.ReadyTicket(title)
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.OK("handover", tid, "--from", "zap", "Fertig")
	return repo, tid, worktree
}

// SetupOrigin legt ein Bare-Repo als origin an und biegt die GitHub-URL
// darauf um.
func (c *Case) SetupOrigin(repo string, pushMain bool) string {
	c.T.Helper()
	bare := c.Path("origin.git")
	c.GitOut(c.Tmp, "init", "--bare", "-q", "-b", "main", bare)
	c.GitOut(bare, "config", "receive.denyNonFastForwards", "true")
	c.GitOut(repo, "remote", "add", "origin", "https://github.com/test/repo.git")
	c.GitOut(repo, "config", "url."+bare+".insteadOf", "https://github.com/test/repo.git")
	if pushMain {
		c.GitOut(repo, "push", "-q", "origin", "main")
	}
	return bare
}

// PushToOrigin schiebt einen fremden Commit auf origin/main.
func (c *Case) PushToOrigin(bare, name, filename, text string) {
	c.T.Helper()
	clone := c.Path("clone-" + name)
	c.GitOut(c.Tmp, "clone", "-q", bare, clone)
	c.GitOut(clone, "config", "user.email", "test@example.com")
	c.GitOut(clone, "config", "user.name", "Test")
	c.WriteFile(filepath.Join(clone, filename), text)
	c.GitOut(clone, "add", filename)
	c.GitOut(clone, "commit", "-qm", "origin: "+filename)
	c.GitOut(clone, "push", "-q", "origin", "main")
}

// MarkMerged zieht Zustand und Bare-main auf den Branch-Stand nach.
func (c *Case) MarkMerged(bare, branch string) {
	c.T.Helper()
	head := c.GitOut(bare, "rev-parse", "refs/heads/"+branch)
	c.GitOut(bare, "update-ref", "refs/heads/main", head)
	c.WriteFile(c.GhState, "MERGED")
}

// MergeOnOrigin baut einen echten Merge-Commit auf origin/main.
func (c *Case) MergeOnOrigin(bare, branch string) (clone, merge string) {
	c.T.Helper()
	clone = c.Path("clone-merge")
	_ = os.RemoveAll(clone)
	c.GitOut(c.Tmp, "clone", "-q", bare, clone)
	c.GitOut(clone, "config", "user.email", "test@example.com")
	c.GitOut(clone, "config", "user.name", "Test")
	c.GitOut(clone, "merge", "--no-ff", "-m", "Merge PR", "origin/"+branch)
	merge = c.GitOut(clone, "rev-parse", "HEAD")
	c.GitOut(clone, "push", "-q", "origin", "main")
	return clone, merge
}

// BareBranch meldet, ob ein Branch im Bare-Remote existiert.
func (c *Case) BareBranch(bare, name string) bool {
	return c.Git(bare, "rev-parse", "--verify", "refs/heads/"+name).Code == 0
}

// BareHas meldet, ob ein Pfad in einem Bare-Ref liegt (refs/heads/main:datei).
func (c *Case) BareHas(bare, spec string) bool {
	return c.Git(bare, "cat-file", "-e", spec).Code == 0
}

// AcceptSteps liefert die Abnahmeschritte eines Tickets (leer, wenn keine).
func (c *Case) AcceptSteps(tid string) map[string]any {
	steps := Obj(c.Ticket(tid), "accept", "steps")
	if steps == nil {
		return map[string]any{}
	}
	return steps
}

// StepKeys sortiert die Schlüssel einer Schrittmenge.
func StepKeys(steps map[string]any) []string {
	out := make([]string, 0, len(steps))
	for key := range steps {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// PassingVerify legt ein grünes Prüfskript an (standardmäßig committet).
func (c *Case) PassingVerify(worktree string, commit bool) {
	c.T.Helper()
	path := filepath.Join(worktree, ".fabric", "verify.sh")
	c.WriteFile(path, "#!/bin/sh\necho 'prüfung ok'\necho 'zweite zeile'\nexit 0\n")
	if commit {
		c.GitOut(worktree, "add", ".fabric/verify.sh")
		result := c.Git(worktree, "commit", "-qm", "Prüfskript")
		if result.Code != 0 {
			c.T.Fatalf("commit Prüfskript: %s", result.Stderr)
		}
	}
}

// SharedReviewTicket liefert ein Review-Ticket, das `liste.txt` in Zeile 1
// ändert, während main Zeile 8 ohne Konflikt ändern kann.
func (c *Case) SharedReviewTicket() (repo, tid, worktree string) {
	c.T.Helper()
	repo, tid, worktree = c.ReadyTicket("Kurzer Titel")
	c.WriteFile(filepath.Join(repo, "liste.txt"), Liste)
	c.GitOut(repo, "add", "liste.txt")
	c.GitOut(repo, "commit", "-qm", "liste anlegen")
	merged := c.Git(worktree, "merge", "-q", "--no-edit", "main")
	if merged.Code != 0 {
		c.T.Fatalf("merge main: %s", merged.Stderr)
	}
	c.CommitIn(worktree, "liste.txt", strings.Replace(Liste, "zeile 1\n", "zeile eins\n", 1))
	c.CommitIn(worktree, "aenderung.txt", "wert\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	c.OK("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
	c.OK("handover", tid, "--from", "zap", "Fertig")
	return repo, tid, worktree
}

// MainChangesSharedFile ändert Zeile 8 derselben Datei auf main.
func (c *Case) MainChangesSharedFile(repo string) {
	c.T.Helper()
	c.WriteFile(filepath.Join(repo, "liste.txt"), strings.Replace(Liste, "zeile 8\n", "zeile acht\n", 1))
	c.GitOut(repo, "add", "liste.txt")
	c.GitOut(repo, "commit", "-qm", "main läuft weiter")
}

// ------------------------------------------------------------------ Stubs

// SetLive schreibt `hc ls`-Zeilen aus Name→Adresse.
func (c *Case) SetLive(mapping map[string]string) { c.setLiveMaps(mapping) }

func (c *Case) setLiveMaps(mapping map[string]string) {
	names := make([]string, 0, len(mapping))
	for name := range mapping {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]any, 0, len(names))
	for _, name := range names {
		rows = append(rows, map[string]any{
			"address": mapping[name], "name": name, "state": "live",
		})
	}
	c.setJSON(c.LSJSON, map[string]any{"terminals": rows})
}

// SetTerminals schreibt rohe `hc ls`-Zeilen.
func (c *Case) SetTerminals(rows []map[string]any) {
	list := make([]any, 0, len(rows))
	for _, row := range rows {
		list = append(list, row)
	}
	c.setJSON(c.LSJSON, map[string]any{"terminals": list})
}

// SetGets schreibt Antworten für `hc get <name> --json`.
func (c *Case) SetGets(rows map[string]any) { c.setJSON(c.GetJSON, rows) }

// SetReads schreibt Antworten für `hc read <name> --json`.
func (c *Case) SetReads(rows map[string]string) {
	value := map[string]any{}
	for key, text := range rows {
		value[key] = text
	}
	c.setJSON(c.ReadJSON, value)
}

func (c *Case) setJSON(path string, value any) {
	c.T.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		c.T.Fatalf("JSON %s: %v", path, err)
	}
	c.WriteFile(path, string(text))
}

// HCCalls liest die protokollierten hc-Aufrufe, optional einer Kommandoart.
func (c *Case) HCCalls(command string) [][]string {
	return readCalls(c, c.HCLog, func(args []string) bool {
		return command == "" || (len(args) > 0 && args[0] == command)
	})
}

// ClearLog leert das hc-Protokoll.
func (c *Case) ClearLog() { c.WriteFile(c.HCLog, "") }

// SetSpaces schreibt die herdr-App-Spaces.
func (c *Case) SetSpaces(rows []map[string]any) {
	list := make([]any, 0, len(rows))
	for _, row := range rows {
		list = append(list, row)
	}
	c.setJSON(c.HerdrLS, map[string]any{"spaces": list})
}

// HerdrCalls liest die protokollierten herdr-app-Aufrufe.
func (c *Case) HerdrCalls(command string) [][]string {
	return readCalls(c, c.HerdrLog, func(args []string) bool {
		return command == "" || (len(args) > 0 && args[0] == command)
	})
}

// ClearHerdrLog leert das herdr-app-Protokoll.
func (c *Case) ClearHerdrLog() { c.WriteFile(c.HerdrLog, "") }

// SetupGh installiert den gh-Stub und legt Log und Zustandsdatei an.
func (c *Case) SetupGh() {
	c.InstallStub("gh")
	c.GhLog = c.Path("gh.log")
	c.GhState = c.Path("gh.state")
	c.WriteFile(c.GhLog, "")
	c.WriteFile(c.GhState, "")
	c.SetEnv("GH_LOG", c.GhLog)
	c.SetEnv("GH_STATE", c.GhState)
}

// GhEnv liefert die gh-Umgebung samt Bare-Remote und Branch.
func (c *Case) GhEnv(bare, head string, extra map[string]string) map[string]string {
	env := map[string]string{
		"GH_LOG":   c.GhLog,
		"GH_STATE": c.GhState,
		"GH_BARE":  bare,
		"GH_HEAD":  head,
	}
	for key, value := range extra {
		env[key] = value
	}
	return env
}

// GhCalls liest die gh-Protokollzeilen.
func (c *Case) GhCalls() [][]string {
	c.T.Helper()
	return readCalls(c, c.GhLog, func([]string) bool { return true })
}

// GhActions liefert nur `pr create`/`pr merge`.
func (c *Case) GhActions() [][]string {
	out := [][]string{}
	for _, call := range c.GhCalls() {
		if len(call) >= 2 && call[0] == "pr" && (call[1] == "create" || call[1] == "merge") {
			out = append(out, call)
		}
	}
	return out
}

func readCalls(c *Case, path string, keep func([]string) bool) [][]string {
	c.T.Helper()
	text := c.ReadFile(path)
	out := [][]string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			c.T.Fatalf("Protokoll %s: %v (%s)", path, err, line)
		}
		if keep(args) {
			out = append(out, args)
		}
	}
	return out
}

// ------------------------------------------------------------ Kleinkram

func toAnyStrings(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func absolute(path string) string {
	if resolved, err := filepath.Abs(path); err == nil {
		return resolved
	}
	return path
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// toPyJSON macht native Go-Werte für den jsonv-Encoder tauglich. Zahlen aus
// gelesenem JSON sind json.Number und bleiben exakt.
func toPyJSON(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		object := jsonv.New()
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			object.Set(key, toPyJSON(typed[key]))
		}
		return object
	case []any:
		out := make(jsonv.Array, 0, len(typed))
		for _, item := range typed {
			out = append(out, toPyJSON(item))
		}
		return out
	case []map[string]any:
		out := make(jsonv.Array, 0, len(typed))
		for _, item := range typed {
			out = append(out, toPyJSON(item))
		}
		return out
	case []string:
		out := make(jsonv.Array, 0, len(typed))
		for _, item := range typed {
			out = append(out, item)
		}
		return out
	case json.Number:
		return jsonv.RawNumber(typed.String())
	case float64, float32, int, int64, int32, bool, string, nil:
		return value
	default:
		return fmt.Sprintf("%v", value)
	}
}

func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(target, data, 0o755); err != nil {
		return err
	}
	return nil
}

func copyTree(source, target string) error {
	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if info.IsDir() {
			return os.MkdirAll(destination, info.Mode().Perm()|0o200)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, info.Mode().Perm())
	})
}

func removeTree(path string) {
	// Windows: schreibgeschützte Git-Objekte erst freigeben.
	_ = filepath.Walk(path, func(item string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			_ = os.Chmod(item, info.Mode().Perm()|0o200)
		}
		return nil
	})
	_ = os.RemoveAll(path)
}

// ExecSQL führt eine Änderung direkt in der Ablage aus, etwa um in Tests
// eine Manipulation des Ledgers nachzustellen.
func (c *Case) ExecSQL(query string, args ...any) {
	c.T.Helper()
	db := c.openDB()
	defer db.Close()
	if _, err := db.SQL.Exec(query, args...); err != nil {
		c.T.Fatalf("SQL: %v", err)
	}
}
