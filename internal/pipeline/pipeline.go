// Package pipeline führt Prüf-Pipelines aus: Schritte aus
// `.fabric/pipeline.json` (oder `verify.sh`), ein Lauf je Ticket/Repo/Worktree,
// systemweite Slots unter `<HEDDLE_HOME>/verify-slots`.
package pipeline

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/envconfig"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

// Vorgaben und Grenzen der Pipeline.
const (
	DefaultTimeout = 1200.0
	StepsFile      = ".fabric/pipeline.json"
	VerifyScript   = ".fabric/verify.sh"
	AbortExit      = 3
	AbortPrefix    = "Abbruch: "
	TailLines      = 20
	StallDefault   = 600.0
	StallExit      = 125
	StallMark      = "Stillstand: "
	KillGrace      = 5.0
	Poll           = 0.1
)

// Triggers sind die erlaubten Auslöser eines Laufs.
var Triggers = []string{"verify", "main", "repo-test", "autopilot"}

// OpenStates sind die noch offenen Laufzustände.
var OpenStates = []string{"queued", "running"}

// Step ist ein Eintrag aus der Pipeline-Datei.
type Step struct {
	Name string
	Run  string
}

// ExecutedStep ist ein ausgeführter Schritt im Ergebnis von Run.
type ExecutedStep struct {
	Position   int64
	Name       string
	Command    string
	State      string
	DurationMS *int64
	ExitCode   *int64
	Stdout     string
	Stderr     string
}

// Result ist das Ergebnis eines Laufs samt Zustand, Ausgabe und Schritten.
type Result struct {
	State  string
	Head   string
	Tail   string
	Code   int64
	Reason string
	RunID  int64
	Stdout string
	Stderr string
	Steps  []ExecutedStep
}

// RunOptions steuert einen Lauf.
type RunOptions struct {
	Trigger   string
	Ticket    *string
	Repo      string
	Branch    string
	Head      string
	Timeout   *float64
	TailLines int
	OnStart   func(runID int64)
	// Stderr nimmt Warteschlangenmeldungen auf; nil bedeutet os.Stderr.
	Stderr interface{ Write([]byte) (int, error) }
}

func (o *RunOptions) stderr() interface{ Write([]byte) (int, error) } {
	if o.Stderr != nil {
		return o.Stderr
	}
	return os.Stderr
}

func (o *RunOptions) tailLines() int {
	if o.TailLines == 0 {
		return TailLines
	}
	return o.TailLines
}

func (o *RunOptions) stepTimeout() float64 {
	if o.Timeout == nil {
		return DefaultTimeout
	}
	return *o.Timeout
}

func triggerAllowed(trigger string) bool {
	for _, allowed := range Triggers {
		if trigger == allowed {
			return true
		}
	}
	return false
}

func isOpen(state string) bool {
	for _, open := range OpenStates {
		if state == open {
			return true
		}
	}
	return false
}

func stepsPath(worktree string) string  { return filepath.Join(worktree, StepsFile) }
func scriptPath(worktree string) string { return filepath.Join(worktree, VerifyScript) }

