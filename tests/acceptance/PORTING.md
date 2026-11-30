# Abnahmesuite in Go — Portieranleitung

Diese Suite prüft ausschließlich die gebaute `heddle`-Binary (schwarzer
Kasten). Jede Testdatei treibt die CLI in einem eigenen temporären Home; die
Python-Bibliotheken unter `fabric/fablib` sind nur noch eingefrorene Orakel für
den Vergleich, kein Prüfling.

```
tests/acceptance/
├── harness.go          Fixture-API (package acceptance) — gehört dem Harness-Owner
├── harness_test.go     TestMain: baut heddle/heddlew und den Stub, Git-Template
├── harness_plist.go    kleiner XML-plist-Leser/schreiber für launchd
├── stub/main.go        EIN Multi-Call-Stub (hc, herdr-app, gh, launchctl, …)
├── cli_test.go         test_cli.py          (31 Tests)   package acceptance_test
├── tick_test.go        test_tick.py         (62 Tests)   package acceptance_test
├── pr_accept_test.go   test_pr_accept.py    (35 Tests)   package acceptance_test
└── PORTING.md          diese Datei
```

## Ausführen

```sh
# die drei portierten Dateien
go test ./tests/acceptance/ -run 'Cli|Tick|PrAccept' -count=1

# alles, inklusive später portierter Dateien
go test ./tests/acceptance/ -count=1

# nur eine Datei (Testnamen tragen den Dateipräfix)
go test ./tests/acceptance/ -run 'TestCli_' -count=1 -v
```

`TestMain` baut einmal `heddle`, unter Windows zusätzlich `heddlew`, und den
Stub in einen Temp-Ordner. Es gibt kein `HEDDLE_BIN` und kein Python mehr.

## Regeln für Portierer

1. **Harness nicht ändern.** `harness.go`, `harness_test.go`,
   `harness_plist.go` und `stub/` gehören dem Harness-Owner. Fehlt eine Fixture
   oder ein Stub-Verhalten: beim Harness-Owner anfragen, nicht lokal
   nachbauen.
2. **Eine Datei pro Python-Datei**, Paket `acceptance_test`, Import
   `acc "github.com/thilob97/heddle/tests/acceptance"`.
3. **Jeder Test beginnt mit `t.Parallel()`**, danach `c := acc.NewCase(t)`.
   `NewCase` legt Temp-Home, DB, Roster, Prompts und Stubs an.
4. **Testnamen:** `Test<Datei>_<python_name>` (z. B.
   `TestCli_new_speichert_repo_titel_und_kommentar`). Damit funktioniert
   `-run 'Cli|…'` und die Zuordnung bleibt eindeutig.
5. **Kein `t.Setenv`** in parallelen Tests. Umgebung nur über
   `c.RunEnv(extra, …)` / `c.OKEnv(extra, …)` / `c.StartEnv(extra, …)`.
   `extra` überschreibt die Basisumgebung; leerer Wert (`""`) ist ein
   ausdrücklich gesetzter leerer Wert.
6. **Keine eigenen Skript-Stubs.** Verhalten über die Stub-Umgebungsvariablen
   unten steuern. `c.WriteShellProgram` ist nur für echte Testdaten gedacht.
7. **Hilfsfunktionen in der Testdatei präfixen** (`tplFoo`, `issFoo`), damit
   vier parallel portierte Dateien im selben Paket nicht kollidieren. Diese
   generischen Helfer existieren bereits und dürfen nicht neu definiert
   werden: `ids`, `names`, `eventsOfKind`, `argumentAfter`,
   `realPath`, `contains`, `lines`, `jsonValue`, `now`, `ago`, `itoa`,
   `darwinOnly`, `linuxOnly`, `windowsOnly`.
8. **Nie echte Daten anfassen.** `NewCase` setzt `HEDDLE_TEST_GUARD=1`,
   `HEDDLE_HOME` unter einem temporären Ordner und `HEDDLE_TEST_ROOT`. Kein
   Test darf `~/.local/share/heddle`, `~/.local/bin/heddle`, LaunchAgents oder
   die echte Git-Konfiguration berühren.
