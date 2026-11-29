package roster

import (
	"errors"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/pyjson"
)

func mustDecode(t *testing.T, raw string) Value {
	t.Helper()
	value, err := Decode([]byte(raw))
	if err != nil {
		t.Fatalf("Decode(%q) = %v", raw, err)
	}
	return value
}

func TestDumpWieJsonDumps(t *testing.T) {
	raw := `{"b": 1, "a": 2.0, "c": {"z": "ä", "y": [1e16, 0.0001]}, "d": -0, "e": "x\"y\\z\n\t\u0001"}`
	want := "{\n" +
		"  \"b\": 1,\n" +
		"  \"a\": 2.0,\n" +
		"  \"c\": {\n" +
		"    \"z\": \"ä\",\n" +
		"    \"y\": [\n" +
		"      1e+16,\n" +
		"      0.0001\n" +
		"    ]\n" +
		"  },\n" +
		"  \"d\": 0,\n" +
		"  \"e\": \"x\\\"y\\\\z\\n\\t\\u0001\"\n" +
		"}"
	if got := string(Dump(mustDecode(t, raw))); got != want {
		t.Fatalf("Dump =\n%s\nwant\n%s", got, want)
	}
}

func TestDumpLeereWerte(t *testing.T) {
	if got := string(Dump(mustDecode(t, `{"a": [], "b": {}, "c": null, "d": false}`))); got !=
		"{\n  \"a\": [],\n  \"b\": {},\n  \"c\": null,\n  \"d\": false\n}" {
		t.Fatalf("Dump = %q", got)
	}
}

func TestPyFloatWieRepr(t *testing.T) {
	cases := map[float64]string{
		2:       "2.0",
		0:       "0.0",
		1.5:     "1.5",
		1e16:    "1e+16",
		1e15:    "1000000000000000.0",
		1e-4:    "0.0001",
		0.00001: "1e-05",
		1.234e5: "123400.0",
	}
	for value, want := range cases {
		if got := pyjson.Float(value); got != want {
			t.Errorf("Float(%v) = %q, will %q", value, got, want)
		}
	}
	if got := pyjson.Float(-1e16); got != "-1e+16" {
		t.Errorf("Float(-1e16) = %q", got)
	}
}

func TestDecodeHaeltErstenSchluesselplatz(t *testing.T) {
	value := mustDecode(t, `{"a": 1, "b": 2, "a": 3}`)
	keys := strings.Join(value.Obj.Keys(), ",")
	if keys != "a,b" || value.Obj.GetOr("a").Text != "3" {
		t.Fatalf("keys = %q, a = %q", keys, value.Obj.GetOr("a").Text)
	}
}

func TestEnsureFabricsNormalisiert(t *testing.T) {
	data := &Data{root: mustDecode(t, `{
		"fabrics": [{"name": "zwei", "note": "n"}, {"name": ""}, {"name": "zwei"}],
		"teams": [{"name": "t", "fabric": "gibtsnicht"}, {"name": "u"}]
	}`).Obj}
	if err := data.EnsureFabrics(); err != nil {
		t.Fatal(err)
	}
	want := "[\n  {\n    \"name\": \"standard\",\n    \"note\": \"\"\n  },\n  {\n    \"name\": \"zwei\",\n    \"note\": \"n\"\n  }\n]"
	if got := string(Dump(data.root.GetOr("fabrics"))); got != want {
		t.Fatalf("fabrics =\n%s", got)
	}
	if got := data.entries("teams")[0].Obj.GetOr("fabric").Text; got != "standard" {
		t.Fatalf("Fabric des Teams = %q", got)
	}
	if got := data.entries("teams")[1].Obj.GetOr("fabric").Text; got != "standard" {
		t.Fatalf("Fabric ohne Angabe = %q", got)
	}
}

func TestExpansionMigriert(t *testing.T) {
	data := &Data{root: mustDecode(t, `{
		"blueprints": [{"name": "zap", "role": "u", "color": "c1", "argv": ["omp", "--model=a", "--max-cost=1"]}],
		"teams": [{"name": "t", "repos": [], "reviewer": "zap", "max_sessions": 2,
			"members": [{"blueprint": "zap", "model": "m", "max_cost": 0}]}],
		"max_sessions_total": 5
	}`).Obj}
	if err := data.EnsureFabrics(); err != nil {
		t.Fatal(err)
	}
	expansion, err := data.Expansion()
	if err != nil {
		t.Fatal(err)
	}
	if expansion.MaxSessions != 2 || expansion.MaxSessionsTotal != 5 || expansion.Reviewer != "zap" {
		t.Fatalf("Expansion = %+v", expansion)
	}
	if expansion.Team.Text != "t" || len(expansion.Agents) != 1 {
		t.Fatalf("Expansion = %+v", expansion)
	}
	argv := strings.Join(stringListForTest(t, expansion.Agents[0].Obj.GetOr("argv")), " ")
	if argv != "omp --model=m --max-cost=0" {
		t.Fatalf("argv = %q", argv)
	}
	if teams := stringListForTest(t, expansion.Agents[0].Obj.GetOr("teams")); len(teams) != 1 || teams[0] != "t" {
		t.Fatalf("teams = %v", teams)
	}
}

