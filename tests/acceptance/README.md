# Abnahmesuite

Die Suite prüft ausschließlich die gebaute `heddle`-Binary als schwarzen
Kasten. Jeder Test startet die CLI in einem eigenen temporären Home mit
eigener Datenbank, eigenem Roster und eigenen Stubs.

```
tests/acceptance/
├── harness.go              Fixture-API (package acceptance)
├── harness_test.go         TestMain: baut heddle/heddlew und die Stubs
├── harness_plist.go        kleiner XML-plist-Leser/schreiber für launchd
├── harness_signal_*.go     Signalende je Plattform
├── stub/main.go            EIN Multi-Call-Stub (hc, herdr-app, gh, launchctl, …)
└── *_test.go               je Bereich eine Testdatei, package acceptance_test
```

## Ausführen

```sh
make acceptance                                  # alles
go test ./tests/acceptance -count=1 -run Cli     # eine Datei (Testnamen tragen den Präfix)
go test ./tests/acceptance -count=1 -run 'TestCli_' -v
```

`TestMain` baut einmal `heddle`, unter Windows zusätzlich `heddlew`, und den
Stub in einen Temp-Ordner. Es gibt kein `HEDDLE_BIN`; jeder Test findet die
Binary über den Harness.

## Regeln

1. **Harness nicht ändern.** `harness.go`, `harness_test.go`,
   `harness_plist.go`, `harness_signal_*.go` und `stub/` gehören dem
   Harness-Owner. Fehlt eine Fixture oder ein Stub-Verhalten: dort anfragen,
   nicht lokal nachbauen.
2. **Eine Datei pro Bereich**, Paket `acceptance_test`, Import
   `acc "github.com/thilob97/heddle/tests/acceptance"`.
3. **Jeder Test beginnt mit `t.Parallel()`**, danach `c := acc.NewCase(t)`.
   `NewCase` legt Temp-Home, DB, Roster, Prompts und Stubs an.
4. **Testnamen:** `Test<Bereich>_<fall>` (z. B.
   `TestCli_new_speichert_repo_titel_und_kommentar`). Damit funktioniert
   `-run 'Cli|…'` und die Zuordnung bleibt eindeutig.
5. **Kein `t.Setenv`** in parallelen Tests. Umgebung nur über
   `c.RunEnv(extra, …)` / `c.OKEnv(extra, …)` / `c.StartEnv(extra, …)`.
   `extra` überschreibt die Basisumgebung; ein leerer Wert (`""`) ist ein
   ausdrücklich gesetzter leerer Wert.
6. **Keine eigenen Skript-Stubs.** Verhalten über die Stub-Umgebungsvariablen
   steuern. `c.WriteShellProgram` ist nur für echte Testdaten gedacht.
7. **Hilfsfunktionen in der Testdatei präfixen** (`tplFoo`, `issFoo`), damit
   parallel gepflegte Dateien im selben Paket nicht kollidieren. Diese
   generischen Helfer existieren bereits und dürfen nicht neu definiert
   werden: `ids`, `names`, `eventsOfKind`, `argumentAfter`, `realPath`,
   `contains`, `lines`, `jsonValue`, `now`, `ago`, `itoa`, `darwinOnly`,
   `linuxOnly`, `windowsOnly`.
