// Vorschau starten und fotografieren: eigenes Home, eigene Datenbank,
// Demo-Daten und ein eigener Core.
package preview

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/proc"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/toolpath"
)

const (
	pollTimeout  = 0.25
	startTimeout = 30.0
)

// Start legt Home, Datenbank und Demo-Daten an und startet den Core der
// Vorschau.
func Start(db *store.DB, ticket *jsonv.Object, page string) (State, error) {
	ticketID := jsonvText(valueOf(ticket, "id"))
	if !supportedPlatform() {
		return nil, fmt.Errorf(
			"%s: Vorschau wird unter Windows nicht unterstützt (braucht ps/lsof und Prozessgruppen)", ticketID)
	}
	worktree := jsonvText(valueOf(ticket, "worktree"))
	if worktree == "" || !isDir(worktree) {
		shown := worktree
		if shown == "" {
			shown = "kein Pfad"
		}
		return nil, fmt.Errorf(
			"%s: Worktree fehlt (%s); heddle dispatch legt ihn an", ticketID, shown)
	}
	if LoadState(ticketID) != nil {
		if _, err := Stop(ticketID); err != nil {
			return nil, err
		}
	} else if isDir(Root(ticketID)) {
		_ = os.RemoveAll(Root(ticketID))
	}
	base := Root(ticketID)
	marker, err := randomMarker(ticketID)
	if err != nil {
		return nil, err
	}
	startedAt, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	if page == "" {
		page = "board"
	}
	state := State{
		"ticket":      ticketID,
		"pid":         nil,
		"pgid":        nil,
		"started":     nil,
		"marker":      marker,
		"session":     SessionName(ticketID),
		"home":        Home(ticketID),
		"userhome":    filepath.Join(base, "userhome"),
		"heddle_home": HeddleHome(ticketID),
		"log":         filepath.Join(base, "app.log"),
		"page":        page,
		"started_at":  startedAt,
	}
	for _, folder := range []string{
		Home(ticketID),
		filepath.Join(Home(ticketID), "data"),
		HeddleHome(ticketID),
		filepath.Join(base, "userhome"),
		filepath.Join(base, "shots"),
	} {
		if err := os.MkdirAll(folder, 0o777); err != nil {
			return nil, err
		}
	}
	if err := copyWorktree(worktree, Home(ticketID)); err != nil {
		return nil, err
	}
	if err := seedWindow(state, page); err != nil {
		return nil, err
	}
	if err := seedConfig(db, state); err != nil {
		return nil, err
	}
	repo := ""
	if page == "knowledge" {
		if repo, err = seedKnowledgeRepo(state); err != nil {
			return nil, err
		}
	}
	if err := seedTicket(state, ticket, worktree, repo); err != nil {
		return nil, err
	}
	if err := seedMetrics(state); err != nil {
		return nil, err
	}
	if err := seedPipelines(state); err != nil {
		return nil, err
	}
	if err := seedAlarm(state); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(jsonvText(state["log"]), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return nil, err
	}
	command := proc.Command(toolpath.Resolve(App))
	command.Dir = jsonvText(state["home"])
	command.Env = environment(state)
	command.Stdout = logFile
	command.Stderr = logFile
	proc.Detach(command)
	if err := command.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("%s", toolpath.NotFound(App))
	}
	logFile.Close()
	pid := command.Process.Pid
	state["pid"] = pid
	if group, ok := processGroup(pid); ok {
		state["pgid"] = group
	}
	released := false
	defer func() {
		if !released {
			_ = command.Process.Release()
		}
	}()
	for attempt := 0; attempt < 5; attempt++ {
		if started, ok := processStarted(pid); ok {
			state["started"] = started
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	started, _ := state["started"].(string)
	pgid, hasGroup := pidOf(state["pgid"])
	if started == "" || !hasGroup {
		signalGroup(pid, true)
		return nil, fmt.Errorf("%s: Identität der Vorschau nicht lesbar", ticketID)
	}
	_ = pgid
	if err := writeState(ticketID, state); err != nil {
		return nil, err
	}
	released = true
	_ = command.Process.Release()
	if err := waitReady(state, ticketID); err != nil {
		return nil, err
	}
	return state, nil
}

// randomMarker baut eine eindeutige Markierung aus Ticket, PID und Zufall.
func randomMarker(ticketID string) (string, error) {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d-%s", ticketID, os.Getpid(), hex.EncodeToString(buffer)), nil
}

// writeState schreibt den Zustand atomar nach preview.json.
func writeState(ticketID string, state State) error {
	path := StatePath(ticketID)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	object := jsonv.New()
	for _, key := range []string{
		"ticket", "pid", "pgid", "started", "marker", "session", "home",
		"userhome", "heddle_home", "log", "page", "started_at",
	} {
		if value, ok := state[key]; ok {
			object.Set(key, value)
		}
	}
	encoded, err := jsonv.MarshalCompact(object)
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, encoded, 0o666); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// waitReady wartet, bis der Vorschau-Core antwortet.
func waitReady(state State, ticketID string) error {
	env := environment(state)
	deadline := time.Now().Add(time.Duration(startTimeout * float64(time.Second)))
	for {
		code := -1
		failed := false
		command := proc.Command(toolpath.Resolve(App), "status")
		command.Dir = jsonvText(state["home"])
		command.Env = env
		var output bytes.Buffer
		command.Stdout = &output
		command.Stderr = &output
		if err := command.Start(); err != nil {
			return fmt.Errorf("%s", toolpath.NotFound(App))
		}
		done := make(chan error, 1)
		go func() { done <- command.Wait() }()
		select {
		case err := <-done:
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else if err == nil {
				code = 0
			}
		case <-time.After(10 * time.Second):
			_ = command.Process.Kill()
			<-done
			failed = true
		}
		if !failed && code == 0 {
			return nil
		}
		if !time.Now().Before(deadline) {
			if notice := terminate(state); notice != "" {
				fmt.Fprintf(os.Stderr, "%s: %s\n", ticketID, notice)
				_ = os.Remove(StatePath(ticketID))
			}
			return fmt.Errorf("%s: Vorschau-Core wurde in %d s nicht bereit",
				ticketID, int(startTimeout))
		}
		time.Sleep(time.Duration(pollTimeout * float64(time.Second)))
	}
}

// copyWorktree kopiert die Vorschau-relevanten Einträge ins Ziel.
func copyWorktree(worktree, target string) error {
	for _, name := range copyItems {
		source := filepath.Join(worktree, name)
		info, err := os.Stat(source)
		if err != nil {
			continue
		}
		destination := filepath.Join(target, name)
		if info.IsDir() {
			if err := copyTree(source, destination); err != nil {
				return err
			}
		} else if err := copyFile(source, destination, info); err != nil {
			return err
		}
	}
	return nil
}

// copyTree kopiert einen Ordner samt Inhalten ohne Symlink-Verfolgung.
func copyTree(source, target string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		sourcePath := filepath.Join(source, entry.Name())
		targetPath := filepath.Join(target, entry.Name())
		entryInfo, err := os.Stat(sourcePath)
		if err != nil {
			return err
		}
		if entryInfo.IsDir() {
			if err := copyTree(sourcePath, targetPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(sourcePath, targetPath, entryInfo); err != nil {
			return err
		}
	}
	return os.Chtimes(target, info.ModTime(), info.ModTime())
}

// copyFile kopiert eine Datei samt Zeitstempel.
func copyFile(source, target string, info os.FileInfo) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return os.Chtimes(target, info.ModTime(), info.ModTime())
}

// seedWindow legt die Startseite in shared.json an, falls sie fehlt.
func seedWindow(state State, page string) error {
	path := filepath.Join(jsonvText(state["home"]), "shared.json")
	if pathExists(path) {
		return nil
	}
	route := jsonv.New().Set("page", page)
	if page == "context" {
		route = jsonv.New().Set("page", "ticket")
	} else if page == "knowledge" {
		route = jsonv.New().Set("page", "repos")
	}
	payload := jsonv.New().
		Set("frame.welcomed", "finished").
		Set("layout", "fabric").
		Set("fabric.route", route).
		Set("fabric.selected", "T-1").
		Set("fabric.previewWindow", true).
		Set("fabric.notify", jsonv.New().
			Set("enabled", true).Set("quiet_from", 0).Set("quiet_to", 0))
	if page == "repos" {
		payload.Set("fabric.repoTab", "project")
	}
	if page == "knowledge" {
		payload.Set("fabric.repoTab", "wissen")
	}
	if page == "context" {
		at, err := clock.NowMS()
		if err != nil {
			return err
		}
		payload.Set("fabric.contextPreview", jsonv.New().
			Set("kind", "ticket").Set("ref", "T-1").Set("at", at))
	}
	encoded, err := jsonv.MarshalCompact(payload)
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o666)
}

