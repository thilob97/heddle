// `handover`: an den Menschen übergeben. Nativ laufen die Pfade ohne Wecken
// und ohne Merge-Stand-Prüfung (keine Commits über der Basis, oder kein
// Repo/Basis/Branch am Ticket).
package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("handover", cmdHandover)
}

// cmdHandover übergibt ein Ticket an den Menschen, ohne Weckpfade.
func cmdHandover(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) != 2 {
		return errUsage
	}
	rawActor, ok := p.values["--from"]
	if !ok {
		return errUsage
	}
	actor := strings.TrimSpace(rawActor)
	if actor == "" {
		return UserError{"--from NAME fehlt: wer schreibt?"}
	}
	summary := strings.TrimSpace(p.rest[1])
	if summary == "" {
		return UserError{"Die Zusammenfassung der Übergabe ist leer"}
	}
	id := p.rest[0]
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	shell, err := loadShell(db, id)
	if err != nil {
		return err
	}
	if shell.worktree == "" || !dirExists(shell.worktree) {
		shown := shell.worktree
		if shown == "" {
			shown = "kein Pfad"
		}
		return UserError{fmt.Sprintf("%s: Worktree fehlt (%s)", shell.id, shown)}
	}
	rev, err := ticketRevision(shell.ticket)
	if err != nil {
		return err
	}
	head := reports.Head(shell.worktree)
	reasons := []string{}
	if head == "" {
		reasons = append(reasons, fmt.Sprintf("HEAD des Worktrees %s ist nicht lesbar", shell.worktree))
	}
	base := textField(shell.ticket, "base")
	branch := textField(shell.ticket, "branch")
	repo := shell.repo
	noChange := false
	if repo != "" && base != "" && branch != "" {
		value, err := computeNoChange(repo, base, branch)
		if err != nil {
			reasons = append(reasons, err.Error())
			noChange = false
		} else {
			noChange = value
		}
	}
	if noChange {
		if pending := gitDirty(shell.worktree); pending != "" {
			reasons = append(reasons, fmt.Sprintf(
				"Worktree hat uncommittete Änderungen, der Branch aber keine "+
					"Commits über %s; bitte zuerst committen:\n  - %s",
				base, strings.ReplaceAll(pending, "\n", "\n  - ")))
		}
	}
	if !noChange {
		checks, _ := shell.ticket.Get("checks")
		checkObj, _ := checks.(*jsonv.Object)
		if checkObj == nil {
			reasons = append(reasons, "keine Checks: heddle verify fehlt")
		} else {
			checkState := objectText(checkObj, "state")
			checkHead := objectText(checkObj, "head")
			if checkState != "pass" {
				reasons = append(reasons, "Checks stehen auf "+checkState)
			}
			if head != "" && !evidence.SameCode(shell.worktree, checkHead, head) {
				reasons = append(reasons, fmt.Sprintf(
					"Checks gelten für HEAD %s, Worktree-HEAD ist %s", short(checkHead), short(head)))
			}
		}
		verdict, _ := shell.ticket.Get("verdict")
		verdictObj, _ := verdict.(*jsonv.Object)
		if verdictObj == nil {
			reasons = append(reasons, "kein Urteil: heddle verdict fehlt")
		} else {
			verdictState := objectText(verdictObj, "state")
			verdictHead := objectText(verdictObj, "head")
			if verdictState != "pass" {
				reasons = append(reasons, "Urteil steht auf "+verdictState)
			}
			if head != "" && !evidence.SameCode(shell.worktree, verdictHead, head) {
				reasons = append(reasons, fmt.Sprintf(
					"Urteil gilt für HEAD %s, Worktree-HEAD ist %s", short(verdictHead), short(head)))
			}
		}
		// Abnahmekriterien mit Pipeline-Schritt müssen auf diesem HEAD grün
		// sein; manuelle bestätigt der Mensch erst nach der Übergabe.
		card, err := evidence.Load(db, shell.ticket)
		if err != nil {
			return err
		}
		for _, block := range card.Blocks(true) {
			reasons = append(reasons, "Abnahmekriterium "+block.Text)
		}
	}
	children, err := openChildrenShell(db, shell.id)
	if err != nil {
		return asUserError(err)
	}
	if len(children) > 0 {
		reasons = append(reasons, childrenReason(children))
	}
	var mergeObj *jsonv.Object
	var conflictFiles []string
	mergeRed := false
	mergeRef := ""
	mergeTree := ""
	mergeNote := ""
	var mergeReport pipeline.Result
	if !noChange && len(reasons) == 0 && repo != "" && base != "" && branch != "" {
		changed, err := diffPaths(repo, base, branch)
		if err != nil {
			reasons = append(reasons, err.Error())
		} else {
			policy, err := loadTestPolicy(repo)
			if err != nil {
				reasons = append(reasons, err.Error())
			} else {
				logic, tests := classifyPolicy(policy, changed)
				if len(logic) > 0 && len(tests) == 0 {
					reasons = append(reasons, "Logik ohne Test:\n  - "+
						strings.Join(logic, "\n  - ")+
						"\nTestmuster: "+strings.Join(policy.tests, ", ")+
						" (Quelle: "+policy.source+")")
				}
			}
		}
	}
	if len(reasons) == 0 && !noChange && repo != "" && base != "" && branch != "" {
		ref, err := gitBaseRef(repo, base)
		if err != nil {
			reasons = append(reasons, err.Error())
		} else {
			tree, files, err := mergeState(repo, ref, branch)
			if err != nil {
				reasons = append(reasons, err.Error())
			} else if len(files) > 0 {
				conflictFiles = files
				reasons = append(reasons, fmt.Sprintf("Merge-Konflikt mit %s:\n  - %s",
					base, strings.Join(files, "\n  - ")))
			} else if tree != "" {
				report, err := verifyMergeState(db, shell, ref, tree)
				if err != nil {
					reasons = append(reasons, fmt.Sprintf(
						"Merge-Stand mit %s konnte nicht geprüft werden: %v", base, err))
				} else if report.State != "pass" {
					mergeRed = true
					mergeRef, mergeTree, mergeReport = ref, tree, report
					mergeNote = mergeRedText(shell.ticket, base, ref, head, tree, report)
					detail := report.Tail
					if detail == "" {
						detail = "keine Ausgabe"
					}
					reasons = append(reasons, fmt.Sprintf("Merge-Stand mit %s ist rot (Tree %s):\n%s",
						base, short(tree), detail))
				} else {
					record, err := mergeRecord(shell, ref, tree, head, report)
					if err != nil {
						reasons = append(reasons, err.Error())
					} else {
						mergeObj = record
					}
				}
			}
		}
	}
	if len(reasons) > 0 {
		if len(conflictFiles) > 0 || mergeRed {
			data, err := wake.LoadRoster(db)
			if err != nil {
				return ticketError(err)
			}
			known, err := wake.KnownNames(data)
			if err != nil {
				return ticketError(err)
			}
			assignee := shell.assignee
			var text string
			var messageFor wake.Options
			if len(conflictFiles) > 0 {
				conflict, err := wake.ConflictText(shell.ticket, base, conflictFiles)
				if err != nil {
					return err
				}
				text = conflict
				messageFor = wake.Options{MessageFor: func(name string) (string, error) {
					return wake.ConflictWakeText(shell.ticket, base, conflictFiles)
				}}
			} else {
				_ = mergeRef
				_ = mergeTree
				text = mergeNote
				msgBase := base
				report := mergeReport
				mergeMsg := func(name string) (string, error) {
					title := textField(shell.ticket, "title")
					tail := report.Tail
					if len(tail) > 300 {
						tail = prefixRunes(tail, 300)
					}
					return "Ticket " + shell.id + " „" + title + "“: Der " +
						"Merge-Stand mit " + msgBase + " ist rot, obwohl der " +
						"Branch grün ist. Bitte den Branch aktualisieren, " +
						"`heddle verify " + shell.id + "` und erneut " +
						"`heddle handover " + shell.id + "`." +
						" " + tail, nil
				}
				messageFor = wake.Options{MessageFor: mergeMsg}
			}
			if err := commitHandoverComment(db, shell, actor, text, known, rev); err != nil {
				return err
			}
			rev, err = ticketRevision(shell.ticket)
			if err != nil {
				return err
			}
			if assignee != "" {
				var results []wake.Result
				rev, err = runAfterCommit(db, shell.ticket, rev, func(tx *store.Tx) error {
					value, err := wake.Process(db, tx, shell.ticket, []string{assignee},
						actor, text, data, messageFor)
					results = value
					return err
				})
				if err != nil {
					return ticketError(err)
				}
				printWakeResults(env, results)
			}
			shell.ticket = withoutKey(shell.ticket, "merge")
			return UserError{fmt.Sprintf("%s: Übergabe verweigert:\n- %s",
				shell.id, strings.Join(reasons, "\n- "))}
		}
		// Ein reiner Gate-Fehler schreibt nichts.
		if err := checkUnchanged(db, shell.id, rev); err != nil {
			return err
		}
		return UserError{fmt.Sprintf("%s: Übergabe verweigert:\n- %s",
			shell.id, strings.Join(reasons, "\n- "))}
	}
	if !noChange && repo != "" && base != "" && branch != "" && mergeObj == nil {
		return errUsage
	}
	known, err := handoverKnownNames(db)
	if err != nil {
		return err
	}
	if err := commitHandover(db, shell, actor, summary, noChange, rev, known, mergeObj); err != nil {
		return err
	}
	if noChange {
		fmt.Fprintf(env.Stdout, "%s: ohne Änderung an den Menschen übergeben (Status review)\n", shell.id)
	} else {
		fmt.Fprintf(env.Stdout, "%s: an den Menschen übergeben (Status review)\n", shell.id)
	}
	return nil
}

