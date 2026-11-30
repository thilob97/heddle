// Die Schleife des Autopiloten: Abnahme, main-Prüfung, Rückfragen,
// Stillstand und Verteilen. Unteraufrufe gehen an das laufende heddle
// (`selfpath`), alles andere an `hc`, `git` und `gh`.
package autopilot

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

var (
	specSectionRE = regexp.MustCompile(`^test at \S+:\d+:\d+$`)
	stackFrameRE  = regexp.MustCompile(`^at .*:\d+:\d+\)?\s*\{?$`)
	separatorRE   = regexp.MustCompile(`^(?:={4,}|-{4,})$`)
)

// Kleine Nähte für Unit-Tests: dieselben Funktionen, aber austauschbar.
// Produktionspfad bleibt unverändert; Tests ersetzen sie und stellen sie
// anschließend wieder her.
var (
	headFn            = head
	ensureCleanMainFn = EnsureCleanMain
	pipelineRunFn     = pipeline.Run
	runShFn           = sh
	sleepFn           = time.Sleep
)

// runCommand startet den Befehl und liefert Exit-Code, stdout und stderr
// getrennt; nach Zeitüberschreitung 124 samt Hinweis auf stderr.
func runCommand(args []string, cwd string, timeout time.Duration) (int, string, string) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	command := proc.Command(args[0], args[1:]...)
	command.Dir = cwd
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return 1, "", err.Error()
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var runErr error
	if timeout > 0 {
		select {
		case runErr = <-done:
		case <-time.After(timeout):
			_ = command.Process.Kill()
			<-done
			return 124, stdout.String(), stderr.String() +
				fmt.Sprintf("\nTimeout nach %ds", int(timeout/time.Second))
		}
	} else {
		runErr = <-done
	}
	code := 0
	if runErr != nil {
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			code = exit.ExitCode()
		} else {
			code = 1
		}
	}
	return code, stdout.String(), stderr.String()
}

// sh startet den Befehl und liefert Exit-Code und die zusammengeführte,
// getrimmte Ausgabe.
func sh(timeout time.Duration, args ...string) (int, string) {
	code, stdout, stderr := runCommand(args, "", timeout)
	return code, strings.TrimSpace(stdout + stderr)
}

// defaultTimeout ist das Zeitlimit für runCommand und sh.
const defaultTimeout = 900 * time.Second

// heddleJSON ruft das laufende heddle mit --json auf und liefert das
// Ergebnisobjekt oder nil.
func heddleJSON(args ...string) *jsonv.Object {
	code, out := sh(defaultTimeout, append(append([]string{selfpath.Executable()}, args...), "--json")...)
	if code != 0 || out == "" {
		return nil
	}
	parsed, err := jsonv.Parse([]byte(out))
	if err != nil {
		return nil
	}
	object, _ := parsed.(*jsonv.Object)
	return object
}

// ticketIDs liefert die Ticket-IDs aus `heddle list`.
func ticketIDs() []string {
	code, out := sh(defaultTimeout, selfpath.Executable(), "list")
	if code != 0 {
		return nil
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "T-") {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				ids = append(ids, fields[0])
			}
		}
	}
	return ids
}

// liveSessions liefert die laufenden heddle-Terminals aus `hc ls`.
func liveSessions() []*jsonv.Object {
	rows, err := hc.Ls(false)
	if err != nil {
		return nil
	}
	var live []*jsonv.Object
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name, err := row.Obj.GetOr("name").ScalarText()
		if err != nil || !strings.HasPrefix(name, "heddle-") {
			continue
		}
		if row.Obj.GetOr("state").Text != "live" {
			continue
		}
		live = append(live, rowObject(row))
	}
	return live
}

// rowObject wandelt eine hc-Zeile in ein gewöhnliches JSON-Objekt.
func rowObject(row jsonv.Value) *jsonv.Object {
	parsed, err := jsonv.Parse(jsonv.Dump(row))
	if err != nil {
		return jsonv.New()
	}
	object, _ := parsed.(*jsonv.Object)
	if object == nil {
		return jsonv.New()
	}
	return object
}