// seedConfig übernimmt die Konfiguration des Aufrufers in die Vorschau-DB.
func seedConfig(db *store.DB, state State) error {
	data, err := db.ExportConfig()
	if err != nil {
		return err
	}
	home := jsonvText(state["heddle_home"])
	if err := bootstrap.EnsureHome(home); err != nil {
		return err
	}
	previewDB, err := store.OpenHome(home)
	if err != nil {
		return err
	}
	defer previewDB.Close()
	return previewDB.Locked(func(tx *store.Tx) error {
		return previewDB.ImportConfig(tx, data)
	})
}

// openPreviewDB öffnet die Vorschau-Datenbank.
func openPreviewDB(state State) (*store.DB, error) {
	return store.OpenHome(jsonvText(state["heddle_home"]))
}

// seedTicket legt das Ticket im Vorschau-Home mit `heddle new` an.
func seedTicket(state State, ticket *jsonv.Object, worktree, repo string) error {
	ticketID := jsonvText(valueOf(ticket, "id"))
	title := jsonvText(valueOf(ticket, "title"))
	args := []string{"new", "Vorschau " + ticketID + ": " + title, "--no-wake"}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	command := proc.Command(selfpath.Executable(), args...)
	command.Dir = worktree
	command.Env = environment(state)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return fmt.Errorf("heddle ist nicht ausführbar: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(120 * time.Second):
		_ = command.Process.Kill()
		<-done
		return fmt.Errorf("%s: Testdaten anzulegen hat zu lange gedauert", ticketID)
	}
	if runErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			code := 1
			var exit *exec.ExitError
			if errors.As(runErr, &exit) {
				code = exit.ExitCode()
			}
			detail = fmt.Sprintf("Exit %d", code)
		}
		return fmt.Errorf("%s: Testdaten nicht angelegt: %s", ticketID, detail)
	}
	return nil
}