// stallSeconds liefert die Stillstandsfrist aus HEDDLE_VERIFY_STALL, sonst die
// Vorgabe.
func stallSeconds() float64 {
	raw := strings.TrimSpace(envconfig.Get("HEDDLE_VERIFY_STALL"))
	if raw == "" {
		return StallDefault
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(value >= 0) {
		return StallDefault
	}
	return value
}

// floatText formatiert eine Zahl ohne unnötige Nachkommastellen.
func floatText(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// LoadSteps liefert die Schritte aus `.fabric/pipeline.json` oder den einen
// `verify.sh`-Schritt; fehlt beides, gibt es einen Benutzerfehler.
func LoadSteps(worktree string) ([]Step, error) {
	path := stepsPath(worktree)
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return loadEntries(path)
	}
	script := scriptPath(worktree)
	if info, err := os.Stat(script); err == nil && !info.IsDir() {
		return []Step{{Name: "verify.sh", Run: "sh " + VerifyScript}}, nil
	}
	return nil, store.UserError{Msg: fmt.Sprintf(
		"Keine Pipeline: %s fehlt und %s fehlt. Der Agent legt eine von beiden an und committet sie.",
		path, script)}
}

// loadEntries liest und prüft die Schrittliste einer Pipelinedatei.
func loadEntries(path string) ([]Step, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, store.UserError{Msg: fmt.Sprintf("%s ist nicht lesbar: %s", path, err.Error())}
	}
	value, err := jsonv.Decode(data)
	if err != nil {
		return nil, store.UserError{Msg: fmt.Sprintf("%s ist kein gültiges JSON: %s", path, err.Error())}
	}
	if !value.IsObject() {
		return nil, store.UserError{Msg: fmt.Sprintf(
			"%s: erwartet wird ein Objekt mit dem Feld 'steps'", path)}
	}
	rawSteps := value.Obj.GetOr("steps")
	if !rawSteps.IsList() {
		return nil, store.UserError{Msg: fmt.Sprintf(
			"%s: erwartet wird ein Objekt mit dem Feld 'steps'", path)}
	}
	steps := make([]Step, 0, len(rawSteps.Items))
	for _, raw := range rawSteps.Items {
		var name, command string
		if raw.IsObject() {
			if value := raw.Obj.GetOr("name"); value.Kind == jsonv.StringKind {
				name = value.Text
			}
			if value := raw.Obj.GetOr("run"); value.Kind == jsonv.StringKind {
				command = value.Text
			}
		}
		if strings.TrimSpace(name) == "" {
			return nil, store.UserError{Msg: fmt.Sprintf(
				"%s: jeder Schritt braucht einen nicht-leeren 'name'", path)}
		}
		if strings.TrimSpace(command) == "" {
			return nil, store.UserError{Msg: fmt.Sprintf(
				"%s: Schritt %s braucht einen nicht-leeren 'run'", path, jsonv.Quote(name))}
		}
		steps = append(steps, Step{Name: name, Run: command})
	}
	return steps, nil
}

func stepBase(runID, position int64) string {
	return filepath.Join(runDir(), fmt.Sprintf("run-%d-%d", runID, position))
}

func groupPath(runID int64) string {
	return filepath.Join(runDir(), fmt.Sprintf("run-%d.pgid", runID))
}

// testJobs verteilt die CPUs auf die Slots, mit mindestens zwei Jobs.
func testJobs(slots int) int {
	if slots < 1 {
		slots = 1
	}
	jobs := numCPU() / slots
	if jobs < 2 {
		jobs = 2
	}
	return jobs
}

func stepEnv(slots int) []string {
	env := os.Environ()
	for _, item := range env {
		name, value, _ := strings.Cut(item, "=")
		if name == "HEDDLE_TEST_JOBS" && strings.TrimSpace(value) != "" {
			return env
		}
	}
	return append(env, "HEDDLE_TEST_JOBS="+strconv.Itoa(testJobs(slots)))
}

// execute startet den Schritt als eigenen Prozess, schreibt die Ausgabe in
// Dateien und beendet bei Zeitlimit oder Stillstand die ganze Gruppe.
func execute(command, cwd string, timeout float64, runID, position *int64,
	stall *float64, env []string, stderrSink interface{ Write([]byte) (int, error) }) (int64, string, string, error) {
	stallValue := stallSeconds()
	if stall != nil {
		stallValue = *stall
	}
	var base string
	if runID != nil && position != nil {
		base = stepBase(*runID, *position)
	} else {
		base = filepath.Join(runDir(), fmt.Sprintf("step-%d-%d", os.Getpid(), time.Now().UnixNano()))
	}
	outPath, errPath := base+".out", base+".err"
	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return 0, "", "", err
	}
	errFile, err := os.OpenFile(errPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		outFile.Close()
		return 0, "", "", err
	}
	cmd := proc.Shell(command)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = outFile
	cmd.Stderr = errFile
	proc.Detach(cmd)
	startErr := cmd.Start()
	outFile.Close()
	errFile.Close()
	if startErr != nil {
		removeFiles(outPath, errPath)
		return 0, "", "", store.UserError{Msg: "sh ist nicht vorhanden"}
	}
	pid := cmd.Process.Pid
	if runID != nil {
		_ = atomicWrite(groupPath(*runID), fmt.Sprintf("%d\n", pid))
	}
	began := time.Now()
	last := began
	seen := int64(-1)
	outcome := ""
	exited := false
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for {
		select {
		case <-ended:
			exited = true
		default:
		}
		if exited {
			break
		}
		now := time.Now()
		current := fileSize(outPath) + fileSize(errPath)
		if current != seen {
			seen = current
			last = now
		}
		if timeout >= 0 && now.Sub(began).Seconds() >= timeout {
			outcome = "timeout"
		} else if stallValue > 0 && now.Sub(last).Seconds() >= stallValue {
			outcome = "stall"
		}
		if outcome != "" {
			break
		}
		select {
		case <-ended:
			exited = true
		case <-time.After(time.Duration(Poll * float64(time.Second))):
		}
	}
	killGroup(pid)
	if !exited {
		waitGrace(ended)
	}
	out := readText(outPath)
	errText := readText(errPath)
	removeFiles(outPath, errPath)
	if runID != nil {
		removeFiles(groupPath(*runID))
	}
	code := returnCode(cmd)
	if outcome == "timeout" {
		return 124, out, errText + fmt.Sprintf("\nTimeout nach %s s", floatText(timeout)), nil
	}
	if outcome == "stall" {
		return StallExit, out, errText + fmt.Sprintf("\n%s%s s ohne Ausgabe", StallMark, strconv.FormatFloat(stallValue, 'g', -1, 64)), nil
	}
	return code, out, errText, nil
}