9. **Nur die CLI prüfen.** `internal/store`/`internal/index` werden im Harness
   ausschließlich zum Seeden und Nachlesen benutzt, nie als Ersatz für einen
   CLI-Test.
10. **Plattformtests** mit `t.Skip` und den Helfern `darwinOnly(t)`,
    `linuxOnly(t)`, `windowsOnly(t)` (oder `runtime.GOOS`). Die Testfunktion
    bleibt vorhanden; sie zählt wie im Original.

## Harness-API (Python → Go)

### Grundzustand (`FabricCase`)

| Python | Go |
|---|---|
| `self.tmp` | `c.Tmp` |
| `self.home` (HEDDLE_HOME) | `c.Home` |
| `self.fake_home` | `c.FakeHome` |
| `self.config_file` | `c.Config` |
| `self.roster_dir` / `self.roster` | `c.RosterDir` / `c.RosterPath` |
| `self.bin`, `self.tmpdir` | `c.Bin`, `c.TmpDir` |
| `self.env` | `c.BaseEnv()`, `c.SetEnv(k,v)`, `c.EnvValue(k)` |
| `self._write` / `write_file` | `c.WriteFile(path, text)` |
| `self._read` | `c.ReadFile(path)` |
| `self.standard_home()` | `c.StandardHome()` (Windows: AppData) |
| `TickCase.standard_home()` | `c.UnixStandardHome()` |
| `self.attachment(tid, name)` | `c.Attachment(tid, name)` |
| `self.symlink(...)` | `c.Symlink(target, link)` (überspringt ohne Recht) |
| `self.assert_mode(...)` | `c.AssertMode(path, 0o755)` |
| `self.wait_for(fn)` | `c.WaitFor(func() bool { … }, 10*time.Second)` |

### Kommandos und Ergebnisse

| Python | Go |
|---|---|
| `self.cli(*args)` | `c.Run(args...)` / `c.RunEnv(env, args...)` / `c.RunIn(dir, …)` |
| `self.ok(*args)` | `c.OK(args...)` / `c.OKEnv(env, args...)` / `c.OKIn(dir, …)` |
| `self.cli(...)` + `assertNotEqual(returncode, 0)` | `c.Fail(args...)` / `c.FailEnv(env, args...)` |
| `result.returncode` | `result.Code` (Signalende: `-SIGTERM` wie Python; zusätzlich `result.Signal`) |
| `result.stdout` / `result.stderr` | `result.Stdout` / `result.Stderr` |
| `result.stdout + result.stderr` | `result.Combined()` |
| `subprocess.Popen` + `communicate` | `c.Start(args...)` → `proc.Wait(t)` |
| `cli_popen` mit stdin-Abbruch | `c.Start(args...)`; Marker mit `c.WaitFor(...)` und `proc.Wait(t)` |
| `start_holder()` (Python-`store.locked`) | `c.StartLockHolder()`; `proc.WaitForOutput("locked", 10*time.Second)`, am Ende `proc.CloseStdin()`, `proc.Wait(t)` |
| `run_binary(binary, …)` | `c.ExecOK(binary, env, dir, args...)` |
| `assertIn/assertNotIn` | `c.Contains(s, sub)` / `c.NotContains(s, sub)` |
| `assertEqual/assertNotEqual` | `c.Equal(want, got)` / `c.NotEqual(want, got)` |
| `assertTrue/assertFalse` | `c.True(cond, "…")` / `c.False(cond, "…")` |
| `assertRegex` | `c.Regex(pattern, text)` |
| `assertEqual(a, b, stderr)` | `result.OK(t)` / `result.Failed(t)` |

Hintergrundprozesse liefern `proc.PID()`, `proc.Signal(sig)`,
`proc.Output()`, `proc.Errors()`, `proc.WaitForOutput(text, timeout)`,
`proc.CloseStdin()`, `proc.Kill()` und `proc.Wait(t)`.
`c.StartEnvIn(env, dir, args...)` startet heddle in einem bestimmten Ordner;
`c.StartStub("hc", env, args...)` startet den Stub mit stdin-Rohr;
`c.StartLockHolder()` ist der fertige Sperrhalter für `test_lock.py`.

### JSON und Tickets