// seedMetrics schreibt Demo-Kennzahlen in die Vorschau-DB.
func seedMetrics(state State) error {
	db, err := openPreviewDB(state)
	if err != nil {
		return err
	}
	defer db.Close()
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	sessions := jsonv.Array{
		jsonv.New().Set("agent", "zap").Set("name", "heddle-herdr-app-zap-t-1").
			Set("terminal", "t1").Set("started_at", now-3300000),
		jsonv.New().Set("agent", "ada").Set("name", "heddle-herdr-app-ada-t-1").
			Set("terminal", "t2").Set("started_at", now-1500000),
	}
	cost := jsonv.New().
		Set("currency", "USD").
		Set("total", 0.42).
		Set("today", 0.42).
		Set("sessions", jsonv.Array{
			jsonv.New().Set("agent", "zap").Set("name", "heddle-herdr-app-zap-t-1").
				Set("started_at", now-3300000).Set("cost", 0.31).
				Set("source", "omp").Set("files", 1),
			jsonv.New().Set("agent", "ada").Set("name", "heddle-herdr-app-ada-t-1").
				Set("started_at", now-1500000).Set("cost", 0.11).
				Set("source", "claude").Set("files", 1),
		}).
		Set("at", now)
	events := []map[string]any{
		{"kind": "dispatch", "at": now - 3300000},
		{"kind": "wake", "target": "ada", "text": "gestartet", "at": now - 2700000},
		{"kind": "verdict", "text": "pass: Demo", "at": now - 2100000},
		{"kind": "handover", "text": "Demo", "at": now - 1500000},
		{"kind": "comment", "actor": "mensch", "text": "Demo", "at": now - 900000},
	}
	return db.Locked(func(tx *store.Tx) error {
		ticket, err := lifecycle.LoadTicket(db, "T-1")
		if err != nil {
			return nil
		}
		ticket.Set("sessions", sessions).
			Set("max_cost", 5).
			Set("cost", cost).
			Set("status", "review").
			Set("assignee", "zap").
			Set("waiting", jsonv.Array{"mensch"})
		if err := lifecycle.SaveTicket(db, tx, ticket, false); err != nil {
			return err
		}
		for _, row := range events {
			actor := "heddle"
			if value, ok := row["actor"]; ok {
				actor = jsonvText(value)
			}
			if err := db.AppendEventAt(tx, row["at"].(int64), row["kind"].(string),
				"T-1", actor, jsonvText(row["target"]), jsonvText(row["text"]), ""); err != nil {
				return err
			}
		}
		return lifecycle.FinishIDs(db, tx, []string{"T-1"})
	})
}

