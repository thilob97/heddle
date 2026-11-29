// Package hc spricht die beiden Hilfsprogramme an: herdr-core (`hc`) und
// Herdrs Fenster (`herdr-app`) – wie fablib/hc.py und fablib/herdr.py.
// Dieselben Programme, dieselben Argumente, dieselben Meldungen.
package hc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/pyjson"
)

// Error entspricht HcError: `hc` antwortet nicht oder mit einem Fehler.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// HerdrError entspricht HerdrError: Herdrs Fenster ist nicht erreichbar oder
// lehnt ab.
type HerdrError struct{ Msg string }

func (e *HerdrError) Error() string { return e.Msg }

// command ist ein abgeschlossener Aufruf eines Hilfsprogramms.
type command struct {
	stdout string
	stderr string
	code   int
}

// run entspricht subprocess.run(args, capture_output=True, text=True).
// timeoutMs ist das Zeitlimit in Sekunden wie in Python.
func run(program string, args []string, timeout time.Duration) (command, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := proc.CommandContext(ctx, program, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return command{}, errTimeout{}
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return command{}, errNotFound{}
		}
		return command{stdout: stdout.String(), stderr: stderr.String(),
			code: exitErr.ExitCode()}, nil
	}
	return command{stdout: stdout.String(), stderr: stderr.String()}, nil
}

type errTimeout struct{}

func (errTimeout) Error() string { return "timeout" }

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

// detail entspricht `(stderr or stdout).strip() or f"Exit {code}"`.
func detail(result command) string {
	source := result.stderr
	if source == "" {
		source = result.stdout
	}
	trimmed := pythonStrip(source)
	if trimmed != "" {
		return trimmed
	}
	return fmt.Sprintf("Exit %d", result.code)
}

// pythonStrip entspricht str.strip() ohne Argument.
func pythonStrip(text string) string {
	return strings.TrimFunc(text, pythonSpace)
}

// pythonSpace ist str.isspace aus Python für die Randzeichen.
func pythonSpace(runeValue rune) bool {
	switch runeValue {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	}
	return runeValue > 0x7f && strings.TrimSpace(string(runeValue)) == ""
}

// hcRun entspricht hc._run samt seinen Fehlermeldungen.
func hcRun(args []string, timeout time.Duration) (command, error) {
	result, err := run("hc", args, timeout)
	if err != nil {
		switch err.(type) {
		case errNotFound:
			return command{}, &Error{Msg: "hc ist nicht im PATH"}
		case errTimeout:
			return command{}, &Error{Msg: "hc " + strings.Join(args, " ") + " hat zu lange gedauert"}
		}
		return command{}, err
	}
	return result, nil
}

// Ls entspricht hc.ls: Terminalzeilen, mit `all` auch beendete.
func Ls(all bool) ([]pyjson.Value, error) {
	args := []string{"ls", "--json"}
	if all {
		args = append(args, "--all")
	}
	result, err := hcRun(args, 60*time.Second)
	if err != nil {
		return nil, err
	}
	if result.code != 0 {
		return nil, &Error{Msg: "hc " + strings.Join(args, " ") + ": " + detail(result)}
	}
	raw := result.stdout
	if raw == "" {
		raw = "{}"
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		return nil, &Error{Msg: "hc " + strings.Join(args, " ") + " liefert kein JSON"}
	}
	if !value.IsObject() {
		return nil, nil
	}
	return value.Obj.GetOr("terminals").ItemsOrNil(), nil
}

// Get entspricht hc.get: `hc get <t> --json` als Objekt.
func Get(target string) (pyjson.Value, error) {
	return getTimeout(target, 60*time.Second)
}

func getTimeout(target string, timeout time.Duration) (pyjson.Value, error) {
	result, err := hcRun([]string{"get", target, "--json"}, timeout)
	if err != nil {
		return pyjson.Value{}, err
	}
	if result.code != 0 {
		return pyjson.Value{}, &Error{Msg: "hc get: " + detail(result)}
	}
	raw := result.stdout
	if raw == "" {
		raw = "{}"
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		return pyjson.Value{}, &Error{Msg: "hc get --json liefert kein JSON"}
	}
	if !value.IsObject() {
		return pyjson.ObjectValue(pyjson.NewValueObject()), nil
	}
	return value, nil
}

