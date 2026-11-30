// `pause`, `resume`, `tick --install/--uninstall` und `backup` – die
// verwaltenden Befehle aus internal/ops.
package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/ops"
)

func init() {
	register("pause", cmdPause)
	register("resume", cmdResume)
	register("tick", cmdTick)
	register("backup", cmdBackup)
}

// cmdPause pausiert den Betrieb; die Ausgabe nennt den Weg zurück.
func cmdPause(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "mensch"
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	lines, err := ops.Pause(db, actor)
	if err != nil {
		return wakeError(err)
	}
	for _, line := range lines {
		fmt.Fprintln(env.Stdout, line)
	}
	fmt.Fprintln(env.Stdout, "Fabric pausiert. Fortsetzen mit heddle resume.")
	return nil
}

// cmdResume setzt den pausierten Betrieb fort.
func cmdResume(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--from"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	actor := strings.TrimSpace(p.values["--from"])
	if actor == "" {
		actor = "mensch"
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	caught, err := ops.ResumeFabric(db, actor, func(line string) {
		fmt.Fprintln(env.Stdout, line)
	})
	if err != nil {
		return wakeError(err)
	}
	for _, result := range caught {
		fmt.Fprintf(env.Stdout, "@%s: %s\n", result.Name, result.Line)
	}
	fmt.Fprintln(env.Stdout, "Fabric läuft. Autopilot bei Bedarf: heddle autopilot start --until done")
	return nil
}

// cmdTick bedient den launchd-Schalter und den Prüflauf selbst.
func cmdTick(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--dry-run", "--install", "--uninstall"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	install := p.switches["--install"]
	uninstall := p.switches["--uninstall"]
	if install && uninstall {
		// Beide Optionen zusammen sind nicht erlaubt.
		return errUsage
	}
	if (install || uninstall) && p.switches["--dry-run"] {
		return UserError{Msg: "--dry-run gilt nur für den Prüflauf, nicht für " + ops.WatcherShortName()}
	}
	if !install && !uninstall {
		return runTick(p.switches["--dry-run"], env)
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if install {
		path, ok, detail, err := ops.Install(db)
		if err != nil {
			return wakeError(err)
		}
		if path == "" {
			fmt.Fprintln(env.Stdout, "Hinweis: "+detail)
			return ExitError{Code: 1}
		}
		fmt.Fprintln(env.Stdout, ops.WatcherName()+" installiert: "+path)
		if strings.Contains(filepath.ToSlash(ops.ProgramPath()), "/worktrees/") {
			fmt.Fprintln(env.Stdout,
				"Hinweis: der Auftrag zeigt auf einen Worktree; für den "+
					"Dauerbetrieb aus dem Haupt-Checkout installieren.")
		}
		if !ok {
			fmt.Fprintln(env.Stdout, "Hinweis: "+ops.WatcherActivateHint()+": "+detail)
		}
		return nil
	}
	path, ok, detail, err := ops.Uninstall(db, true)
	if err != nil {
		return wakeError(err)
	}
	fmt.Fprintln(env.Stdout, ops.WatcherName()+" entfernt: "+path)
	fmt.Fprintln(env.Stdout,
		"Wächter aus: heddle tick weckt und startet nichts mehr, auch nicht "+
			"aus dem Fabric-Fenster; heddle tick --install schaltet ihn wieder ein.")
	if !ok {
		fmt.Fprintln(env.Stdout, "Hinweis: "+ops.WatcherDeactivateHint()+": "+detail)
	}
	return nil
}

// cmdBackup schreibt eine Sicherung und meldet die aufbewahrten Stände.
func cmdBackup(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	path, files, err := ops.Backup(db)
	if err != nil {
		return UserError{Msg: err.Error()}
	}
	if p.switches["--json"] {
		text, err := jsonv.Marshal(ops.BackupPayload(path, files))
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, string(text))
		return nil
	}
	fmt.Fprintf(env.Stdout, "%s · %d Sicherungen aufbewahrt\n", path, len(files))
	return nil
}
