// `preview start|shot|stop`: Vorschau-Instanz je Worktree. Die Mechanik
// (eigenes Home, Core, Demo-Daten, Screenshot) liegt in internal/preview.
package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/preview"
	"github.com/thilob97/heddle/internal/store"
)

func init() {
	register("preview", cmdPreview)
}

// previewPages sind die erlaubten Startseiten der Vorschau.
var previewPages = []string{
	"board", "ticket", "settings", "workflows", "repos", "team", "context",
	"pipelines", "knowledge",
}

func hasPreviewPage(page string) bool {
	for _, known := range previewPages {
		if known == page {
			return true
		}
	}
	return false
}

// cmdPreview verteilt `start`, `shot` und `stop` der Vorschau.
func cmdPreview(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	action := args[0]
	switch action {
	case "start":
		return previewStart(args[1:], env)
	case "shot":
		return previewShot(args[1:], env)
	case "stop":
		p, err := parse(args[1:], spec{})
		if err != nil || len(p.rest) != 1 {
			return errUsage
		}
		return previewStop(p.rest[0], env)
	}
	return errUsage
}

func previewStart(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--page"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	page := p.values["--page"]
	if page == "" {
		page = "board"
	}
	if !hasPreviewPage(page) {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return previewError(err)
	}
	state, err := preview.Start(db, ticket, page)
	if err != nil {
		return previewError(err)
	}
	id, _ := ticket.Get("id")
	fmt.Fprintf(env.Stdout, "%s: Vorschau läuft in %v (PID %v, Core %v)\n",
		displayText(id), state["home"], previewStateText(state["pid"]), state["session"])
	return nil
}

func previewShot(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return previewError(err)
	}
	png, err := preview.Shot(ticket)
	if err != nil {
		return previewError(err)
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		if value, ok := ticket.Get("assignee"); ok {
			actor = displayText(value)
		}
	}
	if actor == "" {
		actor = "mensch"
	}
	reference, err := lifecycle.Attach(db, p.rest[0], png, actor, false)
	if err != nil {
		return previewError(err)
	}
	fmt.Fprintln(env.Stdout, png)
	fmt.Fprintln(env.Stdout, reference)
	return nil
}

func previewStop(rawID string, env Env) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ticket, err := lifecycle.LoadTicket(db, rawID)
	if err != nil {
		return previewError(err)
	}
	id, _ := ticket.Get("id")
	tid := displayText(id)
	if _, err := preview.Stop(tid); err != nil {
		return previewError(err)
	}
	fmt.Fprintf(env.Stdout, "%s: Vorschau beendet, %s entfernt\n", tid, preview.Root(tid))
	return nil
}

// previewError übersetzt Ablagefehler in „Fehler: …“.
func previewError(err error) error {
	var user store.UserError
	if errors.As(err, &user) {
		return UserError{Msg: user.Msg}
	}
	return err
}

// previewStateText entspricht `f"{value}"` für die PID im Startbericht.
func previewStateText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case int:
		return fmt.Sprint(typed)
	case int64:
		return fmt.Sprint(typed)
	case float64:
		return fmt.Sprint(int64(typed))
	}
	return fmt.Sprint(value)
}