// seedPipelines schreibt Demo-Pipelineläufe in die Vorschau-DB.
func seedPipelines(state State) error {
	db, err := openPreviewDB(state)
	if err != nil {
		return err
	}
	defer db.Close()
	home := jsonvText(state["home"])
	return db.Locked(func(tx *store.Tx) error {
		green, err := insertPipelineRun(tx, "repo-test", nil, home, home, "main",
			"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0")
		if err != nil {
			return err
		}
		if err := insertPipelineStep(tx, green, 0, "unittest", "go test ./...",
			"pass", new(int64(7300)), new(int64(0)),
			"ran 42 tests in 7,1 s\n\nOK", ""); err != nil {
			return err
		}
		if err := insertPipelineStep(tx, green, 1, "check-fabric", "heddle check mods",
			"pass", new(int64(11100)), new(int64(0)),
			"fabric: 12 Module geprüft\nkeine Befunde", ""); err != nil {
			return err
		}
		if err := finishPipelineRun(tx, green, "pass", 18400); err != nil {
			return err
		}
		ticket, err := lifecycle.LoadTicket(db, "T-1")
		if err != nil {
			ticket = jsonv.New()
		}
		repo := jsonvText(valueOf(ticket, "repo"))
		if repo == "" {
			repo = home
		}
		worktree := jsonvText(valueOf(ticket, "worktree"))
		if worktree == "" {
			worktree = home
		}
		branch := jsonvText(valueOf(ticket, "branch"))
		if branch == "" {
			branch = "heddle/T-1-pipeline-badges"
		}
		head := jsonvText(valueOf(ticket, "head"))
		if head == "" {
			head = "3f9c2a1d4b5e6f708192a3b4c5d6e7f8091a2b3c"
		}
		red, err := insertPipelineRun(tx, "verify", new("T-1"), repo, worktree, branch, head)
		if err != nil {
			return err
		}
		steps := []struct {
			position int64
			name     string
			command  string
			state    string
			duration *int64
			exit     *int64
			stdout   string
			stderr   string
		}{
			{0, "verify.sh", "./verify.sh", "pass", new(int64(1100)), new(int64(0)),
				"prüfung ok\nzweite zeile", ""},
			{1, "mod-fabric", "node --test", "fail", new(int64(2100)), new(int64(1)),
				"# tests 42\n# pass 41", "not ok 7 - Pipeline-Badge\n  AssertionError: erwartet grün"},
			{2, "check-fabric", "heddle check mods", "skipped", nil, nil, "", ""},
			{3, "check-toast", "heddle check toast", "skipped", nil, nil, "", ""},
		}
		for _, step := range steps {
			if err := insertPipelineStep(tx, red, step.position, step.name,
				step.command, step.state, step.duration, step.exit,
				step.stdout, step.stderr); err != nil {
				return err
			}
		}
		return finishPipelineRun(tx, red, "fail", 3200)
	})
}