// Live entspricht hc.live: Name → Zeile für alle Terminals im Zustand live.
func Live() (map[string]pyjson.Value, error) {
	rows, err := Ls(false)
	if err != nil {
		return nil, err
	}
	live := map[string]pyjson.Value{}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name := row.Obj.GetOr("name")
		if !name.Truthy() {
			continue
		}
		if row.Obj.GetOr("state").Kind != pyjson.StringKind ||
			row.Obj.GetOr("state").Text != "live" {
			continue
		}
		text, err := name.PyStr()
		if err != nil {
			return nil, &Error{Msg: err.Error()}
		}
		live[text] = row
	}
	return live, nil
}

// Read entspricht hc.read: Bildschirm und Verlauf als Text, "" wenn nicht
// lesbar.
func Read(target string) string {
	result, err := hcRun([]string{"read", target, "--json"}, 60*time.Second)
	if err != nil || result.code != 0 {
		return ""
	}
	raw := result.stdout
	if raw == "" {
		raw = "{}"
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil || !value.IsObject() {
		return ""
	}
	text := value.Obj.GetOr("text")
	if text.Kind != pyjson.StringKind {
		return ""
	}
	return text.Text
}

// SendDetail entspricht hc.send_detail: (ok, detail). Ein blockierter Agent
// nimmt die Nachricht erst mit --force an.
func SendDetail(address, text string) (bool, string) {
	result, err := hcRun([]string{"send", address, text}, 120*time.Second)
	if err != nil {
		return false, err.Error()
	}
	if result.code != 0 {
		result, err = hcRun([]string{"send", address, text, "--force"}, 120*time.Second)
		if err != nil {
			return false, err.Error()
		}
	}
	if result.code == 0 {
		return true, ""
	}
	return false, detail(result)
}

// Send entspricht hc.send: nur das Ergebnis.
func Send(address, text string) bool {
	ok, _ := SendDetail(address, text)
	return ok
}

// Run entspricht hc.run: `hc run --bg …`; die JSON-Antwort mit `address`.
// `prompt` als nil hängt keinen Prompt an.
func Run(name, cwd string, argv []string, prompt *string, labels [][2]string, wantJSON bool) (pyjson.Value, error) {
	if len(argv) == 0 {
		return pyjson.Value{}, &Error{Msg: "Startbefehl fehlt (argv im Roster)"}
	}
	args := []string{"run", "--bg"}
	if wantJSON {
		args = append(args, "--json")
	}
	args = append(args, "--name", name, "--cwd", cwd)
	for _, label := range labels {
		args = append(args, "--label", label[0]+"="+label[1])
	}
	args = append(args, "--no-parent", "--outlive-parent", "--")
	args = append(args, argv...)
	if prompt != nil {
		args = append(args, *prompt)
	}
	result, err := hcRun(args, 120*time.Second)
	if err != nil {
		return pyjson.Value{}, err
	}
	if result.code != 0 {
		return pyjson.Value{}, &Error{Msg: "hc run: " + detail(result)}
	}
	if !wantJSON {
		return pyjson.ObjectValue(pyjson.NewValueObject()), nil
	}
	raw := result.stdout
	if raw == "" {
		raw = "{}"
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil || !value.IsObject() {
		return pyjson.Value{}, &Error{Msg: "hc run --json liefert kein JSON"}
	}
	if !value.Obj.GetOr("address").Truthy() {
		return pyjson.Value{}, &Error{Msg: "hc run --json nennt keine Terminaladresse"}
	}
	return value, nil
}

// Kill entspricht hc.kill.
func Kill(target string) bool {
	if target == "" {
		return false
	}
	result, err := hcRun([]string{"kill", target}, 60*time.Second)
	if err != nil {
		return false
	}
	return result.code == 0
}
