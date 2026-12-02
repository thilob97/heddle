// Aktionen laufen als eigener heddle-Aufruf (`selfpath`). Die Oberfläche
// schreibt nie selbst in die Ablage; sie startet dasselbe Programm mit
// denselben Argumenten wie die Kommandozeile und zeigt dessen Ergebnis.
package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Action ist ein vorbereiteter heddle-Aufruf.
type Action struct {
	// Args sind die Argumente ohne Programm, ohne `--from` und ohne `--`.
	Args []string
	// Tail sind freie Texte hinter `--`; sie dürfen mit `-` beginnen.
	Tail []string
	// UseActor hängt `--from AKTEUR` an, wenn der Befehl es kennt.
	UseActor bool
	// Label benennt die laufende Aktion im Status.
	Label string
	// Timeout überschreibt das Zeitlimit des Runners.
	Timeout time.Duration
}

// CommandArgs baut die vollständige Argumentliste: Optionen, Akteur und
// zuletzt freie Texte hinter `--`.
func (a Action) CommandArgs(actor string) []string {
	args := append([]string{}, a.Args...)
	if a.UseActor {
		actor = strings.TrimSpace(actor)
		if actor == "" {
			actor = "mensch"
		}
		args = append(args, "--from", actor)
	}
	if len(a.Tail) > 0 {
		args = append(args, "--")
		args = append(args, a.Tail...)
	}
	return args
}

// Result ist das Ergebnis eines Aufrufs.
type Result struct {
	Stdout   string
	Stderr   string
	Err      error
	ExitCode int
	Duration time.Duration
}

// OK meldet einen erfolgreichen Aufruf.
func (r Result) OK() bool { return r.Err == nil }

// Message liefert die erste aussagekräftige Zeile für die Statuszeile.
func (r Result) Message() string {
	text := firstLine(r.Stdout)
	if r.Err == nil {
		if text == "" {
			return "Fertig"
		}
		return text
	}
	if alt := firstLine(r.Stderr); alt != "" {
		return alt
	}
	if text != "" {
		return text
	}
	return r.Err.Error()
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}

// Executor führt Aktionen aus. Der Runner erfüllt das; Tests setzen einen
// eigenen Executor ein.
type Executor interface {
	Run(ctx context.Context, action Action) Result
}

// Runner startet das laufende heddle-Programm.
type Runner struct {
	// Bin ist der Pfad des Programms (selfpath.Executable()).
	Bin string
	// Actor ist der Akteur für `--from`.
	Actor string
	// Timeout gilt für kurze Aktionen.
	Timeout time.Duration
	// LongTimeout gilt für verify und accept.
	LongTimeout time.Duration
	// Env überschreibt die Umgebung; nil erbt os.Environ.
	Env []string
	// Dir ist das Arbeitsverzeichnis; leer erbt den aktuellen Ordner.
	Dir string
	// Prefix sind Argumente vor den Aktionsargumenten (Tests).
	Prefix []string
}

// DefaultTimeout ist das Zeitlimit kurzer Aktionen.
const DefaultTimeout = 60 * time.Second

// DefaultLongTimeout ist das Zeitlimit von verify und accept.
const DefaultLongTimeout = 30 * time.Minute

