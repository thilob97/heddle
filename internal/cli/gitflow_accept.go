// `accept`: Abnahme durch den Menschen. Lokal mergen oder per GitHub-PR;
// jeder Schritt ist wiederaufnehmbar (`accept.steps`), Aufräumen ist
// idempotent.
package cli

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/evidence"
	"github.com/thilob97/heddle/internal/gitflow"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/pipeline"
	"github.com/thilob97/heddle/internal/preview"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

func init() {
	register("accept", cmdAccept)
}

// cmdAccept nimmt ein Ticket ab: Prüfung, Merge und PR.
func cmdAccept(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--pr-only", "--force"}, values: []string{"--reason"}})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	prOnly := p.switches["--pr-only"]
	force := p.switches["--force"]
	forceReason := strings.TrimSpace(p.values["--reason"])
	if force && forceReason == "" {
		return UserError{"--force braucht --reason TEXT: warum ohne vollständige Belege?"}
	}
	if !force && forceReason != "" {
		return UserError{"--reason gilt nur zusammen mit --force"}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := wake.LoadRoster(db)
	if err != nil {
		return ticketError(err)
	}
	known, err := wake.KnownNames(data)
	if err != nil {
		return ticketError(err)
	}
	ticket, err := lifecycle.LoadTicket(db, p.rest[0])
	if err != nil {
		return ticketError(err)
	}
	id := textField(ticket, "id")
	rev, err := ticketRevision(ticket)
	if err != nil {
		return err
	}
	events := []ticketEvent{}
	commit := func() error {
		next, commitErr := commitTicketEvents(db, ticket, rev, &events)
		if commitErr != nil {
			return commitErr
		}
		rev = next
		return nil
	}
	status := textField(ticket, "status")
	if status == "done" {
		fmt.Fprintf(env.Stdout, "%s: bereits angenommen\n", id)
		return nil
	}
	if status != "review" {
		return UserError{fmt.Sprintf(
			"%s: Abnahme nur im Status review (jetzt %s); erst heddle handover", id, status)}
	}
	children, err := openChildrenShell(db, id)
	if err != nil {
		return ticketError(err)
	}
	if len(children) > 0 {
		return UserError{fmt.Sprintf("%s: Abnahme verweigert: %s",
			id, childrenReason(children))}
	}
	repo := textField(ticket, "repo")
	base := textField(ticket, "base")
	branch := textField(ticket, "branch")
	worktree := textField(ticket, "worktree")
	for _, field := range []struct {
		name  string
		value string
	}{{"repo", repo}, {"base", base}, {"branch", branch}, {"worktree", worktree}} {
		if field.value == "" {
			return UserError{fmt.Sprintf("%s: Feld %s fehlt; Merge nicht möglich", id, field.name)}
		}
	}
	top := gitflow.Toplevel(repo)
	if top == "" {
		return UserError{fmt.Sprintf("%s: %s ist kein Git-Repository", id, repo)}
	}
	steps := acceptSteps(ticket)
	reviewHead := gitflow.Head(worktree)
	mergeGated := false
	url := prField(ticket, "url")
	if url == "" {
		for _, name := range []string{"pushed", "pr_merged"} {
			if value := acceptStepText(steps, name, "url"); value != "" {
				url = value
				break
			}
		}
	}
	prState := prField(ticket, "state")
	mergedProof := hasStep(steps, "pr_merged") || prState == "merged"
	branchLocal := gitflow.BranchExists(top, branch)
	if !branchLocal && url == "" && !mergedProof {
		return UserError{fmt.Sprintf(
			"%s: Branch %s existiert nicht und kein PR ist gemergt; nichts abgenommen",
			id, branch)}
	}
	baseRef, err := gitflow.BaseRef(top, base)
	if err != nil {
		return gitflowError(err)
	}
	noChange := false
	if branchLocal && url == "" && !hasStep(steps, "pr_merged") && prState != "merged" {
		count, err := gitflow.CommitCount(top, baseRef, branch)
		if err != nil {
			return gitflowError(err)
		}
		noChange = count == 0
	}
	github := gitflow.GitHubRemote(top) != "" && gitflow.GhAuthenticated(top)
	prPath := url != "" || github
	if !prPath && prOnly && !noChange {
		return UserError{fmt.Sprintf(
			"%s: --pr-only braucht einen GitHub-Remote (origin) und eine "+
				"gh-Anmeldung (gh auth status)", id)}
	}

	// Abnahmekriterien: Beim ersten Anlauf müssen alle auf dem Review-HEAD
	// belegt sein. Ein wiederaufgenommener Anlauf (Schritte vorhanden) prüft
	// nicht erneut, weil Merge und Aufräumen den Worktree verändern.
	if !noChange && steps.Len() == 0 {
		card, err := evidence.Load(db, ticket)
		if err != nil {
			return err
		}
		if blocks := card.Blocks(false); len(blocks) > 0 {
			if !force {
				lines := make([]string, 0, len(blocks))
				for _, block := range blocks {
					lines = append(lines, "  - "+block.Text)
				}
				return UserError{fmt.Sprintf(
					"%s: Abnahme verweigert, Kriterien nicht belegt:\n%s\n"+
						"heddle show %s zeigt die Karte; --force --reason TEXT nimmt trotzdem ab",
					id, strings.Join(lines, "\n"), id)}
			}
			stageEvent(&events, "accept_forced", id, "mensch", short(reviewHead),
				evidence.Summary(blocks), forceReason)
			if err := commit(); err != nil {
				return ticketError(err)
			}
			fmt.Fprintf(env.Stderr, "%s: Abnahme erzwungen trotz: %s\n", id, evidence.Summary(blocks))
		}
	}

	if noChange {
		ended, err := acceptClean(ticket, top, branch, "if-present")
		if err != nil {
			return gitflowError(err)
		}
		acceptStep(ticket, steps, "cleaned")
		if err := commit(); err != nil {
			return ticketError(err)
		}
		ticket.Set("status", "done")
		ticket = withoutKey(ticket, "stall")
		ticket.Set("waiting", jsonv.Array{})
		ticket.Set("no_change", true)
		text := "ohne Änderung abgeschlossen: " + branch + " hat keine Commits über " + base
		if err := stageComment(ticket, "mensch", text, known, &events); err != nil {
			return err
		}
		stageEvent(&events, "accept_noop", id, "mensch", "", text, "")
		acceptStep(ticket, steps, "done")
		if err := commit(); err != nil {
			return ticketError(err)
		}
		suffix := ""
		if len(ended) > 0 {
			suffix = fmt.Sprintf("; %d Session(s) beendet", len(ended))
		}
		fmt.Fprintf(env.Stdout,
			"%s: ohne Änderung abgeschlossen; Worktree und Branch entfernt%s\n", id, suffix)
		return autostartUnblocked(db, id, env)
	}

	if prPath {
		var view gitflow.PRView
		var viewErr error
		alreadyMerged := hasStep(steps, "pr_merged") || prState == "merged"
		if !alreadyMerged && url != "" {
			// Vor jedem Push und vor dem Merge-Stand-Gate: GitHub kann den PR
			// bereits gemergt haben. Dann ist der alte Tree nicht maßgeblich.
			view, viewErr = gitflow.GhPRView(repo, url)
			if viewErr != nil {
				return gitflowError(viewErr)
			}
			if view.State == "MERGED" {
				alreadyMerged = true
			} else if view.State != "OPEN" {
				shown := view.State
				if shown == "" {
					shown = "unbekannt"
				}
				return UserError{fmt.Sprintf("%s: PR %s ist %s, nicht gemergt", id, url, shown)}
			}
		}
		if !alreadyMerged {
			if !branchLocal {
				return UserError{fmt.Sprintf(
					"%s: Branch %s existiert nicht und der PR ist nicht gemergt; nichts abgenommen",
					id, branch)}
			}
			if reviewHead == "" {
				return UserError{fmt.Sprintf(
					"%s: HEAD des Worktrees %s ist nicht lesbar; Urteil nicht prüfbar",
					id, worktree)}
			}
			verdict := objectOfField(ticket, "verdict")
			if !evidence.SameCode(worktree, objectText(verdict, "head"), reviewHead) {
				return UserError{fmt.Sprintf(
					"%s: Urteil gilt für HEAD %s, Worktree-HEAD ist %s; bitte erneut prüfen",
					id, short(objectText(verdict, "head")), short(reviewHead))}
			}
		}
		pushed := objectOfField(steps, "pushed")
		pushedValid := false
		if !alreadyMerged && pushed != nil && branchLocal {
			currentHead, err := gitflow.ResolveHead(top, branch, worktree)
			if err != nil {
				currentHead = ""
			}
			pushedValid = currentHead != "" && currentHead == objectText(pushed, "head")
		}
		if !alreadyMerged && !pushedValid {
			if !branchLocal {
				return UserError{fmt.Sprintf(
					"%s: Branch %s existiert nicht lokal; nichts gepusht", id, branch)}
			}
			localBase, err := syncBase(top, base)
			if err != nil {
				return gitflowError(err)
			}
			rev, err = acceptMergeGate(db, ticket, data, known, top, baseRef,
				reviewHead, rev, &events, env)
			if err != nil {
				return err
			}
			mergeGated = true
			remoteBase := gitflow.RemoteRef(top, "origin", base)
			if remoteBase == "" || remoteBase != localBase {
				if err := gitflow.Push(top, "origin", base); err != nil {
					return gitflowError(err)
				}
			}
			if err := gitflow.Push(top, "origin", branch); err != nil {
				return gitflowError(err)
			}
			if url == "" {
				url = gitflow.GhPRURL(repo, branch)
				if url == "" {
					body, err := prBody(db, ticket, branch)
					if err != nil {
						return err
					}
					url, err = gitflow.GhPRCreate(repo,
						id+": "+textField(ticket, "title"), body, base, branch)
					if err != nil {
						return gitflowError(err)
					}
				}
			}
			ticket.Set("pr", jsonv.New().Set("url", url).Set("state", "open"))
			if err := stageComment(ticket, "mensch", "PR geöffnet: "+url, known, &events); err != nil {
				return err
			}
			stageEvent(&events, "pr", id, "mensch", "", "PR geöffnet: "+url, "")
			pushedHead, _ := gitflow.ResolveHead(top, branch, worktree)
			pushedBase, err := gitflow.RevParse(top, baseRef)
			if err != nil {
				return gitflowError(err)
			}
			step := acceptStep(ticket, steps, "pushed")
			step.Set("base", pushedBase)
			step.Set("head", pushedHead)
			step.Set("url", url)
			if err := commit(); err != nil {
				return ticketError(err)
			}
		}
		if prOnly {
			if alreadyMerged {
				fmt.Fprintf(env.Stdout, "%s: PR ist bereits gemergt: %s\n", id, url)
			} else {
				fmt.Fprintf(env.Stdout, "%s: PR geöffnet: %s\n", id, url)
			}
			return nil
		}

		mergedCommit := ""
		if !hasStep(steps, "pr_merged") {
			if url == "" {
				return UserError{fmt.Sprintf("%s: keine PR-URL für den Merge-Nachweis", id)}
			}
			if viewErr != nil {
				return gitflowError(viewErr)
			}
			if view.State == "" {
				view, err = gitflow.GhPRView(repo, url)
				if err != nil {
					return gitflowError(err)
				}
			}
			switch view.State {
			case "MERGED":
				mergedCommit = view.Commit
				if mergedCommit == "" {
					mergedCommit = prField(ticket, "commit")
				}
				if _, err := syncBase(top, base); err != nil {
					return gitflowError(err)
				}
			case "OPEN":
				if _, err := syncBase(top, base); err != nil {
					return gitflowError(err)
				}
				if !mergeGated {
					rev, err = acceptMergeGate(db, ticket, data, known, top, baseRef,
						reviewHead, rev, &events, env)
					if err != nil {
						return err
					}
					mergeGated = true
				}
				if err := gitflow.GhPRMerge(repo, url); err != nil {
					prFailure(ticket, err.Error(), url, known, &events)
					if err := commit(); err != nil {
						return ticketError(err)
					}
					return gitflowError(err)
				}
				view, err = gitflow.GhPRView(repo, url)
				if err != nil {
					return gitflowError(err)
				}
				if view.State != "MERGED" {
					return UserError{fmt.Sprintf("%s: PR %s ist %s, nicht gemergt",
						id, url, view.State)}
				}
				mergedCommit = view.Commit
				if mergedCommit == "" {
					mergedCommit = prField(ticket, "commit")
				}
				if _, err := syncBase(top, base); err != nil {
					return gitflowError(err)
				}
			default:
				return UserError{fmt.Sprintf("%s: PR %s ist %s, nicht gemergt",
					id, url, view.State)}
			}
			report := preview.CheckMods(top)
			if !report.OK {
				// Nur den von GitHub gemeldeten Merge-Commit revertieren. Fehlt
				// er, wäre jede Ersatzwahl ein fremder Commit: abbrechen.
				if mergedCommit == "" {
					return UserError{fmt.Sprintf(
						"%s: herdr-app check rot; GitHub meldet keinen Merge-Commit — "+
							"kein Revert, heddle accept erneut ausführen", id)}
				}
				if !gitflow.IsAncestor(top, mergedCommit, "HEAD") {
					return UserError{fmt.Sprintf(
						"%s: herdr-app check rot; Merge-Commit %s ist lokal nicht "+
							"erreichbar — kein Revert, heddle accept erneut ausführen", id, mergedCommit)}
				}
				if _, err := gitflow.Revert(top, mergedCommit); err != nil {
					return gitflowError(err)
				}
				if err := gitflow.Push(top, "origin", base); err != nil {
					return gitflowError(err)
				}
				acceptCheckFailed(ticket, report, known, &events)
				if err := commit(); err != nil {
					return ticketError(err)
				}
				return UserError{fmt.Sprintf(
					"%s: herdr-app check rot; Merge %s als Revert nach origin/%s gepusht",
					id, short(mergedCommit), base)}
			}
			markPRMerged(ticket, url, mergedCommit, known, &events)
			step := acceptStep(ticket, steps, "pr_merged")
			step.Set("url", url)
			step.Set("commit", mergedCommit)
			if err := commit(); err != nil {
				return ticketError(err)
			}
		} else {
			step := objectOfField(steps, "pr_merged")
			mergedCommit = objectText(step, "commit")
			if mergedCommit == "" {
				mergedCommit = prField(ticket, "commit")
			}
			if value := objectText(step, "url"); value != "" {
				url = value
			}
		}

		ended := []string{}
		if !hasStep(steps, "cleaned") {
			ended, err = acceptClean(ticket, top, branch, "always")
			if err != nil {
				prCleanupFailure(ticket, err.Error(), url, known, &events)
				if err := commit(); err != nil {
					return ticketError(err)
				}
				return gitflowError(err)
			}
			acceptStep(ticket, steps, "cleaned")
			if err := commit(); err != nil {
				return ticketError(err)
			}
		}
		if !hasStep(steps, "done") {
			view, err = gitflow.GhPRView(repo, url)
			if err != nil {
				return UserError{fmt.Sprintf(
					"%s: Merge-Nachweis von GitHub für %s fehlt: %s", id, url, err)}
			}
			if view.State != "MERGED" {
				return UserError{fmt.Sprintf(
					"%s: Merge-Nachweis von GitHub für %s fehlt (State %s)",
					id, url, view.State)}
			}
			number := view.Number
			if mergedCommit == "" {
				mergedCommit = view.Commit
			}
			if mergedCommit == "" {
				mergedCommit = prField(ticket, "commit")
			}
			ticket.Set("status", "done")
			ticket = withoutKey(ticket, "stall")
			ticket = withoutKey(ticket, "no_change")
			ticket.Set("waiting", jsonv.Array{})
			stageEvent(&events, "accept", id, "mensch", "",
				branch+" → "+base+" via PR "+url+" @ "+short(mergedCommit), "")
			acceptStep(ticket, steps, "done")
			if err := commit(); err != nil {
				return ticketError(err)
			}
			hintWakes, err := wakeHintsAfterCommit(db, ticket, data, rev)
			if err != nil {
				return ticketError(err)
			}
			target := "PR " + url
			if number != nil {
				target = fmt.Sprintf("PR #%d (%s)", *number, url)
			}
			suffix := ""
			if len(ended) > 0 {
				suffix = fmt.Sprintf("; %d Session(s) beendet", len(ended))
			}
			fmt.Fprintf(env.Stdout,
				"%s: angenommen, %s über %s in %s gemergt (%s); Worktree und Branch entfernt%s\n",
				id, branch, target, base, short(mergedCommit), suffix)
			printWakeResults(env, hintWakes)
		}
		return autostartUnblocked(db, id, env)
	}

	// Lokaler Weg ohne PR.
	merged := acceptStepText(steps, "merged", "commit")
	if !hasStep(steps, "merged") {
		if reviewHead == "" {
			return UserError{fmt.Sprintf(
				"%s: HEAD des Worktrees %s ist nicht lesbar; Urteil nicht prüfbar",
				id, worktree)}
		}
		verdict := objectOfField(ticket, "verdict")
		if !evidence.SameCode(worktree, objectText(verdict, "head"), reviewHead) {
			return UserError{fmt.Sprintf(
				"%s: Urteil gilt für HEAD %s, Worktree-HEAD ist %s; bitte erneut prüfen",
				id, short(objectText(verdict, "head")), short(reviewHead))}
		}
		here := gitflow.Branch(top)
		if here != base {
			return UserError{fmt.Sprintf(
				"%s: Haupt-Checkout %s steht auf %s, nicht auf %s; bitte auf %s wechseln",
				id, top, here, base, base)}
		}
		if gitflow.Dirty(top) != "" {
			overlap := intersection(gitflow.PendingPaths(top),
				mustDiffPaths(top, base, branch))
			sort.Strings(overlap)
			if len(overlap) > 0 {
				return UserError{fmt.Sprintf(
					"%s: Haupt-Checkout %s ist nicht sauber: uncommittete Änderungen "+
						"an Dateien, die %s ändert:\n- %s",
					id, top, branch, strings.Join(overlap, "\n- "))}
			}
		}
		before := gitflow.Head(top)
		expected := objectText(objectOfField(ticket, "merge"), "tree")
		if expected != "" && gitflow.BranchExists(top, branch) &&
			gitflow.IsAncestor(top, branch, base) && treeSHA(top, base) == expected {
			merged = gitflow.Head(top)
			acceptStep(ticket, steps, "merged").Set("commit", merged)
			if err := commit(); err != nil {
				return ticketError(err)
			}
		} else {
			tree, conflictFiles, err := mergeState(top, baseRef, branch)
			if err != nil {
				return asUserError(err)
			}
			kept := false
			var text string
			if len(conflictFiles) > 0 || expected == "" || tree != expected {
				var wecken func(*store.Tx) ([]wake.Result, error)
				var mergeRecordObj *jsonv.Object
				mergeRecordObj, text, wecken, kept, err = acceptMergeChanged(
					db, ticket, data, known, top, baseRef, reviewHead, &events)
				if err != nil {
					return err
				}
				_ = mergeRecordObj
				if err := commit(); err != nil {
					return ticketError(err)
				}
				if kept {
					fmt.Fprintf(env.Stdout, "%s: %s\n", id, text)
					expected = tree
				} else if wecken != nil {
					rev, err = runAfterCommit(db, ticket, rev, func(tx *store.Tx) error {
						_, err := wecken(tx)
						return err
					})
					if err != nil {
						return ticketError(err)
					}
				}
			}
			if !kept && (len(conflictFiles) > 0 || expected == "" || tree != expected) {
				return UserError{fmt.Sprintf(
					"%s: Merge-Stand mit %s weicht vom geprüften Tree %s ab (jetzt %s); "+
						"nicht abgenommen. %s",
					id, baseRef, short(expected), short(tree), text)}
			}
			merged, err = gitflow.MergeNoFF(top, branch,
				"Merge "+branch+": "+textField(ticket, "title"))
			if err != nil {
				return gitflowError(err)
			}
			if treeSHA(top, base) != expected {
				_, _ = gitflow.ResetKeep(top, before)
				return UserError{fmt.Sprintf(
					"%s: der gemergte Tree auf %s weicht vom geprüften merge_tree %s ab; "+
						"Merge auf %s zurückgesetzt", id, base, short(expected), short(before))}
			}
			report := preview.CheckMods(top)
			if !report.OK {
				_, _ = gitflow.ResetKeep(top, before)
				acceptCheckFailed(ticket, report, known, &events)
				if err := commit(); err != nil {
					return ticketError(err)
				}
				return UserError{fmt.Sprintf(
					"%s: herdr-app check rot; Merge auf %s zurückgesetzt", id, short(before))}
			}
			acceptStep(ticket, steps, "merged").Set("commit", merged)
			if err := commit(); err != nil {
				return ticketError(err)
			}
		}
	}

	ended := []string{}
	if !hasStep(steps, "cleaned") {
		ended, err = acceptClean(ticket, top, branch, "if-present")
		if err != nil {
			return gitflowError(err)
		}
		acceptStep(ticket, steps, "cleaned")
		if err := commit(); err != nil {
			return ticketError(err)
		}
	}
	if !hasStep(steps, "done") {
		ticket.Set("status", "done")
		ticket = withoutKey(ticket, "stall")
		ticket = withoutKey(ticket, "no_change")
		ticket.Set("waiting", jsonv.Array{})
		stageEvent(&events, "accept", id, "mensch", "",
			branch+" → "+base+" @ "+short(merged), "")
		acceptStep(ticket, steps, "done")
		if err := commit(); err != nil {
			return ticketError(err)
		}
		hintWakes, err := wakeHintsAfterCommit(db, ticket, data, rev)
		if err != nil {
			return ticketError(err)
		}
		suffix := ""
		if len(ended) > 0 {
			suffix = fmt.Sprintf("; %d Session(s) beendet", len(ended))
		}
		fmt.Fprintf(env.Stdout,
			"%s: angenommen, %s in %s gemergt (%s); Worktree und Branch entfernt%s\n",
			id, branch, base, short(merged), suffix)
		printWakeResults(env, hintWakes)
		issue := objectOfField(ticket, "issue")
		if issue != nil {
			if number, ok := issue.Get("number"); ok && isSet(number) {
				fmt.Fprintf(env.Stdout,
					"Issue #%s bleibt offen: kein PR-Merge ohne GitHub-Remote/gh\n",
					mustScalar(number))
			}
		}
	}
	return autostartUnblocked(db, id, env)
}

// autostartUnblocked entspricht `_autostart(_unblocked_by(id))`.
func autostartUnblocked(db *store.DB, id string, env Env) error {
	ids, err := unblockedBy(db, id)
	if err != nil {
		return ticketError(err)
	}
	return autostart(db, ids, env)
}

// prField entspricht `(ticket.get("pr") or {}).get(key) or ""`.
func prField(ticket *jsonv.Object, key string) string {
	return objectText(objectOfField(ticket, "pr"), key)
}

// objectOfField entspricht `ticket.get(key)`, wenn es ein Objekt ist.
func objectOfField(ticket *jsonv.Object, key string) *jsonv.Object {
	value, _ := ticket.Get(key)
	object, _ := value.(*jsonv.Object)
	return object
}

// acceptSteps liefert das `accept`-Objekt des Tickets und legt es bei Bedarf an.
func acceptSteps(ticket *jsonv.Object) *jsonv.Object {
	accept := objectOfField(ticket, "accept")
	if accept == nil {
		accept = jsonv.New()
		ticket.Set("accept", accept)
	}
	steps := objectOfField(accept, "steps")
	if steps == nil {
		steps = jsonv.New()
		accept.Set("steps", steps)
	}
	return steps
}

// acceptStep vermerkt einen erfolgreich erledigten Schritt mit Zeitstempel.
func acceptStep(ticket *jsonv.Object, steps *jsonv.Object, name string) *jsonv.Object {
	at, _ := clock.NowMS()
	step := jsonv.New().Set("at", at)
	steps.Set(name, step)
	return step
}

func hasStep(steps *jsonv.Object, name string) bool {
	return objectOfField(steps, name) != nil
}

func acceptStepText(steps *jsonv.Object, name, key string) string {
	return objectText(objectOfField(steps, name), key)
}

// syncBase holt origin und liefert die aktualisierte Basis.
func syncBase(top, base string) (string, error) {
	if err := gitflow.Fetch(top, "origin"); err != nil {
		return "", err
	}
	remote := gitflow.RemoteRef(top, "origin", base)
	if remote == "" {
		return gitflow.Head(top), nil
	}
	local := gitflow.Head(top)
	if remote == local {
		return local, nil
	}
	if gitflow.IsAncestor(top, local, remote) {
		if err := gitflow.MergeFFOnly(top, "origin/"+base); err != nil {
			return "", err
		}
		return gitflow.Head(top), nil
	}
	paths, err := gitflow.DiffRangePaths(top, remote, local)
	if err != nil {
		return "", err
	}
	foreign := []string{}
	for _, path := range paths {
		if !gitflow.IsHeddlePath(path) {
			foreign = append(foreign, path)
		}
	}
	if len(foreign) > 0 {
		return "", &gitflow.Error{Msg: base + ": fremde lokale Commits über origin/" +
			base + "; nichts gepusht. Nur Commits unter " +
			strings.Join(gitflow.FabPaths, ", ") +
			" werden automatisch rebased:\n- " + strings.Join(foreign, "\n- ")}
	}
	if err := gitflow.Rebase(top, "origin/"+base); err != nil {
		return "", err
	}
	return gitflow.Head(top), nil
}

// acceptClean räumt Branch, Worktree und Vorschau des Tickets ab und beendet
// dessen Sessions.
func acceptClean(ticket *jsonv.Object, top, branch, remote string) ([]string, error) {
	id := textField(ticket, "id")
	if remote == "always" || (remote == "if-present" &&
		gitflow.RemoteRef(top, "origin", branch) != "") {
		if err := gitflow.PushDelete(top, "origin", branch); err != nil {
			return nil, err
		}
	}
	ended, err := endSessions(ticket)
	if err != nil {
		return nil, err
	}
	if err := gitflow.RemoveWorktree(top, textField(ticket, "worktree")); err != nil {
		return nil, err
	}
	if gitflow.BranchExists(top, branch) {
		if err := gitflow.DeleteBranch(top, branch); err != nil {
			return nil, err
		}
	}
	stopPreview(id)
	return ended, nil
}

// stopPreview beendet die laufende Vorschau des Tickets, falls es eine gibt.
func stopPreview(ticketID string) {
	if dirExists(preview.Root(ticketID)) {
		_, _ = preview.Stop(ticketID)
	}
}

// acceptCheckFailed hält einen roten Prüflauf am Ticket fest: Kommentar an den
// Menschen, Weckereignis an den Zuständigen.
func acceptCheckFailed(ticket *jsonv.Object, report preview.ModReport,
	known map[string]bool, events *[]ticketEvent) {
	id := textField(ticket, "id")
	output := report.Output
	waitingRaw, hadWaiting := ticket.Get("waiting")
	stallRaw, hadStall := ticket.Get("stall")
	_ = stageComment(ticket, "mensch",
		"herdr-app check rot — Merge zurückgesetzt:\n"+output, known, events)
	// waiting und stall werden nach dem Kommentar wiederhergestellt.
	if hadWaiting {
		ticket.Set("waiting", waitingRaw)
	}
	if hadStall {
		ticket.Set("stall", stallRaw)
	} else {
		*ticket = *withoutKey(ticket, "stall")
	}
	target := textField(ticket, "assignee")
	if target == "" {
		target = "orchestrator"
	}
	reason := output
	if len(reason) > 1500 {
		reason = prefixBytes(reason, 1500) + "…"
	}
	stageEvent(events, "wake", id, "mensch", target, "rücksetzen: check rot", reason)
}

// prBody baut den PR-Text aus den Ereignissen des Tickets.
func prBody(db *store.DB, ticket *jsonv.Object, branch string) (string, error) {
	id := textField(ticket, "id")
	rows, err := db.EventRows()
	if err != nil {
		return "", err
	}
	summary := ""
	for _, row := range rows {
		if eventField(row.Ticket) == id && eventField(row.Kind) == "handover" {
			summary = strings.TrimSpace(eventField(row.Text))
		}
	}
	if summary == "" {
		summary = "Ticket " + id + ": " + textField(ticket, "title")
	}
	checks := objectOfField(ticket, "checks")
	verdict := objectOfField(ticket, "verdict")
	state := objectText(checks, "state")
	if state == "" {
		state = "—"
	}
	verdictState := objectText(verdict, "state")
	if verdictState == "" {
		verdictState = "—"
	}
	by := objectText(verdict, "by")
	if by == "" {
		by = "—"
	}
	verdictSummary := strings.TrimSpace(objectText(verdict, "summary"))
	if verdictSummary == "" {
		verdictSummary = "—"
	}
	lines := []string{
		summary,
		"",
		"## Checks",
		"- " + state + " (HEAD " + short(objectText(checks, "head")) + ")",
		"",
		"## Urteil",
		"- " + verdictState + " von " + by + ": " + verdictSummary + " " +
			"(HEAD " + short(objectText(verdict, "head")) + ")",
		"",
		"Ticket: " + id + " (heddle show " + id + ")",
		"Branch: " + branch + " → " + textField(ticket, "base"),
	}
	issue := objectOfField(ticket, "issue")
	if issue != nil {
		if number, ok := issue.Get("number"); ok && isSet(number) {
			lines = append(lines, "", "Closes #"+mustScalar(number))
		}
	}
	return strings.Join(lines, "\n"), nil
}

// markPRMerged vermerkt den gemergten PR am Ticket und kommentiert ihn.
func markPRMerged(ticket *jsonv.Object, url, merged string,
	known map[string]bool, events *[]ticketEvent) {
	id := textField(ticket, "id")
	ticket.Set("pr", jsonv.New().Set("url", url).Set("state", "merged").
		Set("commit", merged))
	_ = stageComment(ticket, "mensch", "PR gemergt: "+url, known, events)
	stageEvent(events, "pr", id, "mensch", "", "PR gemergt: "+url, "")
}

// prFailure vermerkt einen fehlgeschlagenen PR-Merge am Ticket.
func prFailure(ticket *jsonv.Object, reason, url string,
	known map[string]bool, events *[]ticketEvent) {
	reason = strings.TrimSpace(reason)
	prefix := "PR-Merge ist fehlgeschlagen: "
	reason = strings.TrimPrefix(reason, prefix)
	text := "PR-Merge fehlgeschlagen: " + reason + " — PR: " + url
	id := textField(ticket, "id")
	ticket.Set("pr", jsonv.New().Set("url", url).Set("state", "open"))
	_ = stageComment(ticket, "mensch", text, known, events)
	stageEvent(events, "pr", id, "mensch", "", text, "")
}

// prCleanupFailure vermerkt einen gemergten PR, dessen Aufräumen unvollständig blieb.
func prCleanupFailure(ticket *jsonv.Object, reason, url string,
	known map[string]bool, events *[]ticketEvent) {
	text := "PR gemergt, Aufräumen unvollständig: " + strings.TrimSpace(reason) +
		" — PR: " + url + "; heddle accept erneut ausführen"
	id := textField(ticket, "id")
	current := objectOfField(ticket, "pr")
	pr := jsonv.New()
	if current != nil {
		for _, key := range current.Keys() {
			value, _ := current.Get(key)
			pr.Set(key, value)
		}
	}
	pr.Set("url", url)
	pr.Set("state", "merged")
	ticket.Set("pr", pr)
	_ = stageComment(ticket, "mensch", text, known, events)
	stageEvent(events, "pr", id, "mensch", "", text, "")
}

// acceptMergeGate vergleicht den Merge-Stand mit dem geprüften Tree und stößt
// bei Abweichung die erneute Abnahme an.
func acceptMergeGate(db *store.DB, ticket *jsonv.Object, data *roster.Data,
	known map[string]bool, top, ref, reviewHead, rev string,
	events *[]ticketEvent, env Env) (string, error) {
	id := textField(ticket, "id")
	expected := objectText(objectOfField(ticket, "merge"), "tree")
	tree, conflictFiles, err := mergeState(top, ref, textField(ticket, "branch"))
	if err != nil {
		return "", asUserError(err)
	}
	if len(conflictFiles) > 0 || expected == "" || tree != expected {
		_, text, wecken, kept, err := acceptMergeChanged(db, ticket, data,
			known, top, ref, reviewHead, events)
		if err != nil {
			return "", err
		}
		rev, err = commitTicketEvents(db, ticket, rev, events)
		if err != nil {
			return "", ticketError(err)
		}
		if kept {
			fmt.Fprintf(env.Stdout, "%s: %s\n", id, text)
			return rev, nil
		}
		if wecken != nil {
			rev, err = runAfterCommit(db, ticket, rev, func(tx *store.Tx) error {
				_, err := wecken(tx)
				return err
			})
			if err != nil {
				return "", ticketError(err)
			}
		}
		return "", UserError{fmt.Sprintf(
			"%s: Merge-Stand mit %s weicht vom geprüften Tree %s ab (jetzt %s); "+
				"nichts gepusht, nicht abgenommen. %s",
			id, ref, short(expected), short(tree), text)}
	}
	return rev, nil
}

// acceptMergeChanged prüft eine geänderte Basis erneut und entscheidet, ob das
// Urteil gültig bleibt oder das Ticket zurückgeht.
func acceptMergeChanged(db *store.DB, ticket *jsonv.Object, data *roster.Data,
	known map[string]bool, top, ref, head string, events *[]ticketEvent) (
	*jsonv.Object, string, func(*store.Tx) ([]wake.Result, error), bool, error) {
	id := textField(ticket, "id")
	base := textField(ticket, "base")
	branch := textField(ticket, "branch")
	tree, files, err := mergeState(top, ref, branch)
	if err != nil {
		return nil, "", nil, false, asUserError(err)
	}
	unrelated, hasUnrelated := unrelatedBaseChange(ticket, top, ref, head)
	var merge *jsonv.Object
	var report pipeline.Result
	haveReport := false
	if len(files) == 0 && hasUnrelated {
		shell := shellFor(ticket)
		report, err = verifyMergeState(db, shell, ref, tree)
		if err != nil {
			return nil, "", nil, false, asUserError(err)
		}
		haveReport = true
		merge, err = mergeRecord(shell, ref, tree, head, report)
		if err != nil {
			return nil, "", nil, false, err
		}
		if report.State == "pass" {
			ticket.Set("merge", merge)
			shown := strings.Join(firstN(unrelated, 5), ", ")
			if len(unrelated) > 5 {
				shown += " …"
			}
			text := "Merge-Stand mit " + base + " hat sich geändert (Tree " +
				short(tree) + "), aber nur in Dateien, die " + id +
				" nicht berührt (" + shown + "). Neu geprüft und grün; das Urteil bleibt gültig."
			if err := stageComment(ticket, "mensch", text, known, events); err != nil {
				return nil, "", nil, false, err
			}
			return merge, text, nil, true, nil
		}
	}
	dropReview(ticket)
	if len(files) > 0 {
		*ticket = *withoutKey(ticket, "merge")
		text, err := wake.ConflictText(ticket, base, files)
		if err != nil {
			return nil, "", nil, false, err
		}
		text += "\nDas bisherige Urteil wird verworfen."
		if err := stageComment(ticket, "mensch", text, known, events); err != nil {
			return nil, "", nil, false, err
		}
		assignee := textField(ticket, "assignee")
		var wecken func(*store.Tx) ([]wake.Result, error)
		if assignee != "" {
			wecken = func(tx *store.Tx) ([]wake.Result, error) {
				return wake.Process(db, tx, ticket, []string{assignee}, "mensch", text,
					data, wake.Options{MessageFor: func(name string) (string, error) {
						return wake.ConflictWakeText(ticket, base, files)
					}})
			}
		}
		return nil, text, wecken, false, nil
	}
	if !hasUnrelated {
		shell := shellFor(ticket)
		report, err = verifyMergeState(db, shell, ref, tree)
		if err != nil {
			return nil, "", nil, false, asUserError(err)
		}
		haveReport = true
		merge, err = mergeRecord(shell, ref, tree, head, report)
		if err != nil {
			return nil, "", nil, false, err
		}
	}
	_ = haveReport
	ticket.Set("merge", merge)
	if report.State != "pass" {
		assignee := textField(ticket, "assignee")
		text := mergeRedText(ticket, base, ref, head, tree, report) +
			"\nDas bisherige Urteil wird verworfen."
		if err := stageComment(ticket, "mensch", text, known, events); err != nil {
			return nil, "", nil, false, err
		}
		var wecken func(*store.Tx) ([]wake.Result, error)
		if assignee != "" {
			wecken = func(tx *store.Tx) ([]wake.Result, error) {
				headText := report.Tail
				if len(headText) > 300 {
					headText = prefixRunes(headText, 300)
				}
				return wake.Process(db, tx, ticket, []string{assignee}, "mensch", text,
					data, wake.Options{MessageFor: func(name string) (string, error) {
						return "Ticket " + id + " „" + textField(ticket, "title") +
							"“: Der Merge-Stand mit " + base + " ist rot (Tree " +
							short(tree) + "). " + headText +
							" Bitte den Branch aktualisieren, `heddle verify " + id +
							"` und erneut `heddle handover " + id + "`.", nil
					}})
			}
		}
		return merge, text, wecken, false, nil
	}
	reviewer := ticketReviewer(ticket, data)
	text := "Merge-Stand mit " + base + " hat sich geändert: Tree " + short(tree) +
		" (" + ref + " @ " + short(head) + ") wurde neu geprüft und ist grün. " +
		"Das bisherige Urteil wird verworfen"
	if reviewer != "" {
		text += ". @" + reviewer + " bitte auf diesem Stand neu bewerten."
	} else {
		text += "."
	}
	if err := stageComment(ticket, "mensch", text, known, events); err != nil {
		return nil, "", nil, false, err
	}
	var wecken func(*store.Tx) ([]wake.Result, error)
	if reviewer != "" {
		wecken = func(tx *store.Tx) ([]wake.Result, error) {
			return wake.Process(db, tx, ticket, []string{reviewer}, "mensch", text,
				data, wake.Options{MessageFor: func(name string) (string, error) {
					return "Ticket " + id + " „" + textField(ticket, "title") +
						"“: Der Merge-Stand mit " + base + " hat sich nach dem Urteil " +
						"geändert (neuer Tree " + short(tree) + ", Branch-HEAD " +
						short(head) + "). Checks darauf sind grün. Bitte lies `heddle show " +
						id + "`, prüfe den neuen Stand und gib mit `heddle verdict " + id +
						" pass --from " + name + "` ein neues Urteil ab.", nil
				}})
		}
	}
	return merge, text, wecken, false, nil
}

// dropReview setzt das Ticket auf doing zurück und räumt Stillstandsmarken ab.
func dropReview(ticket *jsonv.Object) {
	ticket.Set("status", "doing")
	*ticket = *withoutKey(ticket, "stall")
	waiting := ticketStringArray(ticket, "waiting")
	kept := []string{}
	for _, name := range waiting {
		if strings.ToLower(name) != "mensch" {
			kept = append(kept, name)
		}
	}
	ticket.Set("waiting", ticketStringList(kept))
	*ticket = *withoutKey(ticket, "verdict")
}

// unrelatedBaseChange meldet die Basisdateien, wenn sich nur die Basis
// unabhängig geändert hat.
func unrelatedBaseChange(ticket *jsonv.Object, repo, ref, head string) ([]string, bool) {
	merge := objectOfField(ticket, "merge")
	oldBase := objectText(merge, "base")
	checked := objectText(merge, "branch")
	if oldBase == "" || checked == "" || head == "" {
		return nil, false
	}
	if !(strings.HasPrefix(checked, head) || strings.HasPrefix(head, checked)) {
		return nil, false
	}
	newBase, err := gitflow.RevParse(repo, ref)
	if err != nil {
		return nil, false
	}
	baseFiles, err := gitflow.DiffRangePaths(repo, oldBase, newBase)
	if err != nil {
		return nil, false
	}
	fork, err := gitflow.MergeBase(repo, newBase, textField(ticket, "branch"))
	if err != nil {
		return nil, false
	}
	ownFiles, err := gitflow.DiffRangePaths(repo, fork, textField(ticket, "branch"))
	if err != nil {
		return nil, false
	}
	if len(baseFiles) == 0 {
		return nil, false
	}
	for _, path := range baseFiles {
		if containsEqual(ownFiles, path) {
			return nil, false
		}
	}
	return baseFiles, true
}

// ticketReviewer liefert den Prüfer des Ticket-Teams, sonst den Standardprüfer.
func ticketReviewer(ticket *jsonv.Object, data *roster.Data) string {
	name := ""
	if team, ok, err := wake.TeamForTicket(data, ticket); err == nil && ok {
		name = strings.TrimSpace(team.Reviewer)
	}
	if name == "" {
		name = strings.TrimSpace(rosterString(data.Root(), "reviewer"))
	}
	return name
}

// hintRE erkennt Hinweiszeilen des Prüfers.
var hintRE = regexp.MustCompile(`(?i)^\s*hinweis\b`)

// reviewerHints sammelt die Hinweiszeilen des Prüfers aus den Kommentaren.
func reviewerHints(ticket *jsonv.Object, data *roster.Data) []string {
	reviewer := strings.ToLower(ticketReviewer(ticket, data))
	if reviewer == "" {
		return nil
	}
	hints := []string{}
	raw, _ := ticket.Get("comments")
	list, _ := raw.(jsonv.Array)
	for _, value := range list {
		comment, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		author := strings.ToLower(objectText(comment, "author"))
		if author != reviewer {
			continue
		}
		text := objectText(comment, "text")
		if hintRE.MatchString(text) {
			hints = append(hints, strings.TrimSpace(text))
		}
	}
	return hints
}

// wakeHintsAfterCommit weckt den Prüfer nach dem Commit, wenn Hinweise offen sind.
func wakeHintsAfterCommit(db *store.DB, ticket *jsonv.Object, data *roster.Data,
	rev string) ([]wake.Result, error) {
	hints := reviewerHints(ticket, data)
	if len(hints) == 0 {
		return nil, nil
	}
	listed := ""
	for index, hint := range hints {
		if index > 0 {
			listed += "\n"
		}
		listed += "- " + hint
	}
	id := textField(ticket, "id")
	var results []wake.Result
	_, err := runAfterCommit(db, ticket, rev, func(tx *store.Tx) error {
		value, err := wake.Process(db, tx, ticket, []string{"orchestrator"}, "heddle",
			listed, data, wake.Options{AllowClosed: true,
				MessageFor: func(name string) (string, error) {
					return "Ticket " + id + " „" + textField(ticket, "title") +
						"“ wurde angenommen und hat " + fmt.Sprintf("%d", len(hints)) +
						" nicht blockierende Prüfer-Hinweis(e):\n" + listed +
						"\nLege dafür genau ein Backlog-Ticket an (Status todo, nicht " +
						"dispatchen), verweise auf " + id + " und trage die neue ID dort " +
						"als Kommentar ein (Abschnitt „Prüfer-Hinweise nach Abnahme“ im " +
						"Orchestrator-Prompt).", nil
				}})
		results = value
		return err
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// shellFor baut die Felder, die verifyMergeState/mergeRecord lesen.
func shellFor(ticket *jsonv.Object) *ticketShell {
	return &ticketShell{
		ticket:   ticket,
		id:       textField(ticket, "id"),
		worktree: textField(ticket, "worktree"),
		repo:     textField(ticket, "repo"),
		assignee: textField(ticket, "assignee"),
	}
}

// treeSHA liefert den Tree-Hash zu einer Referenz oder "" bei Fehler.
func treeSHA(repo, ref string) string {
	out, code := gitText(repo, "rev-parse", "--verify", ref+"^{tree}")
	if code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

// mustDiffPaths liefert diffPaths ohne Fehler; für die Überschneidungsprüfung.
func mustDiffPaths(repo, base, branch string) []string {
	paths, err := diffPaths(repo, base, branch)
	if err != nil {
		return nil
	}
	return paths
}

// intersection entspricht `set(a) & set(b)`.
func intersection(left, right []string) []string {
	found := []string{}
	for _, item := range left {
		if containsEqual(right, item) && !containsEqual(found, item) {
			found = append(found, item)
		}
	}
	return found
}

func firstN(items []string, count int) []string {
	if len(items) <= count {
		return items
	}
	return items[:count]
}

// prefixBytes schneidet auf höchstens n Bytes.
func prefixBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

// eventField entspricht `row.get(feld) or ""` für Ereignisspalten.
func eventField(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

// mustScalar liefert den Text eines einfachen Werts.
func mustScalar(value any) string {
	text, _ := scalarText(value)
	return text
}

// rosterString liest ein Textfeld; fehlt es, kommt "".
func rosterString(root *roster.Object, key string) string {
	if root == nil {
		return ""
	}
	value := root.GetOr(key)
	if value.Kind != jsonv.StringKind {
		return ""
	}
	return value.Text
}