// commitHandover speichert das erfolgreiche Ende von cmdHandover.
func commitHandover(db *store.DB, shell *ticketShell, actor, summary string, noChange bool, rev string, known map[string]bool, mergeObj *jsonv.Object) error {
	err := db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, shell.id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(shell.id, fresh)
		}
		if noChange {
			fresh.Set("no_change", true)
			fresh = withoutKey(fresh, "merge")
			base := textField(fresh, "base")
			text := fmt.Sprintf(
				"ohne Änderung: %s hat keine Commits über %s; geprüft wird nur die Begründung.",
				textField(fresh, "branch"), base)
			if err := lifecycle.AddCommentWithMentions(db, tx, fresh, actor, text,
				wake.Mentions(text, known)); err != nil {
				return err
			}
		} else {
			fresh = withoutKey(fresh, "no_change")
			if mergeObj != nil {
				fresh.Set("merge", mergeObj)
			} else {
				fresh = withoutKey(fresh, "merge")
			}
		}
		fresh.Set("status", "review")
		fresh = withoutKey(fresh, "stall")
		waiting := ticketStringArray(fresh, "waiting")
		if !containsEqual(waiting, "mensch") {
			waiting = append(waiting, "mensch")
		}
		fresh.Set("waiting", ticketStringList(waiting))
		if err := lifecycle.AddCommentWithMentions(db, tx, fresh, actor, summary,
			wake.Mentions(summary, known)); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, "handover", shell.id, actor, "", summary, ""); err != nil {
			return err
		}
		if err := lifecycle.SaveTicket(db, tx, fresh, true); err != nil {
			return err
		}
		return lifecycle.FinishIDs(db, tx, []string{shell.id})
	})
	if err != nil {
		return asUserError(err)
	}
	return nil
}