| Python | Go |
|---|---|
| `json.loads(result.stdout)` | `acc.DecodeJSON[T](c, result)` oder `acc.DecodeAny(c, text)` |
| `data["pr"]["url"]` | `acc.Str(data, "pr", "url")` |
| `data["comments"][0]["author"]` | `acc.Str(ticket, "comments", 0, "author")` |
| `[row for row in data["comments"]]` | `acc.Objs(ticket, "comments")` |
| `data["blocked_by"]` | `acc.List(ticket, "blocked_by")` / `acc.Strs(...)` |
| `self.ticket(tid)` (Lesemodell) | `c.TicketModel(tid)` (map, Zahlen als `json.Number`; `waits`, `cost`, Anhang-Cachefelder) |
| Rohzeile ohne Lesemodell | `c.Ticket(tid)` |
| `self.patch_ticket(tid, **fields)` | `c.PatchTicket(tid, map[string]any{...})` |
| `raw.pop("accept")` | `c.PatchTicketDrop(tid, fields, "accept")` |
| `(ticket["accept"] or {}).get("steps")` | `c.AcceptSteps(tid)`, `acc.StepKeys(steps)` |
| `self.index()` | `c.Index()` — vorher `c.OK("index")` laufen lassen |
| `(ticket["pr"] or {}).get(...)` | `acc.Get(ticket, "pr")` prüft auf `nil` |

Zahlen aus gelesenem JSON sind `json.Number`; für Vergleiche `acc.Int(...)`
benutzen, nicht `== 1` auf dem Rohwert.

### Roster, Prompts, Vorlagen

| Python | Go |
|---|---|
| `self.write_roster(**overrides)` | `c.WriteRoster(map[string]any{...})` |
| `self.own_repo(repo)` | `c.OwnRepo(repo)` |
| `self.default_repo()` | `c.DefaultRepo()` |
| `store.roster_set(...)` | `c.WriteRoster(...)` |
| `store.config_get("roster")` | `c.RosterConfig()` / `c.ConfigGet(key)` |
| `store.prompt_get(path)` | `c.PromptGet(path)`, `c.SetPrompt(path, text)` |
| `store.template_get(name)` | `c.TemplateGet(name)`, `c.SetTemplate(name, text)` |

Für Tabellen ohne eigene Hilfsmethode (Pipeline-Läufe, Workflows, Autopilot)
öffnen Portierer die Ablage direkt: `db, err := store.OpenHome(c.Home)`,
danach `db.Locked(func(tx *store.Tx) error { … })` und `tx.Exec/Query`. Das
gilt nur zum Seeden/Nachlesen; geprüft wird weiter über die CLI.

`WriteRoster` schreibt die Fixture bereits in der **neuen Form**
(`blueprints` + `teams`), wie sie nach dem ersten heddle-Aufruf der
Python-Suite in der DB steht. Das vermeidet eine Roster-Migration unter der
Ablagesperre. Die Datei `roster.json` unter `c.RosterDir` bleibt daneben
lesbar; maßgeblich ist die DB.

### Ereignisse, Meta, Lesemodelle

| Python | Go |
|---|---|
| `self.events()` | `c.Events()` → `[]acc.Event{At,Kind,Ticket,Actor,Target,Text,Reason}` |
| `self.mark()` | `c.Mark()` |
| `self.events_since(mark, kind)` | `c.EventsSince(mark, kind)` |
| `self.wake_since(mark, tid)` | `c.WakeSince(mark, tid)` |
| `self.wake_events(tid)` | `c.WakeEvents(tid)` |
| `self.add_events([...])` | `c.AddEvents([]acc.EventSeed{{At: …, Kind: "wake", …}})` |
| `self.clear_events()` | `c.ClearEvents()` |
| `self.meta(key)` | `c.Meta(key)` / `c.MetaOK(key)` |
| `self.set_last_tick(at)` | `c.SetLastTick(at)` / `c.SetMeta(key, value)` |
| `store.tick_disabled()` | `c.TickDisabledAt(home)` |
| `[row for row in self.index()["inbox"] …]` | `c.Attention()` bzw. `acc.Objs(c.Index(), "inbox")` |

### Git und GitHub

