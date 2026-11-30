// `verify` und der innere `_verify-worker`: einen Prüflauf in einem gelösten
// Kind starten, auf ihn warten und Checks genau einmal je Lauf schreiben.
package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("verify", cmdVerify)
	register("_verify-worker", cmdVerifyWorker)
}

// verifyWorker ist ein gelöster Prüflauf: Kindprozess, Logdatei, Lauf-Id.
type verifyWorker struct {
	command *exec.Cmd
	done    chan error
	logPath string
	runID   int64
}

// ticketShell sind die Felder, die verify/verdict/handover vom Ticket lesen.
type ticketShell struct {
	ticket   *jsonv.Object
	id       string
	worktree string
	repo     string
	assignee string
}

func loadShell(db *store.DB, rawID string) (*ticketShell, error) {
	ticket, err := lifecycle.LoadTicket(db, rawID)
	if err != nil {
		return nil, asUserError(err)
	}
	id, err := lifecycle.TicketText(ticket, "id")
	if err != nil {
		return nil, err
	}
	shell := &ticketShell{ticket: ticket, id: id}
	shell.worktree = textField(ticket, "worktree")
	shell.repo = textField(ticket, "repo")
	shell.assignee = textField(ticket, "assignee")
	return shell, nil
}

// textField liest ein Textfeld eines Tickets; fehlt es, kommt "".
func textField(ticket *jsonv.Object, key string) string {
	value, _ := ticket.Get(key)
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

// short kürzt einen Hash für die Ausgabe; leer wird zum Gedankenstrich.
func short(value string) string {
	if value == "" {
		return "—"
	}
	runes := []rune(value)
	if len(runes) > 7 {
		return string(runes[:7])
	}
	return value
}

// cmdVerify startet die Prüfung eines Tickets und wartet auf das Ergebnis.
func cmdVerify(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	shell, err := loadShell(db, p.rest[0])
	if err != nil {
		return err
	}
	if shell.worktree == "" || !dirExists(shell.worktree) {
		shown := shell.worktree
		if shown == "" {
			shown = "kein Pfad"
		}
		return UserError{fmt.Sprintf(
			"%s: Worktree fehlt (%s); heddle dispatch legt ihn an", shell.id, shown)}
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = shell.assignee
	}
	// Eine fehlende Pipeline meldet der Aufrufer selbst; dann entsteht kein Lauf.
	if _, err := pipeline.LoadSteps(shell.worktree); err != nil {
		return asUserError(err)
	}
	head := reports.Head(shell.worktree)
	claim, err := pipeline.StartClaim(shell.id, head)
	if err != nil {
		return err
	}
	runID := int64(0)
	var worker *verifyWorker
	var startErr error
	func() {
		defer claim.Release()
		waiting, found, err := pipeline.OpenRun(db, shell.id, head)
		if err != nil {
			startErr = err
			return
		}
		if found {
			runID = waiting.ID
			fmt.Fprintf(env.Stderr,
				"Lauf #%d: läuft bereits auf HEAD %s; sein Ergebnis wird abgewartet\n",
				runID, short(head))
			return
		}
		worker, startErr = startDetachedVerify(shell, actor)
		if startErr == nil {
			runID = worker.runID
			fmt.Fprintf(env.Stderr,
				"Lauf #%d: gestartet auf HEAD %s; sein Ergebnis wird abgewartet\n",
				runID, short(head))
		}
	}()
	if startErr != nil {
		return asUserError(startErr)
	}
	if runID == 0 {
		return errUsage
	}
	capacity := pipeline.Limit(db)
	result, err := pipeline.WaitRun(db, runID, func(row store.Run) {
		fmt.Fprintf(env.Stderr,
			"Lauf #%d: in der Warteschlange (max. %d gleichzeitig)\n", row.ID, capacity)
	}, env.Stderr)
	if err != nil {
		return asUserError(err)
	}
	if worker != nil {
		worker.wait(10 * time.Second)
		if worker.exitCode() == 2 {
			if message := workerError(worker.logPath); message != "" {
				return UserError{message}
			}
		}
	}
	freshID, err := recordVerify(db, shell.id, actor, result)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "%s: checks %s auf HEAD %s (Exit %d) · Lauf #%d\n",
		freshID, result.State, short(result.Head), result.Code, result.RunID)
	if result.Tail != "" {
		fmt.Fprintln(env.Stdout, result.Tail)
	}
	if result.State != "pass" {
		return ExitError{Code: 1}
	}
	return nil
}

// startDetachedVerify startet den Prüflauf als Kindprozess mit Run- und Logdatei.
func startDetachedVerify(shell *ticketShell, actor string) (*verifyWorker, error) {
	runFile := filepath.Join(pipelineRunDir(),
		fmt.Sprintf("start-%s-%d-%d.run", shell.id, os.Getpid(), time.Now().UnixNano()))
	logPath := filepath.Join(pipelineRunDir(),
		fmt.Sprintf("start-%s-%d-%d.log", shell.id, os.Getpid(), time.Now().UnixNano()))
	executable, err := os.Executable()
	if err != nil {
		executable = os.Args[0]
	}
	command := []string{executable, "_verify-worker", shell.id, "--run-file", runFile}
	if actor != "" {
		command = append(command, "--from", actor)
	}
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return nil, err
	}
	cmd := proc.Command(command[0], command[1:]...)
	cmd.Dir = shell.worktree
	cmd.Stdin = nil
	cmd.Stdout = log
	cmd.Stderr = log
	proc.Detach(cmd)
	err = cmd.Start()
	log.Close()
	if err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	runID, err := awaitRunFile(cmd, done, runFile, logPath)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(runFile)
	finalLog := filepath.Join(pipelineRunDir(), fmt.Sprintf("run-%d.log", runID))
	if err := os.Rename(logPath, finalLog); err != nil {
		finalLog = logPath
	}
	return &verifyWorker{command: cmd, done: done, logPath: finalLog, runID: runID}, nil
}