// handoverKnownNames entspricht dem Roster-Lesen von wake.add_comment
// (`agents.load(required=False)`) vor der Sperre.
func handoverKnownNames(db *store.DB) (map[string]bool, error) {
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return nil, asUserError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return nil, asUserError(err)
	}
	return known, nil
}

// computeNoChange prüft, ob der Branch keine Commits über der Basis hat; Fehler
// aus Basis-Auflösung und Commit-Zählung bleiben erhalten.
func computeNoChange(repo, base, branch string) (bool, error) {
	if !gitBranchExists(repo, branch) {
		return false, nil
	}
	ref, err := gitBaseRef(repo, base)
	if err != nil {
		return false, err
	}
	count, err := gitCommitCount(repo, ref, branch)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

func gitBranchExists(repo, name string) bool {
	return gitRun(repo, "show-ref", "--verify", "--quiet", "refs/heads/"+name) == 0
}

func gitBaseRef(repo, base string) (string, error) {
	if gitRun(repo, "rev-parse", "--verify", base+"^{commit}") == 0 {
		return base, nil
	}
	if remote := gitRemoteRef(repo, "origin", base); remote != "" {
		return "origin/" + base, nil
	}
	return "", fmt.Errorf("Basis %s ist weder lokal noch als origin/%s vorhanden", base, base)
}

func gitRemoteRef(repo, remote, branch string) string {
	out, code := gitText(repo, "rev-parse", "--verify", "refs/remotes/"+remote+"/"+branch)
	if code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

func gitCommitCount(repo, base, branch string) (int, error) {
	out, code := gitText(repo, "rev-list", "--count", base+".."+branch)
	if code != 0 {
		return 0, fmt.Errorf("git rev-list --count %s..%s ist fehlgeschlagen: %s",
			base, branch, strings.TrimSpace(out))
	}
	value, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count %s..%s lieferte keine Zahl: %s",
			base, branch, jsonv.Quote(strings.TrimSpace(out)))
	}
	return value, nil
}

