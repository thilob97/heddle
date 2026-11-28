// `new`, `edit`, `status`, `assign`, `link`, `comment`, `attach`, `decide`
// und `lesson`: die Ticketbefehle. `new` (außer `--issue`), `comment` und
// `reject` wecken selbst; `link`-Autostart, Sitzungen, Bestätigen in
// Repo-Dateien und GitHub-Issues gehen an die Python-CLI.
package cli

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/wake"
)

// negativeNumberRE ist argparse._negative_number_matcher: nur diese Formen
// gelten als Wert und nicht als Option.
var negativeNumberRE = regexp.MustCompile(`^-\d+$|^-\d*\.\d+$`)

// parseTicket entspricht parse, erlaubt aber negative Zahlen als Wert wie
// argparse (`--max-cost -1`).
func parseTicket(args []string, s spec) (parsed, error) {
	out := parsed{switches: map[string]bool{}, values: map[string]string{}}
	isSwitch := func(name string) bool { return containsName(s.switches, name) }
	isValue := func(name string) bool { return containsName(s.values, name) }
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 >= len(args) {
				return parsed{}, errDelegate
			}
			out.rest = append(out.rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" || negativeNumberRE.MatchString(arg) {
			out.rest = append(out.rest, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch {
		case isSwitch(name) && !hasValue:
			out.switches[name] = true
		case isValue(name) && hasValue:
			out.values[name] = value
		case isValue(name) && i+1 < len(args) &&
			(!strings.HasPrefix(args[i+1], "-") || negativeNumberRE.MatchString(args[i+1])):
			out.values[name] = args[i+1]
			i++
		default:
			return parsed{}, errDelegate
		}
	}
	return out, nil
}

func init() {
	register("new", cmdNew)
	register("edit", cmdEdit)
	register("status", cmdStatus)
	register("assign", cmdAssign)
	register("link", cmdLink)
	register("comment", cmdComment)
	register("attach", cmdAttach)
	register("decide", cmdDecide)
	register("lesson", cmdLesson)
}

// cmdNew: `new` ohne `--issue` ist nativ; `--no-wake` legt nur den Entwurf an.
func cmdNew(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--no-wake"},
		values:   []string{"--repo", "--parent", "--template", "--issue", "--from"},
	})
	if err != nil || len(p.rest) > 1 {
		return errDelegate
	}
	var issue *int64
	if raw, ok := p.values["--issue"]; ok {
		number, convErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if convErr != nil {
			// argparse `type=int` meldet den Wortlaut der Python-CLI.
			return errDelegate
		}
		issue = &number
	}
	if issue != nil && p.values["--template"] != "" {
		return UserError{"--template und --issue schließen sich aus"}
	}
	sentence := ""
	if len(p.rest) == 1 {
		sentence = p.rest[0]
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	in := lifecycle.NewInput{
		Sentence: sentence,
		Repo:     optional(p, "--repo"),
		Parent:   optional(p, "--parent"),
		Template: optional(p, "--template"),
		From:     p.values["--from"],
		Issue:    issue,
	}
	var line string
	if p.switches["--no-wake"] {
		line, err = lifecycle.New(db, in)
	} else {
		line, err = newWithWake(db, in, env)
	}
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// cmdEdit entspricht cli.cmd_edit.
func cmdEdit(args []string, env Env) error {
	p, err := parseTicket(args, spec{values: []string{
		"--title", "--body", "--body-file", "--repo", "--base", "--max-cost", "--from",
	}})
	if err != nil || len(p.rest) != 1 || !present(p, "--from") {
		return errDelegate
	}
	if _, both := p.values["--body"]; both {
		if _, also := p.values["--body-file"]; also {
			return errDelegate
		}
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	body := optional(p, "--body")
	if file, ok := p.values["--body-file"]; ok {
		content, err := readBodyFile(file)
		if err != nil {
			return err
		}
		body = &content
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	line, err := lifecycle.Edit(db, p.rest[0], lifecycle.EditInput{
		Title:   optional(p, "--title"),
		Body:    body,
		Repo:    optional(p, "--repo"),
		Base:    optional(p, "--base"),
		MaxCost: optional(p, "--max-cost"),
		Actor:   actor,
	})
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// cmdStatus entspricht cli.cmd_status.
func cmdStatus(args []string, env Env) error {
	p, err := parseTicket(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errDelegate
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	line, err := lifecycle.Status(db, p.rest[0], p.rest[1], actor)
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// cmdAssign entspricht cli.cmd_assign.
func cmdAssign(args []string, env Env) error {
	p, err := parseTicket(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errDelegate
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	line, err := lifecycle.Assign(db, p.rest[0], p.rest[1], actor)
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// linkOptions sind die gelesenen Optionen von `link`; `nargs="+"` sammelt
// mehrere Werte, eine Wiederholung ersetzt den vorigen Stand wie argparse.
type linkOptions struct {
	rest      []string
	blockedBy []string
	remove    []string
	blocked   bool
	removed   bool
	from      string
	hasFrom   bool
}

// cmdLink entspricht cli.cmd_link auf dem Pfad ohne Autostart.
func cmdLink(args []string, env Env) error {
	options, ok := parseLink(args)
	if !ok || len(options.rest) != 1 || options.blocked == options.removed || !options.hasFrom {
		return errDelegate
	}
	actor := strings.TrimSpace(options.from)
	if actor == "" {
		return UserError{Msg: "--from NAME fehlt: wer schreibt?"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	line, unblocked, err := lifecycle.Link(db, options.rest[0], lifecycle.LinkInput{
		BlockedBy: options.blockedBy,
		Remove:    options.remove,
		RemoveSet: options.removed,
		Actor:     actor,
	})
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	if unblocked {
		if err := autostart(db, []string{options.rest[0]}, env); err != nil {
			return err
		}
	}
	return nil
}

// parseLink liest `--blocked-by`/`--remove` mit beliebig vielen Werten.
func parseLink(args []string) (linkOptions, bool) {
	out := linkOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			if index+1 >= len(args) {
				return linkOptions{}, false
			}
			out.rest = append(out.rest, args[index+1:]...)
			return out, true
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out.rest = append(out.rest, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--blocked-by", "--remove":
			values := []string{}
			if hasValue {
				values = append(values, value)
			} else {
				for index+1 < len(args) && (!strings.HasPrefix(args[index+1], "-") ||
					negativeNumberRE.MatchString(args[index+1])) {
					index++
					values = append(values, args[index])
				}
			}
			if len(values) == 0 {
				return linkOptions{}, false
			}
			if name == "--blocked-by" {
				out.blockedBy, out.blocked = values, true
			} else {
				out.remove, out.removed = values, true
			}
		case "--from":
			if hasValue {
				out.from, out.hasFrom = value, true
			} else if index+1 < len(args) && (!strings.HasPrefix(args[index+1], "-") ||
				negativeNumberRE.MatchString(args[index+1])) {
				index++
				out.from, out.hasFrom = args[index], true
			} else {
				return linkOptions{}, false
			}
		default:
			return linkOptions{}, false
		}
	}
	return out, true
}

// cmdComment entspricht cli.cmd_comment samt Erwähnungen.
func cmdComment(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--no-wake"},
		values:   []string{"--from"},
	})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errDelegate
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if wake.Trim(p.rest[1]) == "" {
		return UserError{Msg: "Der Kommentar ist leer"}
	}
	return runComment(db, p.rest[0], actor, p.rest[1], p.switches["--no-wake"], env)
}

// cmdAttach entspricht cli.cmd_attach.
func cmdAttach(args []string, env Env) error {
	p, err := parseTicket(args, spec{
		switches: []string{"--no-edit"},
		values:   []string{"--from"},
	})
	if err != nil || len(p.rest) != 2 {
		return errDelegate
	}
	actor := p.values["--from"]
	if actor == "" {
		actor = "mensch"
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	line, err := lifecycle.Attach(db, p.rest[0], p.rest[1], actor, p.switches["--no-edit"])
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// cmdDecide entspricht cli.cmd_decide; list, propose (ohne mensch) und reject
// laufen nativ, confirm gehört der Python-CLI.
func cmdDecide(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	switch args[0] {
	case "list":
		p, err := parseTicket(args[1:], spec{values: []string{"--repo"}})
		if err != nil || len(p.rest) > 0 {
			return errDelegate
		}
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		line, err := lifecycle.DecideList(db, optional(p, "--repo"))
		if err != nil {
			return ticketError(err)
		}
		fmt.Fprintln(env.Stdout, line)
		return nil
	case "propose":
		p, err := parseTicket(args[1:], spec{values: []string{"--from", "--reason"}})
		if err != nil || len(p.rest) != 2 || !present(p, "--from") {
			return errDelegate
		}
		actor, err := writeActor(p)
		if err != nil {
			return err
		}
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		line, err := lifecycle.DecidePropose(db, p.rest[0], actor, p.rest[1], p.values["--reason"])
		if err != nil {
			return ticketError(err)
		}
		fmt.Fprintln(env.Stdout, line)
		return nil
	case "reject":
		p, err := parseTicket(args[1:], spec{values: []string{"--from"}})
		if err != nil || len(p.rest) != 2 || !present(p, "--from") {
			return errDelegate
		}
		actor, err := writeActor(p)
		if err != nil {
			return err
		}
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		line, err := lifecycle.DecideReject(db, p.rest[0], p.rest[1], actor)
		if err != nil {
			return ticketError(err)
		}
		fmt.Fprintln(env.Stdout, line)
		return nil
	case "confirm":
		p, err := parseTicket(args[1:], spec{values: []string{"--from"}})
		if err != nil || len(p.rest) != 2 || !present(p, "--from") {
			return errDelegate
		}
		actor, err := writeActor(p)
		if err != nil {
			return err
		}
		db, err := openDB()
		if err != nil {
			return err
		}
		defer db.Close()
		line, err := lifecycle.DecideConfirm(db, p.rest[0], p.rest[1], actor)
		if err != nil {
			return ticketError(err)
		}
		fmt.Fprintln(env.Stdout, line)
		return nil
	}
	return errDelegate
}

// cmdLesson entspricht cli.cmd_lesson; propose und discard laufen nativ,
// confirm schreibt in die Repo-Datei.
func cmdLesson(args []string, env Env) error {
	if len(args) == 0 {
		return errDelegate
	}
	action := args[0]
	if action != "propose" && action != "discard" && action != "confirm" {
		return errDelegate
	}
	p, err := parseTicket(args[1:], spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 || !present(p, "--from") {
		return errDelegate
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	var line string
	switch action {
	case "propose":
		line, err = lifecycle.LessonPropose(db, p.rest[0], actor, p.rest[1])
	case "confirm":
		line, err = lifecycle.LessonConfirm(db, p.rest[0], p.rest[1], actor)
	default:
		line, err = lifecycle.LessonDiscard(db, p.rest[0], p.rest[1], actor)
	}
	if err != nil {
		return ticketError(err)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

// ticketError macht Ablage- und Roster-Fehler zu „Fehler: …“.
func ticketError(err error) error {
	if converted := rosterUserError(err); converted != err {
		return converted
	}
	return asUserError(err)
}

// readBodyFile entspricht dem `--body-file`-Teil von cmd_edit: ~ auflösen,
// UTF-8 lesen; Fehler und fremde Kodierung übernimmt die Python-CLI.
func readBodyFile(path string) (string, error) {
	raw := path
	if strings.HasPrefix(path, "~") && path != "~" && !strings.HasPrefix(path, "~/") {
		return "", errDelegate
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		detail, ok := pythonOSError(err)
		if !ok {
			return "", errDelegate
		}
		return "", UserError{Msg: "Body-Datei nicht lesbar: " + raw + ": " + detail}
	}
	if !utf8.Valid(data) {
		return "", errDelegate
	}
	return string(data), nil
}

// pythonOSError bildet eine OSError-Meldung nach: `[Errno N] Text: 'pfad'`.
func pythonOSError(err error) (string, bool) {
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) {
		return "", false
	}
	errno, ok := pathErr.Err.(syscall.Errno)
	if !ok {
		return "", false
	}
	message := errno.Error()
	if message != "" {
		message = strings.ToUpper(message[:1]) + message[1:]
	}
	return fmt.Sprintf("[Errno %d] %s: '%s'",
		int(errno), message, pathErr.Path), true
}
