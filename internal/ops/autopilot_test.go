package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// autopilotTestDB legt eine frische Ablage unter einem Temp-Home an.
func autopilotTestDB(t *testing.T) *store.DB {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HEDDLE_HOME", home)
	if err := store.Ensure(home); err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	db, err := store.OpenHome(home)
	if err != nil {
		t.Fatalf("Ablage öffnen: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// fakeTools setzt die hc- und Repo-Nähte und stellt sie am Testende wieder
// her. live ist die Antwort von `hc ls`; runs sammelt die Startaufrufe.
func fakeTools(t *testing.T, live map[string]jsonv.Value) (runs *[][]string) {
	t.Helper()
	oldLive, oldRun, oldTop := hcLiveFn, hcRunFn, repoTopFn
	t.Cleanup(func() { hcLiveFn, hcRunFn, repoTopFn = oldLive, oldRun, oldTop })
	hcLiveFn = func() (map[string]jsonv.Value, error) {
		if live == nil {
			live = map[string]jsonv.Value{}
		}
		return live, nil
	}
	calls := [][]string{}
	hcRunFn = func(name, cwd string, argv []string, prompt *string, labels [][2]string,
		wantJSON bool) (jsonv.Value, error) {
		calls = append(calls, append([]string{name, cwd}, argv...))
		return jsonv.Value{}, nil
	}
	return &calls
}

// TestResumeStartetNichtLaufendeSchleife: kein Terminal, aber ein Repo im
// Status – Resume startet die Schleife und behauptet nicht nur „running“.
func TestResumeStartetNichtLaufendeSchleife(t *testing.T) {
	db := autopilotTestDB(t)
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	calls := fakeTools(t, nil)
	repoTopFn = func(path string) string {
		if path == repo {
			return repo
		}
		return ""
	}
	if err := writeStateFull(db, "running", "", "", "23:59", repo, nil); err != nil {
		t.Fatal(err)
	}

	result, err := Resume(db)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != ResumeRestarted || result.Repo != repo {
		t.Fatalf("Resume = %+v", result)
	}
	if len(*calls) != 1 {
		t.Fatalf("hc run = %v, will einen Aufruf", *calls)
	}
	call := (*calls)[0]
	if call[0] != AutopilotTerminal || call[1] != repo ||
		!strings.Contains(strings.Join(call[2:], " "), "--until 23:59") {
		t.Fatalf("hc run = %v", call)
	}
	state := ReadState(db)
	if got := stateText(state, "state"); got != "running" {
		t.Fatalf("state = %q", got)
	}
	if got := stateText(state, "repo"); got != repo {
		t.Fatalf("repo = %q, will %q", got, repo)
	}
}

// TestResumeOhneRepoMeldetEhrlich: ohne laufendes Terminal und ohne Repo
// bleibt kein „running“ stehen; der Zustand wird stopped.
func TestResumeOhneRepoMeldetEhrlich(t *testing.T) {
	db := autopilotTestDB(t)
	calls := fakeTools(t, nil)
	if err := writeStateFull(db, "running", "", "2026-01-01T08:00", "", "", nil); err != nil {
		t.Fatal(err)
	}

	result, err := Resume(db)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != ResumeNotRunning || !strings.Contains(result.Reason, "kein Repo") {
		t.Fatalf("Resume = %+v", result)
	}
	if len(*calls) != 0 {
		t.Fatalf("ohne Repo darf nichts starten: %v", *calls)
	}
	state := ReadState(db)
	if got := stateText(state, "state"); got != "stopped" {
		t.Fatalf("state = %q, will stopped", got)
	}
	if got := stateText(state, "reason"); !strings.Contains(got, "nicht gestartet") {
		t.Fatalf("reason = %q", got)
	}
}

// TestResumeLaufendesPausiertesTerminal: der Normalfall setzt paused auf
// running, ohne ein zweites Terminal zu starten.
func TestResumeLaufendesPausiertesTerminal(t *testing.T) {
	db := autopilotTestDB(t)
	calls := fakeTools(t, map[string]jsonv.Value{AutopilotTerminal: jsonv.String("t9")})
	if err := writeStateFull(db, "paused", "rot", "", "done", "", nil); err != nil {
		t.Fatal(err)
	}
	result, err := Resume(db)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != ResumeResumed {
		t.Fatalf("Resume = %+v", result)
	}
	if len(*calls) != 0 {
		t.Fatalf("laufendes Terminal darf nicht neu starten: %v", *calls)
	}
	if got := stateText(ReadState(db), "state"); got != "running" {
		t.Fatalf("state = %q", got)
	}
}

// TestResumeLaufendesRunningIstEhrlich: ein laufendes Terminal und running
// bleiben unverändert.
func TestResumeLaufendesRunningIstEhrlich(t *testing.T) {
	db := autopilotTestDB(t)
	fakeTools(t, map[string]jsonv.Value{AutopilotTerminal: jsonv.String("t9")})
	if err := writeStateFull(db, "running", "", "", "done", "", nil); err != nil {
		t.Fatal(err)
	}
	result, err := Resume(db)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != ResumeAlreadyRunning {
		t.Fatalf("Resume = %+v", result)
	}
}

// TestResumeGestopptOhneRepoBleibtStehen: ein ausdrücklich gestoppter Lauf
// ohne Repo wird nicht heimlich auf running gesetzt.
func TestResumeGestopptOhneRepoBleibtStehen(t *testing.T) {
	db := autopilotTestDB(t)
	fakeTools(t, nil)
	if err := writeStateFull(db, "stopped", "gestoppt", "", "done", "", nil); err != nil {
		t.Fatal(err)
	}
	before, _, err := db.MetaValue(autopilotKey)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Resume(db)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != ResumeNotRunning {
		t.Fatalf("Resume = %+v", result)
	}
	after, _, err := db.MetaValue(autopilotKey)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("Zustand geändert:\nvorher: %s\nnachher: %s", before, after)
	}
}

// TestChooseRepoFaelltAufsErsteTeamRepoZurueck: ein Ordner ohne Git nutzt
// das erste Git-Repo des ersten Teams und nennt das Team.
func TestChooseRepoFaelltAufsErsteTeamRepoZurueck(t *testing.T) {
	db := autopilotTestDB(t)
	base := t.TempDir()
	repoA := filepath.Join(base, "a")
	repoB := filepath.Join(base, "b")
	if err := os.MkdirAll(repoA, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repoB, 0o777); err != nil {
		t.Fatal(err)
	}
	repoA, _ = filepath.EvalSymlinks(repoA)
	repoB, _ = filepath.EvalSymlinks(repoB)
	rosterJSON := map[string]any{
		"fabrics": []any{map[string]any{"name": "standard"}},
		"teams": []any{map[string]any{
			"name":         "team",
			"repos":        []any{repoA, repoB},
			"members":      []any{},
			"reviewer":     "ada",
			"max_sessions": 2,
		}},
		"blueprints": []any{},
	}
	encoded, err := json.Marshal(rosterJSON)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Locked(func(tx *store.Tx) error {
		_, err := db.ConfigSet(tx, store.RosterKey, string(encoded))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	oldTop := repoTopFn
	t.Cleanup(func() { repoTopFn = oldTop })
	repoTopFn = func(path string) string {
		if path == repoB {
			return repoB
		}
		return ""
	}
	got, team, err := chooseRepo(db, filepath.Join(base, "nirgends"), "")
	if err != nil {
		t.Fatal(err)
	}
	if got != repoB || team != "team" {
		t.Fatalf("chooseRepo = %q, %q; will %q, team", got, team, repoB)
	}
}

// TestChooseRepoExplicitRepoGewinnt: --repo gilt auch außerhalb eines Git-
// Ordners und meldet ein Nicht-Repo klar.
func TestChooseRepoExplicitRepoGewinnt(t *testing.T) {
	db := autopilotTestDB(t)
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	oldTop := repoTopFn
	t.Cleanup(func() { repoTopFn = oldTop })
	repoTopFn = func(path string) string {
		if path == repo {
			return repo
		}
		return ""
	}
	got, team, err := chooseRepo(db, t.TempDir(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if got != repo || team != "" {
		t.Fatalf("chooseRepo = %q, %q", got, team)
	}
	_, _, err = chooseRepo(db, t.TempDir(), filepath.Join(t.TempDir(), "keins"))
	if err == nil || !strings.Contains(err.Error(), "kein Git-Repository") {
		t.Fatalf("Fehler = %v", err)
	}
}

// TestResumeUntil: gespeichertes until gewinnt, sonst zukünftiges end als
// Uhrzeit, sonst done.
func TestResumeUntil(t *testing.T) {
	futureAt := time.Now().Add(2 * time.Hour).Truncate(time.Minute)
	future := futureAt.Format("2006-01-02T15:04")
	past := time.Now().Add(-2 * time.Hour).Format("2006-01-02T15:04")
	cases := []struct {
		state *jsonv.Object
		want  string
	}{
		{jsonv.New().Set("until", "08:30"), "08:30"},
		{jsonv.New().Set("end", future), futureAt.Format("15:04")},
		{jsonv.New().Set("end", past), "done"},
		{jsonv.New(), "done"},
	}
	for _, test := range cases {
		if got := resumeUntil(test.state); got != test.want {
			t.Errorf("resumeUntil(%v) = %q, will %q", test.state, got, test.want)
		}
	}
}