// Run führt eine Aktion aus und fängt beide Ausgabeströme ein.
func (r *Runner) Run(ctx context.Context, action Action) Result {
	started := time.Now()
	if r.Bin == "" {
		return Result{Err: errors.New("heddle-Programm nicht gefunden"), Duration: time.Since(started)}
	}
	timeout := action.Timeout
	if timeout <= 0 {
		timeout = r.Timeout
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := append([]string{}, r.Prefix...)
	args = append(args, action.CommandArgs(r.Actor)...)

	cmd := exec.CommandContext(runCtx, r.Bin, args...)
	if r.Env != nil {
		cmd.Env = r.Env
	}
	if r.Dir != "" {
		cmd.Dir = r.Dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := Result{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: time.Since(started),
	}
	if err != nil {
		var exit *exec.ExitError
		switch {
		case errors.As(err, &exit):
			result.ExitCode = exit.ExitCode()
		case runCtx.Err() != nil:
			result.ExitCode = -1
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			result.Err = fmt.Errorf("Zeitüberschreitung nach %s", timeout)
		} else {
			result.Err = err
		}
	}
	return result
}

// CommentAction schreibt einen Kommentar.
func CommentAction(ticket, text string) Action {
	return Action{Args: []string{"comment", ticket}, Tail: []string{text},
		UseActor: true, Label: "Kommentar schreiben"}
}

// StatusAction setzt den Status.
func StatusAction(ticket, status string) Action {
	return Action{Args: []string{"status", ticket, status}, UseActor: true, Label: "Status setzen"}
}

// AssignAction weist ein Ticket zu.
func AssignAction(ticket, name string) Action {
	return Action{Args: []string{"assign", ticket, name}, UseActor: true, Label: "Zuweisen"}
}

// AcceptAction nimmt ein Ticket ab.
func AcceptAction(ticket string) Action {
	return AcceptActionWithPR(ticket, false)
}

// AcceptActionWithPR nimmt ein Ticket lokal oder nur per GitHub-PR ab.
func AcceptActionWithPR(ticket string, prOnly bool) Action {
	args := []string{"accept", ticket}
	if prOnly {
		args = append(args, "--pr-only")
	}
	return Action{Args: args, Label: "Abnehmen", Timeout: DefaultLongTimeout}
}

// RejectAction weist ein Ticket mit Feedback zurück.
func RejectAction(ticket, feedback string) Action {
	return Action{Args: []string{"reject", ticket}, Tail: []string{feedback}, Label: "Zurückweisen"}
}

// DropAction verwirft ein Ticket.
func DropAction(ticket, reason string) Action {
	return Action{Args: []string{"drop", ticket}, Tail: []string{reason},
		UseActor: true, Label: "Verwerfen"}
}

// VerifyAction startet den Prüflauf.
func VerifyAction(ticket string) Action {
	return Action{Args: []string{"verify", ticket}, UseActor: true, Label: "Prüfen", Timeout: DefaultLongTimeout}
}

// DispatchAction legt Branch und Worktree an und startet den Agenten.
func DispatchAction(ticket, agent string) Action {
	args := []string{"dispatch", ticket}
	if strings.TrimSpace(agent) != "" {
		args = append(args, "--agent", agent)
	}
	return Action{Args: args, UseActor: true, Label: "Beauftragen", Timeout: DefaultLongTimeout}
}

// WakeAction weckt einen Agenten von Hand.
func WakeAction(ticket, name, text string) Action {
	action := Action{Args: []string{"wake", ticket, name}, UseActor: true, Label: "Wecken"}
	if strings.TrimSpace(text) != "" {
		action.Tail = []string{text}
	}
	return action
}

// NewAction legt ein Ticket an.
func NewAction(sentence, repo string) Action {
	args := []string{"new"}
	if strings.TrimSpace(repo) != "" {
		args = append(args, "--repo", repo)
	}
	return Action{Args: args, Tail: []string{sentence}, UseActor: true, Label: "Ticket anlegen"}
}

// DecideAction schlägt eine Entscheidung vor, bestätigt oder verwirft sie.
func DecideAction(kind, ticket, value string) Action {
	action := Action{Args: []string{"decide", kind}, UseActor: kind != "list",
		Label: "Entscheidung " + kind}
	if kind != "list" {
		action.Args = append(action.Args, ticket)
		action.Tail = []string{value}
	}
	return action
}

// LessonAction schlägt eine Lehre vor, bestätigt oder verwirft sie.
func LessonAction(kind, ticket, value string) Action {
	return Action{Args: []string{"lesson", kind, ticket}, Tail: []string{value},
		UseActor: true, Label: "Lehre " + kind}
}

// AutopilotAction startet oder stoppt den Autopiloten.
func AutopilotAction(kind string) Action {
	return Action{Args: []string{"autopilot", kind}, Label: "Autopilot " + kind}
}