// awaitRunFile wartet auf die Run-Datei des Kindes und liefert deren Exit-Code.
func awaitRunFile(cmd *exec.Cmd, done <-chan error, runFile, logPath string) (int64, error) {
	deadline := time.Now().Add(60 * time.Second)
	for {
		if data, err := os.ReadFile(runFile); err == nil {
			text := strings.TrimSpace(string(data))
			if digitsOnly(text) {
				value, err := strconv.ParseInt(text, 10, 64)
				if err == nil {
					return value, nil
				}
			}
		}
		select {
		case <-done:
			code := exitStatus(cmd)
			return 0, UserError{fmt.Sprintf(
				"Prüflauf startete nicht (Kind endete mit %d); Log: %s", code, logPath)}
		default:
		}
		if !time.Now().Before(deadline) {
			return 0, UserError{fmt.Sprintf(
				"Prüflauf startete nicht innerhalb von 60 s; Log: %s", logPath)}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func digitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, runeValue := range text {
		if runeValue < '0' || runeValue > '9' {
			return false
		}
	}
	return true
}

func exitStatus(cmd *exec.Cmd) int {
	if cmd.ProcessState == nil {
		return 0
	}
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return -int(status.Signal())
	}
	return cmd.ProcessState.ExitCode()
}

// wait wartet höchstens die Frist auf das Kind.
func (worker *verifyWorker) wait(timeout time.Duration) {
	if worker == nil || worker.done == nil {
		return
	}
	select {
	case <-worker.done:
		worker.done = nil
	case <-time.After(timeout):
	}
}

func (worker *verifyWorker) exitCode() int {
	if worker == nil {
		return 0
	}
	return exitStatus(worker.command)
}

// workerError liest die Fehlerzeile des Prüf-Arbeiters.
func workerError(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		if strings.HasPrefix(lines[index], "Fehler: ") {
			return strings.TrimPrefix(lines[index], "Fehler: ")
		}
	}
	return ""
}

// recordVerify schreibt Checks und Ereignis genau einmal je Lauf; die Lauf-Id
// entscheidet.
func recordVerify(db *store.DB, ticketID, actor string, result pipeline.Result) (string, error) {
	freshID := ""
	err := db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, ticketID)
		if err != nil {
			return err
		}
		id, err := lifecycle.TicketText(ticket, "id")
		if err != nil {
			return err
		}
		freshID = id
		current, _ := ticket.Get("checks")
		if checks, ok := current.(*jsonv.Object); ok {
			if value, found := checks.Get("run_id"); found {
				if stored, isInt := value.(int64); isInt && stored == result.RunID {
					return nil
				}
			}
		}
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		checks := jsonv.New().
			Set("state", result.State).
			Set("head", result.Head).
			Set("at", at).
			Set("tail", result.Tail).
			Set("run_id", result.RunID)
		ticket.Set("checks", checks)
		if err := lifecycle.SaveTicket(db, tx, ticket, true); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "verify", id, actor, "", result.State, ""); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{id})
	})
	if err != nil {
		return "", asUserError(err)
	}
	return freshID, nil
}

// cmdVerifyWorker ist der eigentliche Lauf im gelösten Kind.
func cmdVerifyWorker(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from", "--run-file"}})
	if err != nil || len(p.rest) != 1 || !present(p, "--run-file") {
		return errUsage
	}
	db, err := store.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	shell, err := loadShell(db, p.rest[0])
	if err != nil {
		return err
	}
	if shell.worktree == "" || !dirExists(shell.worktree) {
		shown := shell.worktree
		if shown == "" {
			shown = "kein Pfad"
		}
		return UserError{fmt.Sprintf(
			"%s: Worktree fehlt (%s); heddle dispatch legt ihn an", shell.id, shown)}
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = shell.assignee
	}
	runFile := p.values["--run-file"]
	announce := func(runID int64) {
		file, err := os.OpenFile(runFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
		if err != nil {
			return
		}
		_, _ = file.WriteString(strconv.FormatInt(runID, 10))
		_ = file.Sync()
		_ = file.Close()
	}
	result, runErr := pipeline.Run(db, shell.worktree, pipeline.RunOptions{
		Trigger: "verify",
		Ticket:  &shell.id,
		Repo:    shell.repo,
		OnStart: announce,
	})
	if runErr != nil {
		var user store.UserError
		if errors.As(runErr, &user) {
			fmt.Fprintf(env.Stderr, "Fehler: %s\n", user.Msg)
			return ExitError{Code: 2}
		}
		fmt.Fprintf(env.Stderr, "Fehler: %v\n", runErr)
		return ExitError{Code: 2}
	}
	if _, err := recordVerify(db, shell.id, actor, result); err != nil {
		return err
	}
	if result.State != "pass" {
		return ExitError{Code: 1}
	}
	return nil
}

// pipelineRunDir liefert das Laufverzeichnis wie verifyslots.run_dir.
func pipelineRunDir() string {
	home, err := store.Home()
	if err != nil {
		home = ""
	}
	path := filepath.Join(home, "verify-runs")
	_ = os.MkdirAll(path, 0o777)
	return path
}

// dirExists meldet, ob der Pfad ein Verzeichnis ist.
func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
