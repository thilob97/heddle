package roster

// `hc` (herdr-core) so weit die Roster-Ansichten es abfragen: nur
// `hc ls --json`.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/toolpath"
)

// HcError ist ein Fehler von `hc`.
type HcError struct{ Msg string }

func (e *HcError) Error() string { return e.Msg }

// hcTimeout ist das Zeitlimit für `hc ls`.
const hcTimeout = 60 * time.Second

// LsRows ruft `hc ls --json` und liefert die Terminalzeilen in
// Antwortreihenfolge.
func LsRows() ([]Value, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hcTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	command := proc.CommandContext(ctx, toolpath.Resolve(toolpath.Hc), "ls", "--json")
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, &HcError{Msg: "hc ls --json hat zu lange gedauert"}
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return nil, &HcError{Msg: toolpath.NotFound(toolpath.Hc)}
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = fmt.Sprintf("Exit %d", exitErr.ExitCode())
		}
		return nil, &HcError{Msg: "hc ls --json: " + detail}
	}
	raw := stdout.Bytes()
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	data, err := Decode(raw)
	if err != nil {
		return nil, &HcError{Msg: "hc ls --json liefert kein JSON"}
	}
	if !data.IsObject() {
		return nil, nil
	}
	rows := data.Obj.GetOr("terminals")
	if !rows.IsList() {
		return nil, nil
	}
	return rows.Items, nil
}

// Live liefert Name → Zeile aller Terminals mit state == live.
func Live() (map[string]Value, error) {
	rows, err := LsRows()
	if err != nil {
		return nil, err
	}
	live := map[string]Value{}
	for _, row := range rows {
		if !row.IsObject() || !row.Obj.GetOr("name").IsTruthy() {
			continue
		}
		if !equalValues(row.Obj.GetOr("state"), String("live")) {
			continue
		}
		name, err := row.Obj.GetOr("name").ScalarText()
		if err != nil {
			return nil, failf("hc ls: Terminalname ist kein Text: %s", err.Error())
		}
		live[name] = row
	}
	return live, nil
}

// LiveQuiet liefert die laufenden Terminals; ein Fehler von `hc` ergibt
// nichts.
func LiveQuiet() map[string]Value {
	live, err := Live()
	if err != nil {
		return map[string]Value{}
	}
	return live
}

// SessionStatus liest das Statuswort einer Session; ok ist falsch, wenn das
// Programm keins meldet.
func SessionStatus(row Value) (word string, ok bool, err error) {
	raw := Nil()
	if row.IsObject() {
		raw = row.Obj.GetOr("status")
	}
	if raw.IsObject() {
		raw = raw.Obj.GetOr("state")
	}
	if !raw.IsTruthy() {
		return "", false, nil
	}
	text, err := raw.ScalarText()
	if err != nil {
		return "", false, err
	}
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return "", false, nil
	}
	return text, true, nil
}