// seedAlarm schreibt einen Demo-Alarm in die Vorschau-DB.
func seedAlarm(state State) error {
	db, err := openPreviewDB(state)
	if err != nil {
		return err
	}
	defer db.Close()
	home := jsonvText(state["home"])
	return db.Locked(func(tx *store.Tx) error {
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		run, err := insertPipelineRun(tx, "main", new("T-1"), home, home, "main",
			"a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0")
		if err != nil {
			return err
		}
		if err := insertPipelineStep(tx, run, 0, "mod-fabric",
			"node --test mods/fabric", "fail", new(int64(2100)), new(int64(1)),
			"", "not ok 7 - Alarm-Banner"); err != nil {
			return err
		}
		if err := insertPipelineStep(tx, run, 1, "check-fabric",
			"heddle check mods", "skipped", nil, nil, "", ""); err != nil {
			return err
		}
		if err := finishPipelineRun(tx, run, "fail", 3200); err != nil {
			return err
		}
		payload := jsonv.New().
			Set("state", "paused").
			Set("reason", "main nach Merge rot – Abnahmen pausiert").
			Set("end", "").
			Set("updated_at", now).
			Set("paused_since", now-60000).
			Set("last_action", "ROT nach T-1: Revert, Abnahmen pausiert").
			Set("log", "db").
			Set("pid", 0)
		encoded, err := jsonv.MarshalCompact(payload)
		if err != nil {
			return err
		}
		if err := writeMeta(tx, db, "autopilot", string(encoded)); err != nil {
			return err
		}
		if err := writeMeta(tx, db, "autopilot_pause",
			"main nach Merge rot – Abnahmen pausiert"); err != nil {
			return err
		}
		for _, line := range []string{
			"07:50:00 ROT nach T-1: Revert, Abnahmen pausiert",
			"07:51:00 Autopilot gestartet, Ende offen",
			"07:52:00 ROT nach T-1: main nach Merge rot",
		} {
			if _, err := tx.Exec(
				"INSERT INTO autopilot_log(at,line) VALUES (?,?)", now, line); err != nil {
				return err
			}
			if _, err := tx.Exec(
				"DELETE FROM autopilot_log WHERE id NOT IN ("+
					"SELECT id FROM autopilot_log ORDER BY id DESC LIMIT ?)", 2000); err != nil {
				return err
			}
			if _, err := db.BumpRev(tx); err != nil {
				return err
			}
		}
		return config.RebuildIndex(db, tx)
	})
}

// writeMeta schreibt eine Marke und zählt `meta.rev` wie store.meta_set für
// die Revisionsschlüssel.
func writeMeta(tx *store.Tx, db *store.DB, key, value string) error {
	if _, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
		return err
	}
	_, err := db.BumpRev(tx)
	return err
}

// insertPipelineRun legt einen Lauf an; die Zeit kommt aus der Uhr.
func insertPipelineRun(tx *store.Tx, trigger string, ticket *string, repo, worktree, branch, head string) (int64, error) {
	at, err := clock.NowMS()
	if err != nil {
		return 0, err
	}
	result, err := tx.Exec(
		"INSERT INTO pipeline_runs(ticket,repo,worktree,branch,head,trigger,state,started_at,duration_ms) "+
			"VALUES (?,?,?,?,?,?,?,?,?)",
		ticket, repo, worktree, branch, head, trigger, "running", at, 0)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// insertPipelineStep legt einen Schritt mit Dauer, Exit-Code und Ausgaben an.
func insertPipelineStep(tx *store.Tx, run, position int64, name, command, state string,
	duration, exitCode *int64, stdout, stderr string) error {
	_, err := tx.Exec(
		"INSERT INTO pipeline_steps(run,position,name,command,state,duration_ms,exit_code,stdout,stderr) "+
			"VALUES (?,?,?,?,?,?,?,?,?)",
		run, position, name, command, state, duration, exitCode, stdout, stderr)
	return err
}

// finishPipelineRun schließt einen Demo-Pipelinelauf ab.
func finishPipelineRun(tx *store.Tx, run int64, state string, duration int64) error {
	_, err := tx.Exec(
		"UPDATE pipeline_runs SET state=?, duration_ms=?, reason=? WHERE id=?",
		state, duration, "", run)
	return err
}

// seedKnowledgeRepo legt ein Git-Repo mit Demo-Wissen im Home an.
func seedKnowledgeRepo(state State) (string, error) {
	home := jsonvText(state["home"])
	command := proc.Command("git", "init", "-b", "main")
	command.Dir = home
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		return "", fmt.Errorf("git ist nicht im PATH")
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(60 * time.Second):
		_ = command.Process.Kill()
		<-done
		return "", fmt.Errorf("Demo-Repo für die Wissensansicht: git init zu langsam")
	}
	if runErr != nil {
		return "", fmt.Errorf("Demo-Repo nicht angelegt: %s",
			commandDetail("", output.String(), exitCodeOf(runErr)))
	}
	folder := filepath.Join(home, ".fabric", "knowledge")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(folder, "handbuch.md"),
		[]byte("# Handbuch\n\nKurze Anleitung für die Vorschau.\n"), 0o666); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(folder, "skizze.pdf"),
		[]byte("%PDF-1.4\n% Vorschau-Skizze\n%%EOF\n"), 0o666); err != nil {
		return "", err
	}
	return home, nil
}