| Python | Go |
|---|---|
| `self.make_repo()` / `init_repo(path)` | `c.MakeRepo(name)` / `c.InitRepo(path)` |
| `self.git(repo, *args)` / `git_out` | `c.Git(repo, args...)` / `c.GitOut(repo, args...)` |
| `self.commit_in(worktree, name, text)` | `c.CommitIn(worktree, name, text)` |
| `self.passing_verify(worktree)` | `c.PassingVerify(worktree, true)` |
| `self.ready_ticket(title)` | `c.ReadyTicket(title)` |
| `self.review_ticket()` (in test_pr_accept) | `c.ReviewTicket(title)` |
| `self.shared_review_ticket()` | `c.SharedReviewTicket()` |
| `self.main_changes_shared_file(repo)` | `c.MainChangesSharedFile(repo)` |
| `self.setup_origin(repo, push_main=…)` | `c.SetupOrigin(repo, pushMain)` |
| `self.push_to_origin(bare, name, file, text)` | `c.PushToOrigin(bare, name, file, text)` |
| `self.mark_merged(bare)` | `c.MarkMerged(bare, branch)` |
| `self.merge_on_origin(bare)` | `c.MergeOnOrigin(bare, branch)` |
| `self.bare_branch(bare, name)` | `c.BareBranch(bare, name)` |
| `git cat-file -e`-Prüfung | `c.BareHas(bare, "refs/heads/main:datei")` |
| `self.add_git_shim()` | `c.InstallGitShim()` (nutzt `GIT_REAL`, s. u.) |
| `self.homebrew_binary()` | `c.HomebrewBinary()` |

`c.Git`/`c.GitOut` rufen **echtes** git mit der Prozessumgebung auf; der
`git`-Stub liegt nur im PATH der heddle-Subprozesse. Das entspricht
`self.git` in Python.

### Stubs und Plattformdienste

| Python | Go |
|---|---|
| `self.hc_calls(cmd)` / `clear_log` | `c.HCCalls(cmd)` / `c.ClearLog()` |
| `self.set_live({name: addr})` | `c.SetLive(map[string]string{...})` |
| `self.set_terminals(rows)` | `c.SetTerminals([]map[string]any{...})` |
| `self.set_gets(rows)` / `set_reads` | `c.SetGets(map[string]any{...})` / `c.SetReads(...)` |
| `self.set_spaces(rows)` | `c.SetSpaces([]map[string]any{...})` |
| `self.herdr_calls(cmd)` / `clear_herdr_log` | `c.HerdrCalls(cmd)` / `c.ClearHerdrLog()` |
| gh-SetUp in `test_pr_accept` | `c.SetupGh()`, `c.GhCalls()`, `c.GhActions()`, `c.GhEnv(bare, head, extra)` |
| `self.launchctl_stub()` | `c.LaunchctlStub()` → Logpfad; Stub installiert |
| `self.systemctl_stub()` | `c.SystemctlStub()` → Logpfad |
| `self.schtasks_stub()` | `c.SchtasksStub()` → `(log, task)` |
| `self.write_program` für gh/launchctl/… | nicht mehr nötig: `c.InstallStub("name")` |
| `self.remove_program(name)` | `c.RemoveProgram(name)` |
| plistlib | `acc.ReadPlist(c, path)`, `acc.WritePlist(c, path, map[string]any{...})` |

## Stub-Umgebungsvariablen

Ein Binary, Verhalten nach eigenem Namen (`stub/main.go`). Logs sind
JSON-Zeilen (`hc`, `herdr-app`, `gh`); launchctl/systemctl/schtasks schreiben
eine Zeile mit Leerzeichen (`"$*"`).

### `hc` (Stub für den Herdr-Core)

| Variable | Wirkung |
|---|---|
| `HC_LOG` | ruft jede argv-Liste als JSON-Zeile an |
| `HC_LS` | Datei mit `{"terminals": [...]}` für `hc ls` |
| `HC_GET` | Datei `{name: objekt}` für `hc get <name>` |
| `HC_READ` | Datei `{name: text}` für `hc read <name>` |
| `HC_RUN_FAIL` | `run` schlägt fehl („Start fehlgeschlagen“) |
| `HC_RUN_FAIL_TIMES` | Datei mit Restzahl; jeder `run` zählt herunter und scheitert |
| `HC_RUN_STARTED` / `HC_RUN_RELEASE` | Marker anlegen / auf Freigabedatei warten |
| `HC_SEND_FAIL_ONCE` | erster `send` ohne `--force` scheitert, Markerdatei wird angelegt |
| `HC_KILL_FAIL` | `kill` scheitert |
| `HC_KILL_STARTED` / `HC_KILL_RELEASE` | Marker / Warten |