// sessionsFor filtert die laufenden Sessions eines Tickets heraus.
func sessionsFor(tid string, live []*jsonv.Object) []*jsonv.Object {
	suffix := "-" + strings.ToLower(tid)
	var result []*jsonv.Object
	for _, row := range live {
		name := textOf(valueOf(row, "name"))
		if strings.HasSuffix(name, suffix) {
			result = append(result, row)
		}
	}
	return result
}

// TryAccept prüft, ob ein Review-Ticket abgenommen werden darf, und führt die
// Abnahme aus; ein rotes main pausiert den Autopiloten.
func TryAccept(db *store.DB, ticket *jsonv.Object) (bool, error) {
	tid := textOf(valueOf(ticket, "id"))
	checks := objectOf(valueOf(ticket, "checks"))
	verdict := objectOf(valueOf(ticket, "verdict"))
	repoValue := textOf(valueOf(ticket, "repo"))
	if repoValue == "" {
		repoValue, _ = os.Getwd()
	}
	repo := repoRoot(repoValue)
	accept := objectOf(valueOf(ticket, "accept"))
	steps := objectOf(valueOf(accept, "steps"))
	pr := objectOf(valueOf(ticket, "pr"))
	resuming := (steps != nil && steps.Len() > 0) ||
		textOf(valueOf(pr, "state")) == "merged"
	current := headFn(textOf(valueOf(ticket, "worktree")))
	noChange := false
	if !resuming {
		noChange = isTruthy(valueOf(ticket, "no_change"))
		base := textOf(valueOf(ticket, "base"))
		branch := textOf(valueOf(ticket, "branch"))
		if noChange && base != "" && branch != "" {
			if !gitflow.BranchExists(repo, branch) {
				noChange = false
			} else if ref, err := gitflow.BaseRef(repo, base); err != nil {
				if _, logErr := Log(db, "accept "+tid+
					": Commit-Zahl nicht bestimmbar: "+err.Error()); logErr != nil {
					return false, logErr
				}
				noChange = false
			} else if count, err := gitflow.CommitCount(repo, ref, branch); err != nil {
				if _, logErr := Log(db, "accept "+tid+
					": Commit-Zahl nicht bestimmbar: "+err.Error()); logErr != nil {
					return false, logErr
				}
				noChange = false
			} else {
				noChange = count == 0
			}
		}
		if !noChange && !(textOf(valueOf(checks, "state")) == "pass" &&
			textOf(valueOf(verdict, "state")) == "pass" &&
			same(textOf(valueOf(checks, "head")), current) &&
			same(textOf(valueOf(verdict, "head")), current)) {
			return false, nil
		}
	}
	if paused {
		return false, nil
	}
	if !noChange {
		clean, err := ensureCleanMainFn(db, repo)
		if err != nil {
			return false, err
		}
		if !clean {
			return false, nil
		}
	}
	if conflictSent[tid] == current {
		return false, nil
	}
	code, out := runShFn(0, selfpath.Executable(), "accept", tid)
	if _, err := Log(db, fmt.Sprintf("accept %s: exit %d: %s",
		tid, code, lastChars(out, 300))); err != nil {
		return false, err
	}
	if code != 0 {
		lowered := strings.ToLower(out)
		if strings.Contains(out, "not mergeable") || strings.Contains(out, "Konflikt") ||
			strings.Contains(lowered, "conflict") {
			conflictSent[tid] = current
			agent := textOf(valueOf(ticket, "assignee"))
			if agent == "" {
				agent = "orchestrator"
			}
			runShFn(defaultTimeout, selfpath.Executable(), "comment", tid, "--from", "mensch", "--",
				"@"+agent+" Autopilot: Die Abnahme scheitert an einem Merge-Konflikt mit main. "+
					"Bitte main in deinen Branch mergen (git fetch origin && git merge origin/main), "+
					"Konflikte auflösen, heddle verify "+tid+" --from "+agent+", danach die Prüferin erneut "+
					"bitten und übergeben.")
			if _, err := Log(db, "Konflikt "+tid+": an "+agent+" übergeben"); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if noChange {
		if _, err := Log(db, "accept "+tid+": ohne Änderung, main unverändert"); err != nil {
			return false, err
		}
		return true, nil
	}
	ok, stdout, stderr, runID, note, err := CheckMain(db, repo)
	if err != nil {
		return false, err
	}
	if ok {
		rebuildIndex(db)
		if _, err := Log(db, "main nach "+tid+" grün"); err != nil {
			return false, err
		}
		return true, nil
	}
	reason := note
	if reason == "" {
		reason = "main nach Merge rot; Revert nach origin/main gepusht"
	}
	paused = true
	if err := Pause(db, reason); err != nil {
		return false, err
	}
	if err := WriteState(db, "paused", reason, endText, &lastAction); err != nil {
		return false, err
	}
	rebuildIndex(db)
	paths := attachOutput(db, tid, stdout, stderr)
	message := []string{
		"@orchestrator Autopilot: " + reason + ". Weitere Abnahmen sind pausiert; " +
			"bitte die Ursache prüfen und danach `heddle autopilot resume` ausführen.",
	}
	if len(paths) > 0 {
		message = append(message, "Anhänge: "+strings.Join(paths, ", "))
	}
	message = append(message, errorQuote(stdout, stderr))
	message = append(message, fmt.Sprintf("Lauf: #%d (heddle run show %d)", runID, runID))
	runShFn(defaultTimeout, selfpath.Executable(), "comment", tid, "--from", "mensch", "--",
		strings.Join(message, "\n"))
	if _, err := Log(db, fmt.Sprintf("ROT nach %s: %s; Abnahmen pausiert", tid, reason)); err != nil {
		return false, err
	}
	return false, nil
}

// ForwardQuestion leitet eine offene Mensch-Frage einmal an den Orchestrator
// weiter.
func ForwardQuestion(db *store.DB, ticket *jsonv.Object) (bool, error) {
	tid := textOf(valueOf(ticket, "id"))
	waiting := arrayOf(valueOf(ticket, "waiting"))
	waitsMensch := false
	for _, item := range waiting {
		if textOf(item) == "mensch" {
			waitsMensch = true
		}
	}
	if waitsMensch && textOf(valueOf(ticket, "status")) != "review" && !forwarded[tid] {
		forwarded[tid] = true
		_, out := sh(defaultTimeout, selfpath.Executable(), "comment", tid, "--from", "mensch", "--", Decide)
		if _, err := Log(db, fmt.Sprintf("Rückfrage %s an Orchestrator: %s",
			tid, lastChars(out, 120))); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// lastEventAgeMin liefert das Alter des letzten Ticket-Ereignisses in Minuten.
func lastEventAgeMin(db *store.DB, tid string) float64 {
	rows, err := db.EventRowsForTicket(tid, nil)
	if err != nil {
		return 0
	}
	var last int64
	if len(rows) > 0 && rows[len(rows)-1].At.Valid {
		last = rows[len(rows)-1].At.Int64
	}
	if last == 0 {
		return 0
	}
	return (epoch()*1000 - float64(last)) / 60000
}

// Nudge weckt den Bearbeiter nach Stillstand, ab dem dritten Versuch den
// Orchestrator.
func Nudge(db *store.DB, ticket *jsonv.Object, live []*jsonv.Object) (bool, error) {
	tid := textOf(valueOf(ticket, "id"))
	if textOf(valueOf(ticket, "status")) != "doing" {
		return false, nil
	}
	for _, item := range arrayOf(valueOf(ticket, "waiting")) {
		if textOf(item) == "mensch" {
			return false, nil
		}
	}
	for _, row := range sessionsFor(tid, live) {
		status := textOf(valueOf(row, "status"))
		if status == "working" || status == "blocked" {
			return false, nil
		}
	}
	if lastEventAgeMin(db, tid) < stallMin {
		return false, nil
	}
	state := nudges[tid]
	if epoch()-state.at < nudgeLock {
		return false, nil
	}
	target := textOf(valueOf(ticket, "assignee"))
	if state.count >= 3 {
		target = "orchestrator"
	}
	if target == "" {
		return false, nil
	}
	_, out := sh(defaultTimeout, selfpath.Executable(), "wake", tid, target, "--from", "mensch", "--",
		"Autopilot: Hier bewegt sich seit über 20 Minuten nichts. Lies heddle show und "+
			"mach weiter oder sag im Ticket, was fehlt.")
	nudges[tid] = nudgeState{count: state.count + 1, at: epoch()}
	if _, err := Log(db, fmt.Sprintf("Stillstand %s: %s geweckt (%d): %s",
		tid, target, state.count+1, lastChars(out, 120))); err != nil {
		return false, err
	}
	return true, nil
}

// NudgeDispatch stößt das Verteilen an, wenn der Orchestrator untätig ist und
// geplante Tickets ohne offene Blocker warten.
func NudgeDispatch(db *store.DB, tickets []*jsonv.Object, live []*jsonv.Object) (bool, error) {
	if epoch()-lastDispatchNudge < dispatchMin {
		return false, nil
	}
	for _, row := range live {
		name := textOf(valueOf(row, "name"))
		if !hc.IsOrchestrator(name) {
			continue
		}
		status := textOf(valueOf(row, "status"))
		if status == "working" || status == "blocked" {
			return false, nil
		}
	}
	openIDs := map[string]bool{}
	for _, ticket := range tickets {
		status := textOf(valueOf(ticket, "status"))
		if status != "done" && status != "dropped" {
			openIDs[textOf(valueOf(ticket, "id"))] = true
		}
	}
	var ready []*jsonv.Object
	for _, ticket := range tickets {
		if textOf(valueOf(ticket, "status")) != "todo" {
			continue
		}
		blocked := false
		for _, blocker := range arrayOf(valueOf(ticket, "blocked_by")) {
			if openIDs[textOf(blocker)] {
				blocked = true
			}
		}
		if !blocked {
			ready = append(ready, ticket)
		}
	}
	if len(ready) == 0 {
		return false, nil
	}
	tid := textOf(valueOf(ready[0], "id"))
	_, out := sh(defaultTimeout, selfpath.Executable(), "comment", tid, "--from", "mensch", "--",
		"@orchestrator Autopilot: Es gibt geplante Tickets ohne offene Blocker. Bitte "+
			"nach deiner Überlappungsregel das nächste verteilen.")
	lastDispatchNudge = epoch()
	if _, err := Log(db, fmt.Sprintf("Verteilen angestoßen über %s: %s",
		tid, lastChars(out, 120))); err != nil {
		return false, err
	}
	return true, nil
}

// finished meldet, ob nur noch unzugewiesene Entwürfe übrig sind.
func finished(tickets []*jsonv.Object) bool {
	nonDrafts := 0
	assignedDrafts := 0
	for _, ticket := range tickets {
		status := textOf(valueOf(ticket, "status"))
		if status != "draft" {
			nonDrafts++
		} else if isTruthy(valueOf(ticket, "assignee")) {
			assignedDrafts++
		}
	}
	return nonDrafts == 0 && assignedDrafts == 0
}

// beat schreibt den aktuellen Zustand (laufend oder pausiert) fort.
func beat(db *store.DB) error {
	state := "running"
	reason := ""
	if paused {
		state = "paused"
		reason = "main nach Merge rot – Abnahmen pausiert"
	}
	return WriteState(db, state, reason, endText, &lastAction)
}

// Once führt eine Runde aus; false heißt, es ist nichts mehr offen.
func Once(db *store.DB) (bool, error) {
	if _, err := RefreshSkip(db); err != nil {
		return false, err
	}
	BeginRound()
	keepGoing, err := onceInner(db)
	endErr := error(nil)
	if _, endErr = EndRound(db); endErr != nil && err == nil {
		err = endErr
	}
	return keepGoing, err
}

func onceInner(db *store.DB) (bool, error) {
	live := liveSessions()
	var tickets []*jsonv.Object
	for _, tid := range ticketIDs() {
		ticket := heddleJSON("show", tid)
		if ticket == nil {
			continue
		}
		status := textOf(valueOf(ticket, "status"))
		if status == "done" || status == "dropped" {
			continue
		}
		tickets = append(tickets, ticket)
		if status == "review" {
			if _, err := TryAccept(db, ticket); err != nil {
				return false, err
			}
		}
		if _, err := ForwardQuestion(db, ticket); err != nil {
			return false, err
		}
		if _, err := Nudge(db, ticket, live); err != nil {
			return false, err
		}
	}
	if _, err := NudgeDispatch(db, tickets, live); err != nil {
		return false, err
	}
	if finished(tickets) {
		if _, err := Log(db, "Nichts mehr offen – Autopilot fertig"); err != nil {
			return false, err
		}
		if err := WriteState(db, "stopped", "nichts mehr offen", endText, &lastAction); err != nil {
			return false, err
		}
		return false, nil
	}
	return true, nil
}

// Run ist die Hauptschleife bis zur Endzeit oder bis nichts mehr offen ist;
// die Rückgabe ist der Exit-Code.
func Run(db *store.DB, until string) (int, error) {
	Reset()
	parsedEnd, err := ParseUntil(until)
	if err != nil {
		return 1, err
	}
	endTime = parsedEnd
	endText = opsEndText(parsedEnd)
	paused = Paused(db)
	label := endText
	if label == "" {
		label = "offen"
	}
	if _, err := Log(db, "Autopilot gestartet, Ende "+label); err != nil {
		return 1, err
	}
	for endTime == nil || now().Before(*endTime) {
		paused = Paused(db)
		keepGoing, err := Once(db)
		if err != nil {
			if _, logErr := Log(db, "Fehler: "+err.Error()); logErr != nil {
				return 1, logErr
			}
		} else if !keepGoing {
			return 0, nil
		}
		if err := beat(db); err != nil {
			return 1, err
		}
		time.Sleep(IntervalSeconds * time.Second)
	}
	if _, err := Log(db, "Autopilot beendet (Zeit)"); err != nil {
		return 1, err
	}
	if err := WriteState(db, "stopped", "Endzeit erreicht", endText, &lastAction); err != nil {
		return 1, err
	}
	return 0, nil
}

// CheckMain prüft main und nimmt bei zweimal Rot höchstens einmal den Merge
// zurück; ein Abbruch löst keinen Revert aus.
func CheckMain(db *store.DB, repo string) (bool, string, string, int64, string, error) {
	if repo == "" {
		repo = repoRoot("")
	}
	timeout := 900.0
	result, err := pipelineRunFn(db, repo, pipeline.RunOptions{
		Trigger: "main", Repo: repo, Timeout: &timeout,
	})
	if err != nil {
		return false, "", "", 0, "", err
	}
	if result.State == "pass" {
		return true, result.Stdout, result.Stderr, result.RunID, "", nil
	}
	if _, err := Log(db, "main rot, zweite Prüfung"); err != nil {
		return false, "", "", 0, "", err
	}
	sleepFn(60 * time.Second)
	result, err = pipelineRunFn(db, repo, pipeline.RunOptions{
		Trigger: "main", Repo: repo, Timeout: &timeout,
	})
	if err != nil {
		return false, "", "", 0, "", err
	}
	if result.State == "pass" {
		if _, err := Log(db, "main beim zweiten Lauf grün (wackliger Test?)"); err != nil {
			return false, "", "", 0, "", err
		}
		return true, result.Stdout, result.Stderr, result.RunID, "", nil
	}
	reason := result.Reason
	if strings.HasPrefix(reason, pipeline.AbortPrefix) {
		return false, result.Stdout, result.Stderr, result.RunID,
			"main rot durch Abbruch, kein Revert (" + reason + ")", nil
	}
	note, err := revertMain(db, repo)
	if err != nil {
		return false, "", "", 0, "", err
	}
	return false, result.Stdout, result.Stderr, result.RunID, note, nil
}

// revertMain nimmt den letzten eigenen Merge auf main zurück und pusht ihn;
// fremde lokale Commits lässt es unangetastet.
func revertMain(db *store.DB, repo string) (string, error) {
	base := "main"
	if err := gitflow.Fetch(repo, "origin"); err != nil {
		return "origin/" + base + " nicht erreichbar: " + err.Error(), nil
	}
	remote := gitflow.RemoteRef(repo, "origin", base)
	if remote == "" {
		return "origin/" + base + " fehlt", nil
	}
	local := gitflow.Head(repo)
	if local == "" {
		return "HEAD ist nicht lesbar", nil
	}
	ahead, _, code, err := gitflow.Git(
		[]string{"rev-list", "--first-parent", "--count", remote + ".." + local}, repo)
	if err != nil {
		return "origin/" + base + " nicht erreichbar: " + err.Error(), nil
	}
	count := int64(-1)
	if code == 0 {
		if parsed, convErr := strconv.ParseInt(strings.TrimSpace(ahead), 10, 64); convErr == nil {
			count = parsed
		}
	}
	if count != 0 && count != 1 {
		return fmt.Sprintf(
			"%d lokale Commits über origin/%s – fremde lokale Commits, kein Revert",
			count, base), nil
	}
	parents, _, code, err := gitflow.Git([]string{"rev-list", "--parents", "-n", "1", local}, repo)
	if err != nil || code != 0 || len(strings.Fields(parents)) < 3 {
		return "HEAD ist kein Merge-Commit aus heddle accept – kein Revert", nil
	}
	reverted, err := gitflow.Revert(repo, local)
	if err != nil {
		_, _, _, _ = gitflow.Git([]string{"revert", "--abort"}, repo)
		return "Revert von " + shortHead(local) + " fehlgeschlagen – kein Push: " + err.Error(), nil
	}
	if err := gitflow.Push(repo, "origin", base); err != nil {
		if resetErr := resetKeep(repo, local); resetErr != nil {
			return "Push nach origin/" + base + " fehlgeschlagen (" + err.Error() +
				"); lokaler Revert " + shortHead(reverted) + " blieb stehen: " + resetErr.Error(), nil
		}
		return "Push nach origin/" + base + " fehlgeschlagen (" + err.Error() +
			"); Revert lokal verworfen", nil
	}
	if _, err := Log(db, "Revert "+shortHead(reverted)+" nach origin/"+base+" gepusht"); err != nil {
		return "", err
	}
	return "", nil
}

// resetKeep setzt den Branch weich auf den Commit zurück und liefert den
// Git-Fehler unverändert weiter.
func resetKeep(repo, commit string) error {
	_, err := gitflow.ResetKeep(repo, commit)
	return err
}

// shortHead liefert die ersten sieben Zeichen eines Commit-Hashes.
func shortHead(value string) string {
	if len(value) <= 7 {
		return value
	}
	return value[:7]
}

// attachOutput hängt stdout und stderr als Logdateien an das Ticket.
func attachOutput(db *store.DB, tid, stdout, stderr string) []string {
	stamp := now().Format("20060102-150405")
	folder, err := os.MkdirTemp("", "heddle-verify-")
	if err != nil {
		_, _ = Log(db, "Anhänge "+tid+" fehlgeschlagen: "+err.Error())
		return nil
	}
	defer os.RemoveAll(folder)
	var paths []string
	for _, stream := range []struct{ name, text string }{
		{"stdout", stdout}, {"stderr", stderr},
	} {
		source := filepath.Join(folder, stream.name+".log")
		if err := os.WriteFile(source, []byte(stream.text), 0o666); err != nil {
			_, _ = Log(db, "Anhänge "+tid+" fehlgeschlagen: "+err.Error())
			return paths
		}
		wanted := "main-verify-" + stamp + "-" + stream.name + ".log"
		_, rel, err := lifecycle.AddAttachment(db, tid, source, wanted, false)
		if err != nil {
			_, _ = Log(db, "Anhänge "+tid+" fehlgeschlagen: "+err.Error())
			continue
		}
		paths = append(paths, rel)
	}
	return paths
}

// errorQuote stellt die erkannten Fehlerzeilen für einen Ticket-Kommentar
// zusammen.
func errorQuote(stdout, stderr string) string {
	var sections []string
	for _, part := range []struct{ label, text string }{
		{"stdout", stdout}, {"stderr", stderr},
	} {
		if block := firstErrors(part.text); block != "" {
			sections = append(sections, part.label+":\n"+block)
		}
	}
	if len(sections) > 0 {
		return errorQuoteName + ":\n" + strings.Join(sections, "\n")
	}
	var parts []string
	for _, text := range []string{stdout, stderr} {
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	combined := strings.Join(parts, "\n")
	return "Ende der Ausgabe (keine Fehlerzeile erkannt):\n" + lastChars(combined, tailChars)
}

// firstErrors sammelt die Fehlerblöcke und kürzt sie auf das Zeilen- und
// Zeichenmaß.
func firstErrors(text string) string {
	lines := splitLines(text)
	spec := false
	for _, line := range lines {
		if strings.Contains(line, "failing tests") {
			spec = true
		}
	}
	var blocks [][]string
	index := 0
	for index < len(lines) {
		line := lines[index]
		if spec && specSectionRE.MatchString(strings.TrimSpace(line)) {
			section, next := specSection(lines, index)
			blocks = append(blocks, section)
			index = next
			continue
		}
		matched := false
		for _, marker := range errorMarkers {
			if strings.Contains(line, marker) {
				matched = true
				break
			}
		}
		if !matched {
			index++
			continue
		}
		if strings.Contains(line, "failing tests") {
			index++
			continue
		}
		end := blockEnd(lines, index)
		blocks = append(blocks, lines[index:end])
		if end > index {
			index = end
		} else {
			index++
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	var flat []string
	for _, block := range blocks {
		flat = append(flat, block...)
	}
	var notes []string
	kept := flat
	if len(flat) > quoteMaxLines {
		kept = flat[:quoteMaxLines-1]
		notes = append(notes, fmt.Sprintf("%d weitere Zeilen", len(flat)-len(kept)))
	}
	body := strings.Join(kept, "\n")
	suffix := ""
	if len(notes) > 0 {
		suffix = "\n… (" + strings.Join(notes, ", ") + ")"
	}
	if len([]rune(body+suffix)) > quoteMaxChars {
		notes = append(notes, "Zeichen gekürzt")
		suffix = "\n… (" + strings.Join(notes, ", ") + ")"
		room := quoteMaxChars - len([]rune(suffix))
		if room < 0 {
			room = 0
		}
		body = strings.TrimRight(string([]rune(body)[:room]), " \t\n\r\v\f")
	}
	return body + suffix
}

// blockEnd liefert das Ende des Fehlerblocks ab start.
func blockEnd(lines []string, start int) int {
	yaml := false
	for index := start + 1; index < len(lines); index++ {
		stripped := strings.TrimSpace(lines[index])
		if stripped == "..." {
			return index + 1
		}
		if stripped == "---" {
			yaml = true
			continue
		}
		if stripped == "" && !yaml {
			return index
		}
		if index > start+1 && separatorRE.MatchString(stripped) {
			return index
		}
	}
	return len(lines)
}

// isStackLine erkennt Stack-Trace-Zeilen.
func isStackLine(line string) bool {
	stripped := strings.TrimSpace(line)
	if !strings.HasPrefix(stripped, "at ") {
		return false
	}
	if stackFrameRE.MatchString(stripped) {
		return true
	}
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	return indent >= 4
}

// specSection liefert einen Testabschnitt ohne Stack-Zeilen bis zur nächsten
// Sektion.
func specSection(lines []string, start int) ([]string, int) {
	end := start + 1
	for end < len(lines) && !specSectionRE.MatchString(strings.TrimSpace(lines[end])) {
		end++
	}
	var section []string
	objectDepth := 0
	for _, line := range lines[start:end] {
		stripped := strings.TrimSpace(line)
		if objectDepth != 0 {
			objectDepth += strings.Count(stripped, "{") - strings.Count(stripped, "}")
			continue
		}
		if isStackLine(line) {
			if strings.HasSuffix(stripped, "{") {
				objectDepth = 1 + strings.Count(stripped, "{") - strings.Count(stripped, "}")
			}
			continue
		}
		section = append(section, line)
	}
	for len(section) > 0 && strings.TrimSpace(section[len(section)-1]) == "" {
		section = section[:len(section)-1]
	}
	return section, end
}

// splitLines zerlegt Text an den hier vorkommenden Zeilenenden.
func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

// lastChars liefert die letzten Zeichen des Textes.
func lastChars(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[len(runes)-limit:])
}