// Shot fotografiert die Vorschau und liefert den Pfad des PNG.
func Shot(ticket *jsonv.Object) (string, error) {
	ticketID := jsonvText(valueOf(ticket, "id"))
	state := LoadState(ticketID)
	if state == nil {
		return "", fmt.Errorf("%s: keine Vorschau", ticketID)
	}
	shots := filepath.Join(Root(ticketID), "shots")
	if err := os.MkdirAll(shots, 0o777); err != nil {
		return "", err
	}
	now, err := clock.NowMS()
	if err != nil {
		return "", err
	}
	stamp := time.UnixMilli(now).In(time.Local).Format("20060102-150405") +
		fmt.Sprintf("-%03d", now%1000)
	png := filepath.Join(shots, stamp+"-"+stateText(state["pid"])+".png")
	command := proc.Command(toolpath.Resolve(App), "shot", png)
	command.Dir = jsonvText(state["home"])
	command.Env = environment(state)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return "", fmt.Errorf("%s", toolpath.NotFound(App))
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(60 * time.Second):
		_ = command.Process.Kill()
		<-done
		return "", fmt.Errorf("%s: Screenshot hat zu lange gedauert", ticketID)
	}
	if runErr != nil {
		return "", fmt.Errorf("%s: Screenshot fehlgeschlagen: %s", ticketID,
			commandDetail(stderr.String(), stdout.String(), exitCodeOf(runErr)))
	}
	if !isFile(png) {
		return "", fmt.Errorf("%s: Screenshot fehlt: %s", ticketID, png)
	}
	return png, nil
}

// commandDetail formatiert stderr, sonst stdout, sonst den Exit-Code.
func commandDetail(stderr, stdout string, code int) string {
	text := strings.TrimSpace(stderr)
	if text == "" {
		text = strings.TrimSpace(stdout)
	}
	if text == "" {
		text = fmt.Sprintf("Exit %d", code)
	}
	return text
}

// exitCodeOf liefert den Exit-Code eines Wait-Fehlers.
func exitCodeOf(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return 1
}

// stateText liefert den Text eines Zustandswerts; JSON-Zahlen kommen als
// float64 zurück, sollen aber ohne Nachkommastellen erscheinen.
func stateText(value any) string {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return fmt.Sprintf("%d", int64(typed))
		}
		return jsonv.FormatFloat(typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case nil:
		return "None"
	case string:
		return typed
	}
	return fmt.Sprint(value)
}

// valueOf liest ein Feld eines geordneten Objekts; fehlt es, kommt nil.
func valueOf(object *jsonv.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// jsonvText formatiert einen Wert als Text; nil ergibt den leeren Text.
func jsonvText(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int:
		return fmt.Sprint(typed)
	case int64:
		return fmt.Sprint(typed)
	case float64:
		return jsonv.FormatFloat(typed)
	}
	return fmt.Sprint(value)
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