### `herdr-app`

| Variable | Wirkung |
|---|---|
| `HERDR_LOG` | JSON-Zeilen der Aufrufe |
| `HERDR_LS` | Datei mit `{"spaces": [...]}` |
| `HERDR_APP_FAIL` | jeder Aufruf scheitert („kein Fenster“) |
| `HERDR_CHECK_FAIL` | nur `check` scheitert („mod rot“) |
| `HERDR_APP_SLEEP` | Aufruf ohne Argumente schläft 60 s |

### `gh`

| Variable | Wirkung |
|---|---|
| `GH_LOG` | JSON-Zeilen der Aufrufe |
| `GH_STATE` | Datei `OPEN`/`MERGED` für `pr view` |
| `GH_STATE_DEFAULT` | Ersatzwert, wenn `GH_STATE` leer ist (z. B. `OPEN`) |
| `GH_AUTH_FAIL` | `auth status` scheitert |
| `GH_VIEW_FAIL` | `pr view` scheitert („nicht lesbar“) |
| `GH_BARE` / `GH_HEAD` | Bare-Repo und Branch für Merge-Commit-Nachweise |
| `GH_MERGE_COMMIT` | `pr merge` baut einen echten Merge-Commit in `GH_BARE` |
| `GH_MERGE_OID` | `pr view` meldet diesen Commit (Vorrang) |
| `GH_COMMIT` | `pr view` meldet diesen Commit (accept_noop-Variante) |
| `GH_CREATE_FAIL` | `pr create` scheitert |
| `GH_CREATE_STARTED` / `GH_CREATE_RELEASE` | Marker / Warten vor `pr create` |
| `GH_MERGE_FAIL` | `pr merge` scheitert („merge abgelehnt“) |
| `GH_ISSUE_TITLE`, `GH_ISSUE_BODY`, `GH_ISSUE_STATE` | Fixture für `issue view` |

`pr view` versteht `--json state,number,mergeCommit`, `--json url`,
`--json state` sowie `.url`/`.state`. `issue list` liefert die zwei festen
Issues 12/13.

### Plattformdienste

- `launchctl`: `LAUNCHCTL_LOG` (Textzeilen), `LAUNCHCTL_FAIL`.
- `systemctl`: `SYSTEMCTL_LOG` (Textzeilen), `SYSTEMCTL_FAIL`.
- `schtasks`: `SCHTASKS_LOG`, `SCHTASKS_TASK` (`/Query` prüft, `/Create`
  legt an, `/Delete` entfernt).

### `git` (nur wenn als Shim installiert)

- `GIT_REAL` — Pfad zum echten git (setzt `c.InstallGitShim()`).
- `GIT_FAIL_BRANCH_DELETE` — `git branch -D` scheitert.
- `GIT_FAIL_PUSH_DELETE` — `git push <remote> --delete` scheitert.
- `GIT_WORKTREE_STARTED` / `GIT_WORKTREE_RELEASE` — `git worktree add`
  markiert und wartet.

`true` (und jeder andere Alias) endet still mit 0; deshalb kann die
Roster-Fixture weiter `argv: ["true"]` verwenden, auch unter Windows.

`lock-holder` hält `<HEDDLE_HOME>/lock` samt Halterdatei `lock.holder` und
wartet auf stdin; er ersetzt den Python-`HOLDER` aus `test_lock.py`.

## Git-Befehl als Shim

`c.InstallGitShim()` kopiert den Stub als `git` in den PATH der
heddle-Subprozesse und setzt `GIT_REAL` auf das echte git. Nur so bleiben
`c.Git`/`c.GitOut` unverfälscht. Für einen zweiten PATH-Ordner (etwa
`noshell_path`) `c.InstallStubAt(folder, "git")` benutzen.

## Seeding-Rezepte

### Roster, Prompts, Vorlagen