func returnCode(cmd *exec.Cmd) int64 {
	if cmd.ProcessState == nil {
		return 0
	}
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return -int64(status.Signal())
	}
	return int64(cmd.ProcessState.ExitCode())
}

func waitGrace(ended <-chan error) {
	select {
	case <-ended:
	case <-time.After(time.Duration(KillGrace * float64(time.Second))):
	}
}

// killGroup beendet die Prozessgruppe mit SIGTERM, nach der Frist mit
// SIGKILL; der eigene Kindprozess wird dabei eingesammelt. Unter Windows
// beendet taskkill /T den ganzen Baum sofort.
func killGroup(pgid int) {
	proc.GroupTerm(pgid)
	deadline := time.Now().Add(time.Duration(KillGrace * float64(time.Second)))
	for time.Now().Before(deadline) {
		if !proc.GroupAlive(pgid) {
			return
		}
		time.Sleep(time.Duration(Poll * float64(time.Second)))
	}
	proc.GroupKill(pgid)
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func readText(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func removeFiles(paths ...string) {
	for _, path := range paths {
		_ = os.Remove(path)
	}
}

func atomicWrite(path, text string) error {
	folder := filepath.Dir(path)
	if folder == "" {
		folder = "."
	}
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(folder, ".heddle-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// tail liefert die letzten limit Zeilen des Textes.
func tail(parts []string, limit int) string {
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return ""
	}
	lines := splitLines(text)
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return strings.Join(lines, "\n")
}

// splitLines zerlegt Text an den hier vorkommenden Zeilenenden.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// abortReason formuliert den Abbruchgrund aus Exit-Code, Ausgabe und
// Zeitlimit.
func abortReason(name string, code int64, out, errText string, timeout float64) string {
	if code < 0 {
		return fmt.Sprintf("%sSignal %d im Schritt %s", AbortPrefix, -code, name)
	}
	if code == 124 && strings.Contains(errText, fmt.Sprintf("Timeout nach %s s", floatText(timeout))) {
		return fmt.Sprintf("%sZeitlimit nach %s s im Schritt %s", AbortPrefix, floatText(timeout), name)
	}
	if code == StallExit {
		for _, line := range splitLines(errText) {
			if strings.HasPrefix(line, StallMark) {
				detail := strings.TrimSpace(strings.TrimPrefix(line, StallMark))
				return fmt.Sprintf("%sstillstehender Lauf (%s) im Schritt %s", AbortPrefix, detail, name)
			}
		}
	}
	if code == AbortExit {
		for _, line := range append(splitLines(out), splitLines(errText)...) {
			if strings.HasPrefix(line, AbortPrefix) {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

// closeRun schließt einen Lauf als fehlgeschlagen: laufende Schritte werden
// fail, ausstehende skipped, die Dauer wird verbucht.
func closeRun(db *store.DB, run store.Run, reason string) error {
	steps, err := db.PipelineSteps(run.ID)
	if err != nil {
		return err
	}
	for _, step := range steps {
		wanted := ""
		switch step.State.String {
		case "running":
			wanted = "fail"
		case "pending":
			wanted = "skipped"
		}
		if wanted == "" {
			continue
		}
		if _, err := db.PipelineStepTransition(run.ID, step.Position, step.State.String, wanted); err != nil {
			return err
		}
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	started := now
	if run.StartedAt.Valid {
		started = run.StartedAt.Int64
	}
	duration := now - started
	if duration < 0 {
		duration = 0
	}
	_, err = db.PipelineRunFinishIfOpen(run.ID, "fail", duration, reason)
	return err
}

// lastActivity liefert den jüngsten Änderungszeitpunkt von stdout oder stderr
// eines Schritts.
func lastActivity(runID, position int64) (float64, bool) {
	base := stepBase(runID, position)
	found := false
	var newest float64
	for _, path := range []string{base + ".out", base + ".err"} {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		at := float64(info.ModTime().UnixNano()) / 1e9
		if !found || at > newest {
			newest = at
			found = true
		}
	}
	return newest, found
}

// stalled meldet, ob der laufende Schritt länger als die Frist ohne Ausgabe
// bleibt.
func stalled(db *store.DB, run store.Run, stall, now float64) bool {
	if stall == 0 || run.State != "running" {
		return false
	}
	steps, err := db.PipelineSteps(run.ID)
	if err != nil {
		return false
	}
	var running *store.Step
	for index := range steps {
		if steps[index].State.String == "running" {
			running = &steps[index]
			break
		}
	}
	if running == nil {
		return false
	}
	last, ok := lastActivity(run.ID, running.Position)
	if !ok {
		return false
	}
	return now-last > stall+2*KillGrace+60
}

// readPID liest die PID aus der Besitzdatei. Die Besitzdatei ist auf Windows ab
// Byte 64 gesperrt (siehe filelock); ein voller Lesevorgang scheitert dort mit
// ERROR_LOCK_VIOLATION, weil Go Dateien mindestens 512 Byte weit liest. Deshalb
// nur den PID-Bereich davor lesen.
func readPID(path string) (int, bool) {
	file, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer file.Close()
	data := make([]byte, 64)
	n, err := file.Read(data)
	if n == 0 || (err != nil && err != io.EOF) {
		return 0, false
	}
	text := strings.TrimSpace(string(data[:n]))
	if text == "" {
		return 0, false
	}
	for _, runeValue := range text {
		if runeValue < '0' || runeValue > '9' {
			return 0, false
		}
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0, false
	}
	return value, true
}

// ReapAbandoned schließt verwaiste Läufe und räumt stillstehende Läufe ab.
func ReapAbandoned(db *store.DB, stall *float64, now *float64, stderrSink interface{ Write([]byte) (int, error) }) {
	stallValue := stallSeconds()
	if stall != nil {
		stallValue = *stall
	}
	nowValue := float64(time.Now().UnixNano()) / 1e9
	if now != nil {
		nowValue = *now
	}
	if stderrSink == nil {
		stderrSink = os.Stderr
	}
	runs, err := db.PipelineRunList(nil)
	if err != nil {
		return
	}
	for _, run := range runs {
		if !isOpen(run.State) {
			continue
		}
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					fmt.Fprintf(stderrSink, "Pipeline %d: Aufräumen eines verwaisten Laufs fehlgeschlagen: %v\n", run.ID, recovered)
				}
			}()
			abandoned, err := Abandoned(run.ID)
			if err == nil && abandoned {
				if err := closeRun(db, run, AbortPrefix+"verwaister Lauf (Besitzer ohne Endstatus beendet)"); err != nil {
					fmt.Fprintf(stderrSink, "Pipeline %d: Aufräumen eines verwaisten Laufs fehlgeschlagen: %v\n", run.ID, err)
				}
				return
			}
			if err != nil {
				fmt.Fprintf(stderrSink, "Pipeline %d: Aufräumen eines verwaisten Laufs fehlgeschlagen: %v\n", run.ID, err)
				return
			}
			if !stalled(db, run, stallValue, nowValue) {
				return
			}
			if group, ok := readPID(groupPath(run.ID)); ok {
				killGroup(group)
			}
			if owner, ok := readPID(runPath(run.ID)); ok && owner != os.Getpid() {
				proc.Terminate(owner)
			}
			reason := fmt.Sprintf("%sstillstehender Lauf (über %s s ohne Ausgabe, Besitzer reagierte nicht)",
				AbortPrefix, strconv.FormatFloat(stallValue, 'g', -1, 64))
			if err := closeRun(db, run, reason); err != nil {
				fmt.Fprintf(stderrSink, "Pipeline %d: Aufräumen eines verwaisten Laufs fehlgeschlagen: %v\n", run.ID, err)
			}
		}()
	}
}

// Run führt alle Schritte aus und speichert den Lauf.
func Run(db *store.DB, worktree string, opts RunOptions) (Result, error) {
	trigger := opts.Trigger
	if trigger == "" {
		trigger = "verify"
	}
	if !triggerAllowed(trigger) {
		return Result{}, store.UserError{Msg: fmt.Sprintf(
			"Unbekannter Auslöser %s; erlaubt: %s", jsonv.Quote(trigger), strings.Join(Triggers, ", "))}
	}
	steps, err := LoadSteps(worktree)
	if err != nil {
		return Result{}, err
	}
	stepTimeout := opts.stepTimeout()
	repo := opts.Repo
	if repo == "" {
		repo = worktree
	}
	branch := opts.Branch
	if branch == "" {
		branch = reports.Branch(worktree)
	}
	headBefore := opts.Head
	if headBefore == "" {
		headBefore = reports.Head(worktree)
	}

	ReapAbandoned(db, nil, nil, opts.Stderr)

	start, err := clock.NowMS()
	if err != nil {
		return Result{}, err
	}
	var executed []ExecutedStep
	var outParts, errParts, combined []string
	var firstCode *int64
	failed := false
	reason := ""
	var slot *Slot
	var owner *RunLock
	var runID int64

	cleanup := func(original error) error {
		if runID == 0 {
			return original
		}
		if reason == "" {
			reason = fmt.Sprintf("%sunterbrochen (%s)", AbortPrefix, errorTypeName(original))
		}
		var cleanupErr error
		attempt := func(action func() error) {
			if err := action(); err != nil {
				cleanupErr = err
				fmt.Fprintf(opts.stderr(), "Pipeline %d: Aufräumen fehlgeschlagen: %v\n", runID, err)
			}
		}
		attempt(func() error {
			stepRows, err := db.PipelineSteps(runID)
			if err != nil {
				return err
			}
			for _, step := range stepRows {
				wanted := ""
				switch step.State.String {
				case "running":
					wanted = "fail"
				case "pending":
					wanted = "skipped"
				}
				if wanted == "" {
					continue
				}
				position := step.Position
				attempt(func() error {
					_, err := db.PipelineStepUpdate(runID, position, store.StepFields{State: &wanted})
					return err
				})
			}
			return nil
		})
		now, nowErr := clock.NowMS()
		if nowErr != nil {
			now = start
		}
		attempt(func() error {
			return db.PipelineRunFinish(runID, "fail", now-start, reason)
		})
		if cleanupErr != nil {
			_ = cleanupErr
		}
		return original
	}

	defer func() {
		if owner != nil {
			owner.Release()
		}
		if slot != nil {
			slot.Release()
		}
	}()

	runID, err = db.PipelineRunNew(store.RunNew{
		Trigger:  trigger,
		Ticket:   opts.Ticket,
		Repo:     repo,
		Worktree: worktree,
		Branch:   branch,
		Head:     headBefore,
		State:    "queued",
	})
	if err != nil {
		return Result{}, err
	}
	owner, err = claimRun(runID)
	if err != nil {
		return Result{}, cleanup(err)
	}
	if opts.OnStart != nil {
		opts.OnStart(runID)
	}
	for position, step := range steps {
		if err := db.PipelineStepAdd(runID, int64(position), step.Name, step.Run, "pending"); err != nil {
			return Result{}, cleanup(err)
		}
	}
	capacity := Limit(db)
	slot, err = Acquire(capacity, func() {
		fmt.Fprintf(opts.stderr(), "Lauf #%d: in der Warteschlange (max. %d gleichzeitig)\n", runID, capacity)
	}, nil, func() {
		ReapAbandoned(db, nil, nil, opts.Stderr)
	}, 30.0)
	if err != nil {
		return Result{}, cleanup(err)
	}
	if err := db.PipelineRunStart(runID); err != nil {
		return Result{}, cleanup(err)
	}
	env := stepEnv(capacity)
	for position, step := range steps {
		name := step.Name
		command := step.Run
		if failed {
			if _, err := db.PipelineStepUpdate(runID, int64(position), store.StepFields{State: new("skipped")}); err != nil {
				return Result{}, cleanup(err)
			}
			executed = append(executed, ExecutedStep{
				Position: int64(position), Name: name, Command: command, State: "skipped",
				Stdout: "", Stderr: "",
			})
			continue
		}
		if _, err := db.PipelineStepUpdate(runID, int64(position), store.StepFields{State: new("running")}); err != nil {
			return Result{}, cleanup(err)
		}
		stepStart, err := clock.NowMS()
		if err != nil {
			return Result{}, cleanup(err)
		}
		runIDCopy, positionCopy := runID, int64(position)
		code, out, errText, execErr := execute(command, worktree, stepTimeout, &runIDCopy, &positionCopy, nil, env, opts.stderr())
		if execErr != nil {
			return Result{}, cleanup(execErr)
		}
		now, err := clock.NowMS()
		if err != nil {
			return Result{}, cleanup(err)
		}
		duration := now - stepStart
		state := "pass"
		if code != 0 {
			state = "fail"
		}
		if _, err := db.PipelineStepUpdate(runID, int64(position), store.StepFields{
			State: &state, DurationMS: &duration, ExitCode: &code, Stdout: &out, Stderr: &errText,
		}); err != nil {
			return Result{}, cleanup(err)
		}
		outParts = append(outParts, out)
		errParts = append(errParts, errText)
		combined = append(combined, out)
		combined = append(combined, errText)
		exitCode := code
		durationCopy := duration
		executed = append(executed, ExecutedStep{
			Position: int64(position), Name: name, Command: command, State: state,
			DurationMS: &durationCopy, ExitCode: &exitCode, Stdout: out, Stderr: errText,
		})
		if code != 0 {
			failed = true
			firstCode = &exitCode
			reason = abortReason(name, code, out, errText, stepTimeout)
		}
	}
	now, err := clock.NowMS()
	if err != nil {
		return Result{}, cleanup(err)
	}
	finalState := "pass"
	if failed {
		finalState = "fail"
	}
	if err := db.PipelineRunFinish(runID, finalState, now-start, reason); err != nil {
		return Result{}, cleanup(err)
	}

	code := int64(0)
	if failed && firstCode != nil {
		code = *firstCode
	}
	return Result{
		State: finalState, Head: headBefore,
		Tail: tail(combined, opts.tailLines()),
		Code: code, Reason: reason, RunID: runID,
		Stdout: strings.Join(outParts, ""), Stderr: strings.Join(errParts, ""),
		Steps: executed,
	}, nil
}

// errorTypeName liefert den Fehlertypnamen für einen Abbruchgrund.
func errorTypeName(err error) string {
	var user store.UserError
	if errors.As(err, &user) {
		return "FabError"
	}
	var lock *store.LockError
	if errors.As(err, &lock) {
		return "FabError"
	}
	return fmt.Sprintf("%T", err)
}

// Rerun startet den Lauf im gespeicherten Worktree erneut.
func Rerun(db *store.DB, runID int64, timeout *float64, stderrSink interface{ Write([]byte) (int, error) }) (Result, error) {
	row, ok, err := db.PipelineRunLoad(runID)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, store.UserError{Msg: fmt.Sprintf("Pipeline-Lauf %d existiert nicht", runID)}
	}
	worktree := ""
	if row.Worktree.Valid {
		worktree = row.Worktree.String
	} else if row.Repo.Valid {
		worktree = row.Repo.String
	}
	if worktree == "" || !isDir(worktree) {
		shown := worktree
		if shown == "" {
			shown = "kein Pfad"
		}
		return Result{}, store.UserError{Msg: fmt.Sprintf("Lauf %d: Worktree fehlt (%s)", runID, shown)}
	}
	return Run(db, worktree, RunOptions{
		Trigger: row.Trigger,
		Ticket:  nullableString(row.Ticket),
		Repo:    nullText(row.Repo),
		Branch:  nullText(row.Branch),
		Timeout: timeout,
		Stderr:  stderrSink,
	})
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return new(value.String)
}

func nullText(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

// OpenRun liefert den offenen Lauf eines Tickets für denselben HEAD.
func OpenRun(db *store.DB, ticket, head string) (store.Run, bool, error) {
	rows, err := db.PipelineRunList(&ticket)
	if err != nil {
		return store.Run{}, false, err
	}
	for index := len(rows) - 1; index >= 0; index-- {
		row := rows[index]
		if !isOpen(row.State) {
			continue
		}
		rowHead := ""
		if row.Head.Valid {
			rowHead = row.Head.String
		}
		if rowHead == head {
			return row, true, nil
		}
	}
	return store.Run{}, false, nil
}

// ResultOf baut das Ergebnis eines gespeicherten Laufs aus seinen Schritten.
func ResultOf(db *store.DB, runID int64) (Result, error) {
	row, ok, err := db.PipelineRunLoad(runID)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, store.UserError{Msg: fmt.Sprintf("Pipeline-Lauf %d existiert nicht", runID)}
	}
	steps, err := db.PipelineSteps(runID)
	if err != nil {
		return Result{}, err
	}
	var outParts, errParts, combined []string
	for _, step := range steps {
		out := nullOrEmpty(step.Stdout)
		errText := nullOrEmpty(step.Stderr)
		outParts = append(outParts, out)
		errParts = append(errParts, errText)
		combined = append(combined, out)
		combined = append(combined, errText)
	}
	code := int64(0)
	for _, step := range steps {
		if step.State.String == "fail" {
			if step.ExitCode.Valid {
				code = step.ExitCode.Int64
			} else {
				code = 1
			}
			break
		}
	}
	if row.State != "fail" {
		code = 0
	}
	head := ""
	if row.Head.Valid {
		head = row.Head.String
	}
	executed := make([]ExecutedStep, 0, len(steps))
	for _, step := range steps {
		executed = append(executed, ExecutedStep{
			Position: step.Position, Name: nullOrEmpty(step.Name),
			Command: nullOrEmpty(step.Command), State: nullOrEmpty(step.State),
			DurationMS: nullableInt(step.DurationMS), ExitCode: nullableInt(step.ExitCode),
			Stdout: nullOrEmpty(step.Stdout), Stderr: nullOrEmpty(step.Stderr),
		})
	}
	return Result{
		State: row.State, Head: head, Tail: tail(combined, TailLines),
		Code: code, Reason: row.Reason, RunID: runID,
		Stdout: strings.Join(outParts, ""), Stderr: strings.Join(errParts, ""),
		Steps: executed,
	}, nil
}

// WaitRun wartet, bis der Lauf geschlossen ist, und liefert sein Ergebnis.
func WaitRun(db *store.DB, runID int64, onQueue func(store.Run), stderrSink interface{ Write([]byte) (int, error) }) (Result, error) {
	announced := false
	for {
		row, ok, err := db.PipelineRunLoad(runID)
		if err != nil {
			return Result{}, err
		}
		if !ok {
			return Result{}, store.UserError{Msg: fmt.Sprintf("Pipeline-Lauf %d existiert nicht", runID)}
		}
		if !isOpen(row.State) {
			return ResultOf(db, runID)
		}
		if row.State == "queued" && onQueue != nil && !announced {
			announced = true
			onQueue(row)
		}
		abandoned, err := Abandoned(runID)
		if err == nil && abandoned {
			ReapAbandoned(db, nil, nil, stderrSink)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func nullOrEmpty(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func nullableInt(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return new(value.Int64)
}

// isDir meldet, ob der Pfad ein Verzeichnis ist.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

var cpuOnce sync.Once
var cpuCount int

func numCPU() int {
	cpuOnce.Do(func() {
		cpuCount = runtime.NumCPU()
	})
	return cpuCount
}