func stringListForTest(t *testing.T, value Value) []string {
	t.Helper()
	items, err := stringsOf(value)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestExpansionMeldetUngueltigeSessions(t *testing.T) {
	data := &Data{root: mustDecode(t, `{"teams": [{"name": "t", "members": [], "max_sessions": 99}]}`).Obj}
	_, err := data.Expansion()
	var reported *Error
	if !errors.As(err, &reported) ||
		reported.Msg != "max_sessions muss zwischen 1 und 16 liegen, nicht 99" {
		t.Fatalf("Expansion = %v", err)
	}
}

func TestExpansionFaelltAufStandardwerteZurueck(t *testing.T) {
	data := &Data{root: mustDecode(t, `{
		"teams": [{"name": "t", "members": [], "max_sessions": 3}],
		"max_sessions_total": "viel", "max_verify": 99, "context_limit": -1
	}`).Obj}
	expansion, err := data.Expansion()
	if err != nil {
		t.Fatal(err)
	}
	if expansion.MaxSessionsTotal != 3 || expansion.MaxVerify != DefaultMaxVerify || expansion.ContextLimit != DefaultContextLimit {
		t.Fatalf("Expansion = %+v", expansion)
	}
}

func TestExpansionLegacy(t *testing.T) {
	data := &Data{root: mustDecode(t, `{
		"max_sessions": 6, "reviewer": "ada",
		"orchestrator": {"argv": ["true"], "prompt": "p.md"},
		"agents": [{"name": "zap", "role": "u", "color": "c1", "argv": ["true"]}]
	}`).Obj}
	expansion, err := data.Expansion()
	if err != nil {
		t.Fatal(err)
	}
	if expansion.MaxSessions != 6 || expansion.Orchestrator.Prompt != "p.md" ||
		len(expansion.Orchestrator.Argv) != 1 || expansion.Team.Kind != NullKind {
		t.Fatalf("Expansion = %+v", expansion)
	}
	if got := expansion.Agents[0].Obj.GetOr("prompt").Text; got != "prompts/zap.md" {
		t.Fatalf("Prompt = %q", got)
	}
}

func TestMigrateNeededNurOhneTeams(t *testing.T) {
	cases := map[string]bool{
		`{"agents": []}`:                       true,
		`{"blueprints": []}`:                   true,
		`{"agents": [], "teams": []}`:          false,
		`{"blueprints": [], "teams": [{}]}`:    false,
		`{"max_sessions": 4}`:                  false,
		`{"agents": {}, "blueprints": []}`:     true,
		`{"agents": [], "blueprints": "nein"}`: true,
	}
	for raw, want := range cases {
		data := &Data{root: mustDecode(t, raw).Obj}
		if got := data.migrateNeeded(); got != want {
			t.Errorf("migrateNeeded(%s) = %v, will %v", raw, got, want)
		}
	}
}

func TestBlueprintUndTeamRows(t *testing.T) {
	data := &Data{root: mustDecode(t, `{
		"blueprints": [{"name": "zap", "role": "u", "color": "c1", "argv": ["true"], "note": 2.0}],
		"teams": [
			{"name": "t", "members": [{"blueprint": "zap"}], "reviewer": "zap", "brief": "ümläut"},
			{"name": "u", "members": [], "reviewer": "zap", "orchestrator": {"prompt": "./prompts/../prompts/orchestrator.md"}}
		]
	}`).Obj}
	if err := data.EnsureFabrics(); err != nil {
		t.Fatal(err)
	}
	blueprints, err := data.BlueprintRows()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(Dump(List(blueprints))); !strings.Contains(got, "\"teams\": [\n      \"t\"\n    ]") {
		t.Fatalf("BlueprintRows = %s", got)
	}
	teams, err := data.TeamRows()
	if err != nil {
		t.Fatal(err)
	}
	if len(teams) != 2 {
		t.Fatalf("TeamRows = %d", len(teams))
	}
	// expand_team trägt Zusatzfelder der Blaupause mit, in Originalreihenfolge.
	if carried := teams[0].Obj.GetOr("agents").Items[0]; carried.Obj.Keys()[0] != "note" ||
		carried.Obj.GetOr("note").Text != "2.0" {
		t.Fatalf("Zusatzfeld fehlt: %s", Dump(carried))
	}
	if !teams[0].Obj.GetOr("prompt_shared").Truthy() {
		t.Fatalf("prompt_shared fehlt: %s", Dump(teams[0]))
	}
	shared := stringListForTest(t, teams[0].Obj.GetOr("shared_with"))
	if len(shared) != 1 || shared[0] != "u" {
		t.Fatalf("shared_with = %v", shared)
	}
	fabrics, err := data.FabricRows(map[string]int{"standard": 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(Dump(List(fabrics))); !strings.Contains(got, `"open_tickets": 2`) {
		t.Fatalf("FabricRows = %s", got)
	}
}

func TestSplitArgv(t *testing.T) {
	program, model, flags := SplitArgv([]string{"omp", "--model=a", "--x", "--model", "b", "--y"})
	if program != "omp" || model != "b" || strings.Join(flags, " ") != "--x --y" {
		t.Fatalf("SplitArgv = %q %q %v", program, model, flags)
	}
	program, model, flags = SplitArgv(nil)
	if program != "" || model != "" || flags == nil {
		t.Fatalf("SplitArgv(nil) = %q %q %v", program, model, flags)
	}
}

func TestOrchestratorNamen(t *testing.T) {
	if got := OrchestratorName("herdr-app"); got != "heddle-herdr-app-orchestrator" {
		t.Fatalf("OrchestratorName = %q", got)
	}
	long := OrchestratorName("ein-sehr-langer-teamname")
	if len(long) != NameLimit || !strings.HasSuffix(long, OrchestratorSuffix) {
		t.Fatalf("langer Name = %q (%d)", long, len(long))
	}
	if !IsOrchestrator(long) || IsOrchestrator("heddle-zap-t-1") || !IsOrchestrator(LegacyOrchestrator) {
		t.Fatal("IsOrchestrator falsch")
	}
}

func TestTeamAliases(t *testing.T) {
	data := &Data{root: mustDecode(t, `{"teams": [
		{"name": "t", "previous_names": ["alt", " u ", "t", "weg"]},
		{"name": "u", "previous_names": ["alt"]},
		{"name": "weg"}
	]}`).Obj}
	aliases := data.TeamAliases("t")
	if strings.Join(aliases, ",") != "t,alt" {
		t.Fatalf("TeamAliases = %v", aliases)
	}
}

func TestPythonInt(t *testing.T) {
	ok := map[string]int{"4": 4, " 4 ": 4, "+4": 4, "-3": -3, "1_0": 10}
	for text, want := range ok {
		if got, valid := pythonInt(text); !valid || got != want {
			t.Errorf("pythonInt(%q) = %d, %v", text, got, valid)
		}
	}
	for _, text := range []string{"", "4.0", "1_", "_1", "1__0", "0x10", "True", "١٢"} {
		if _, valid := pythonInt(text); valid {
			t.Errorf("pythonInt(%q) gilt als gültig", text)
		}
	}
}

func TestNormPath(t *testing.T) {
	cases := map[string]string{
		"":                        ".",
		"prompts/orchestrator.md": "prompts/orchestrator.md",
		"./prompts/../prompts/x":  "prompts/x",
		"/a//b/../c":              "/a/c",
		"//a/b":                   "//a/b",
		"a/../../b":               "../b",
	}
	for input, want := range cases {
		if got := normPath(input); got != want {
			t.Errorf("normPath(%q) = %q, will %q", input, got, want)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	got := Placeholders("A {id} {agent} {id} {Zeile} {a_b}")
	if strings.Join(got, ",") != "id,agent,a_b" {
		t.Fatalf("Placeholders = %v", got)
	}
}

func TestTemplateReihenfolge(t *testing.T) {
	names := []string{"zeta", "feature", "bug"}
	less := func(left, right string) bool {
		leftRank, leftIndex := templateRank(left)
		rightRank, rightIndex := templateRank(right)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if leftIndex != rightIndex {
			return leftIndex < rightIndex
		}
		return left < right
	}
	for range len(names) {
		for index := 0; index+1 < len(names); index++ {
			if less(names[index+1], names[index]) {
				names[index], names[index+1] = names[index+1], names[index]
			}
		}
	}
	if strings.Join(names, ",") != "bug,feature,zeta" {
		t.Fatalf("Reihenfolge = %v", names)
	}
}