```go
c := acc.NewCase(t)                       // legt DB, Prompts und Standard-Roster an
c.WriteRoster(map[string]any{
    "max_sessions": 4,
    "reviewer":     "ada",
    "agents": []any{
        map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
            "prompt": "prompts/zap.md", "argv": []any{"true"}},
    },
})
c.SetPrompt("prompts/neo.md", "Neue Rolle\n")
c.SetTemplate("bug", "# Fehler\n{satz}\n")
```

Teams/Blaupausen entweder über `WriteRoster` (blueprints+teams wie in
`test_cli._two_team_roster`) oder über `c.OwnRepo(repo)`.

### Ticketfelder direkt setzen

```go
tid := c.New("Titel")
c.PatchTicket(tid, map[string]any{
    "status": "doing", "assignee": "zap",
    "updated_at": acc.Ago(11),
    "sessions": []any{map[string]any{
        "agent": "zap", "terminal": "t5", "name": "heddle-herdr-app-zap-" + tid, "started_at": 1,
    }},
})
c.PatchTicketDrop(tid, map[string]any{"status": "review"}, "accept")
```

`PatchTicket` schreibt wie `store.save`: Zeile, Kommentare, Sessions, Anhänge
und das Ticket-Lesemodell (`TicketModel` ist danach aktuell). Das
Index-Lesemodell frischt es nicht auf; Tests rufen wie im Original
`c.OK("index")` (oder einen Befehl, der den Index baut) vor
`c.Index()`/`c.Attention()`.

### Ereignisse und Meta

```go
c.AddEvents([]acc.EventSeed{
    {At: acc.Now() - 1000, Kind: "wake", Ticket: tid, Actor: "mensch",
        Target: "zap", Text: "geweckt"},
})
c.SetLastTick(1800000000000 - 6*60*1000)
c.ClearEvents()
```

### Git-Fixture

```go
repo := c.MakeRepo("repo")        // kopiert das Template-Repo (Branch main)
c.OwnRepo(repo)
tid := c.NewIn("Kurzer Titel", repo, "")
c.CommitIn(worktree, "aenderung.txt", "wert\n")
c.GitOut(repo, "rev-parse", "HEAD")
```

### GitHub-Abnahme

```go
c.SetupGh()
repo, tid, worktree := c.ReviewTicket("Kurzer Titel")
bare := c.SetupOrigin(repo, true)
c.OKEnv(c.GhEnv(bare, "heddle/T-1-kurzer-titel", map[string]string{
    "GH_MERGE_COMMIT": "1",
}), "accept", tid)
```

## Plattformmatrix der drei Musterdateien

| Datei | Python | Go | macOS | Linux | Windows |
|---|---:|---:|---|---|---|
| `test_cli.py` → `cli_test.go` | 31 | 31 | 31 grün | 31 grün | 31 (CI) |
| `test_tick.py` → `tick_test.go` | 62 | 62 | 49 grün, 13 `t.Skip` (systemd/Windows) | 50 grün, 12 `t.Skip` (launchd/Windows) | launchd/systemd `t.Skip`, schtasks aktiv |
| `test_pr_accept.py` → `pr_accept_test.go` | 35 | 35 | 35 grün | 35 grün | 35 (CI) |

Die Zahl der Testfunktionen bleibt immer gleich; Plattformtests werden
übersprungen, nicht gelöscht.

## Muster

- `cli_test.go`: Hilfe/Katalog, Ticket-CRUD, Orchestrator/hc-Stub, Agents,
  Inbox, Blaupausen/Teams, Verdict/Accept.
- `tick_test.go`: Regeln 1–6 mit gepatchten Zeitstempeln/Sessions,
  Ping-Pong, parallele Ticks, launchd/systemd/schtasks, Tick-Alarm.
- `pr_accept_test.go`: echter Bare-Remote, gh-Stub, Wiederaufnahme nach
  Abbruch, Merge-Gates, `--pr-only`, Rebase eigener Commits.

Beim Portieren zuerst die Python-Datei lesen, dann 1:1 die Testfunktionen
übernehmen. Keine Semantik „verbessern“; Abweichungen nur, wenn die
Go-CLI nachweislich anders ist — dann Rücksprache mit dem Harness-Owner.