func gitDirty(path string) string {
	out, code := gitText(path, "status", "--porcelain", "--untracked-files=no")
	if code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

// gitRun liefert nur den Exit-Code.
func gitRun(cwd string, args ...string) int {
	_, code := gitText(cwd, args...)
	return code
}

// gitText liefert Ausgabe und Exit-Code von git, ohne Fehler bei Exit 1.
func gitText(cwd string, args ...string) (string, int) {
	cmd := proc.Command("git", args...)
	cmd.Dir = cwd
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := stdout.String()
	if strings.TrimSpace(out) == "" {
		out = stderr.String()
	}
	if err != nil {
		var exitErr *exec.ExitError
		if ok := asExit(err, &exitErr); ok {
			return out, exitErr.ExitCode()
		}
		return out, -1
	}
	return stdout.String(), 0
}

// checkUnchanged liefert bei abweichender Revision einen Konfliktfehler.
func checkUnchanged(db *store.DB, id, rev string) error {
	return db.Locked(func(tx *store.Tx) error {
		fresh, err := lifecycle.LoadTicket(db, id)
		if err != nil {
			return err
		}
		current, err := ticketRevision(fresh)
		if err != nil {
			return err
		}
		if current != rev {
			return conflictError(id, fresh)
		}
		return nil
	})
}

// conflictError baut den Konfliktfehler mit Revisionsstempel.
func conflictError(id string, fresh *jsonv.Object) error {
	stamp := ""
	if value, ok := fresh.Get("updated_at"); ok {
		if text, err := ticketScalarText(value); err == nil && text != "" {
			stamp = fmt.Sprintf(" (updated_at %s)", text)
		}
	}
	return UserError{fmt.Sprintf(
		"%s: Ticket wurde während der Arbeit geändert%s; nichts eingetragen", id, stamp)}
}

// ticketRevision bildet SHA-256 über den maßgeblichen Ticketinhalt ohne
// Kommentare, updated_at, cost und waits, mit sortierten Schlüsseln und
// kompakten Trennzeichen.
func ticketRevision(ticket *jsonv.Object) (string, error) {
	material := jsonv.New()
	for _, key := range ticket.Keys() {
		switch key {
		case "comments", "updated_at", "cost", "waits":
			continue
		}
		value, _ := ticket.Get(key)
		material.Set(key, value)
	}
	text, err := canonicalJSON(material)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:]), nil
}

func canonicalJSON(value any) (string, error) {
	switch typed := value.(type) {
	case *jsonv.Object:
		if typed == nil {
			return "null", nil
		}
		keys := append([]string(nil), typed.Keys()...)
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			item, _ := typed.Get(key)
			encoded, err := canonicalJSON(item)
			if err != nil {
				return "", err
			}
			keyText, err := jsonv.MarshalCompact(key)
			if err != nil {
				return "", err
			}
			parts = append(parts, string(keyText)+":"+encoded)
		}
		return "{" + strings.Join(parts, ",") + "}", nil
	case jsonv.Array:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			encoded, err := canonicalJSON(item)
			if err != nil {
				return "", err
			}
			parts = append(parts, encoded)
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			encoded, err := canonicalJSON(item)
			if err != nil {
				return "", err
			}
			parts = append(parts, encoded)
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	default:
		data, err := jsonv.MarshalCompact(value)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
}

func objectText(object *jsonv.Object, key string) string {
	if object == nil {
		return ""
	}
	value, _ := object.Get(key)
	text, _ := value.(string)
	return text
}

func ticketScalarText(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "", nil
	case string:
		return typed, nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case float64:
		return jsonv.FormatFloat(typed), nil
	case bool:
		return "True", nil
	}
	return "", UsageError{Msg: "Wert lässt sich nicht als Text schreiben"}
}

// withoutKey entspricht `ticket.pop(key, None)`.
func withoutKey(ticket *jsonv.Object, key string) *jsonv.Object {
	if ticket == nil {
		return nil
	}
	fresh := jsonv.New()
	for _, existing := range ticket.Keys() {
		if existing == key {
			continue
		}
		value, _ := ticket.Get(existing)
		fresh.Set(existing, value)
	}
	return fresh
}

func ticketStringArray(ticket *jsonv.Object, key string) []string {
	value, _ := ticket.Get(key)
	items, _ := value.(jsonv.Array)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func ticketStringList(items []string) jsonv.Array {
	out := make(jsonv.Array, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func containsEqual(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// openChildrenShell lädt die Kindtickets eines Tickets.
func openChildrenShell(db *store.DB, parentID string) ([]*jsonv.Object, error) {
	rows, err := db.AllTicketData()
	if err != nil {
		return nil, err
	}
	all := make([]*jsonv.Object, 0, len(rows))
	for _, row := range rows {
		ticket, err := index.Ticket(row)
		if err != nil {
			return nil, err
		}
		all = append(all, ticket)
	}
	var open []*jsonv.Object
	for _, child := range index.ChildrenOf(all, parentID) {
		status := textField(child, "status")
		if status != "done" && status != "dropped" {
			open = append(open, child)
		}
	}
	return open, nil
}

// childrenReason formatiert die offenen Kinder als Begründung.
func childrenReason(children []*jsonv.Object) string {
	parts := make([]string, 0, len(children))
	for _, child := range children {
		parts = append(parts, fmt.Sprintf("%s (%s)",
			textField(child, "id"), textField(child, "status")))
	}
	return "offene Unter-Tickets: " + strings.Join(parts, ", ")
}
