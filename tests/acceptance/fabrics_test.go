package acceptance_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	acc "github.com/thilob97/heddle/tests/acceptance"
)

// fabBlueprints ist die Blaupausen-Fixture der Fabric-Tests.
func fabBlueprints() []any {
	return []any{
		map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
			"prompt": "prompts/zap.md", "argv": []any{"true"}},
		map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
			"prompt": "prompts/ada.md", "argv": []any{"true"}},
	}
}

// fabTeam baut einen Team-Eintrag mit Fabric-Zuordnung.
func fabTeam(name string, repos []string, fabric string) map[string]any {
	repoValues := make([]any, 0, len(repos))
	for _, repo := range repos {
		repoValues = append(repoValues, repo)
	}
	return map[string]any{
		"name":   name,
		"fabric": fabric,
		"repos":  repoValues,
		"orchestrator": map[string]any{
			"argv": []any{"true"}, "prompt": "prompts/orchestrator.md",
		},
		"members":      []any{map[string]any{"blueprint": "zap"}, map[string]any{"blueprint": "ada"}},
		"reviewer":     "ada",
		"max_sessions": 4,
	}
}

func fabWriteFabrics(c *acc.Case, teams []any, fabrics []any) {
	c.T.Helper()
	if fabrics == nil {
		fabrics = []any{
			map[string]any{"name": "standard", "note": ""},
			map[string]any{"name": "privat", "note": "Privat"},
		}
	}
	c.WriteRoster(map[string]any{
		"blueprints":         fabBlueprints(),
		"teams":              teams,
		"fabrics":            fabrics,
		"max_sessions_total": 8,
	})
}

func fabFabricRows(c *acc.Case) []map[string]any {
	c.T.Helper()
	return acc.DecodeJSON[[]map[string]any](c, c.OK("fabric", "list", "--json"))
}

func fabTeamRows(c *acc.Case) map[string]map[string]any {
	c.T.Helper()
	rows := map[string]map[string]any{}
	for _, row := range acc.DecodeJSON[[]map[string]any](c, c.OK("team", "list", "--json")) {
		rows[acc.Str(row, "name")] = row
	}
	return rows
}

func TestFabrics_legacy_roster_hat_standard_ohne_fabrics_zu_schreiben(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	rows := fabFabricRows(c)
	c.Equal([]any{"standard"}, []any{acc.Str(rows[0], "name")})
	c.True(acc.Bool(rows[0], "default"), "standard ist nicht default")
	c.Equal([]any{"herdr-app"}, acc.List(rows[0], "teams"))
	c.Equal(0, acc.Int(rows[0], "open_tickets"))
	c.Equal([]any{realPath(t, filepath.Join(c.FakeHome, ".config", "herdr-app"))},
		acc.List(rows[0], "repos"))
	config := acc.DecodeAny(c, c.RosterConfig()).(map[string]any)
	c.True(acc.Get(config, "fabrics") == nil, "fabrics wurde geschrieben")
	// Teams tragen das Fabric schon im Lesemodell.
	c.Equal("standard", acc.Str(fabTeamRows(c)["herdr-app"], "fabric"))
	payload := acc.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal("standard", acc.Str(payload, "fabrics", 0, "name"))
	c.Equal("standard", acc.Str(payload, "teams", 0, "fabric"))
}

func TestFabrics_team_add_und_edit_mit_fabric(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	result := c.OK("fabric", "add", "privat", "--note", "Privat", "--from", "mensch")
	c.Contains(result.Stdout, "Fabric „privat“ angelegt")
	c.Contains(result.Stdout, "Privat")
	repo := c.MakeRepo("zweit")
	members, err := json.Marshal([]map[string]any{{"blueprint": "zap"}})
	if err != nil {
		t.Fatal(err)
	}
	result = c.OK("team", "add", "zweit", "--repo", repo,
		"--members-json", string(members), "--reviewer", "zap",
		"--fabric", "privat", "--from", "mensch")
	c.Contains(result.Stdout, "Team „zweit“ angelegt")
	c.Equal("privat", acc.Str(fabTeamRows(c)["zweit"], "fabric"))
	c.Equal([]any{"standard", "privat"}, []any{
		acc.Str(fabFabricRows(c)[0], "name"), acc.Str(fabFabricRows(c)[1], "name")})
	teams := map[string]any{}
	for _, row := range fabFabricRows(c) {
		teams[acc.Str(row, "name")] = acc.List(row, "teams")
	}
	c.Equal(map[string]any{
		"standard": []any{"herdr-app"},
		"privat":   []any{"zweit"},
	}, teams)

	result = c.Fail("team", "edit", "zweit", "--fabric", "gibtsnicht", "--from", "mensch")
	c.Contains(result.Stderr, "Unbekanntes Fabric: gibtsnicht")
	c.Contains(result.Stderr, "standard, privat")

	// --fabric allein hängt das Team um.
	result = c.OK("team", "edit", "zweit", "--fabric", "standard", "--from", "mensch")
	c.Contains(result.Stdout, "Fabric privat → standard")
	c.Equal("standard", acc.Str(fabTeamRows(c)["zweit"], "fabric"))

	result = c.Fail("team", "add", "dritt", "--repo", c.MakeRepo("dritt"),
		"--members-json", string(members), "--reviewer", "zap",
		"--fabric", "gibtsnicht", "--from", "mensch")
	c.Contains(result.Stderr, "Unbekanntes Fabric")
}

func fabSetupWebAPI(t *testing.T, c *acc.Case) {
	t.Helper()
	web := realPath(t, c.MakeRepo("web"))
	api := realPath(t, c.MakeRepo("api"))
	fabWriteFabrics(c, []any{
		fabTeam("web", []string{web}, "standard"),
		fabTeam("api", []string{api}, "privat"),
	}, nil)
}

func TestFabrics_list_reihenfolge_und_felder(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	fabSetupWebAPI(t, c)
	rows := fabFabricRows(c)
	c.Equal([]any{"standard", "privat"}, []any{
		acc.Str(rows[0], "name"), acc.Str(rows[1], "name")})
	c.Equal(map[string]any{
		"name":         "standard",
		"note":         "",
		"default":      true,
		"teams":        []any{"web"},
		"repos":        []any{realPath(t, filepath.Join(c.Tmp, "web"))},
		"open_tickets": float64(0),
	}, fabCompare(rows[0]))
	c.Equal([]any{"api"}, acc.List(rows[1], "teams"))
	c.False(acc.Bool(rows[1], "default"), "privat ist default")
	c.Equal("Privat", acc.Str(rows[1], "note"))
}

// fabCompare macht ein gelesenes JSON-Objekt vergleichbar: Zahlen werden zu
// float64, wie sie die Erwartung als Go-Literal hat.
func fabCompare(row map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range row {
		if number, ok := value.(json.Number); ok {
			parsed, _ := number.Float64()
			out[key] = parsed
			continue
		}
		out[key] = value
	}
	return out
}

func TestFabrics_add_doppelt_und_ungueltig(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	fabSetupWebAPI(t, c)
	result := c.Fail("fabric", "add", "standard", "--from", "mensch")
	c.Contains(result.Stderr, "gibt es schon")
	result = c.Fail("fabric", "add", "Privat2", "--from", "mensch")
	c.Contains(result.Stderr, "ungültig")
	c.NotEqual(0, c.Run("fabric", "add", "neu").Code)
}

func TestFabrics_edit_rename_note_und_rm(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	fabSetupWebAPI(t, c)
	result := c.OK("fabric", "edit", "privat", "--rename", "private",
		"--note", "Neu", "--from", "mensch")
	c.Contains(result.Stdout, "Name privat → private")
	c.Contains(result.Stdout, "Notiz Privat → Neu")
	rows := map[string]map[string]any{}
	for _, row := range fabFabricRows(c) {
		rows[acc.Str(row, "name")] = row
	}
	c.Equal("Neu", acc.Str(rows["private"], "note"))
	c.Equal("private", acc.Str(fabTeamRows(c)["api"], "fabric"))

	result = c.Fail("fabric", "edit", "standard", "--rename", "default", "--from", "mensch")
	c.Contains(result.Stderr, "lässt sich nicht umbenennen")

	result = c.Fail("fabric", "rm", "private", "--from", "mensch")
	c.Contains(result.Stderr, "Fabric private hat noch Teams: api – erst umhängen")

	result = c.Fail("fabric", "rm", "standard", "--from", "mensch")
	c.Contains(result.Stderr, "lässt sich nicht entfernen")

	c.OK("team", "edit", "api", "--fabric", "standard", "--from", "mensch")
	result = c.OK("fabric", "rm", "private", "--from", "mensch")
	c.Contains(result.Stdout, "Fabric „private“ entfernt")
	c.Equal([]any{"standard"}, []any{acc.Str(fabFabricRows(c)[0], "name")})
}

func TestFabrics_unbekanntes_fabric_im_team_edit(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	fabSetupWebAPI(t, c)
	result := c.Fail("team", "edit", "web", "--fabric", "weg", "--from", "mensch")
	c.Contains(result.Stderr, "vorhanden: standard, privat")
}

func TestFabrics_index_traegt_fabric_und_fabrics(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.DefaultRepo()
	fabWriteFabrics(c, []any{fabTeam("herdr-app", []string{repo}, "privat")}, nil)
	tid := c.New("Fabric-Ticket")
	c.OK("index")
	data := c.Index()
	var entry map[string]any
	for _, row := range acc.Objs(data, "tickets") {
		if acc.Str(row, "id") == tid {
			entry = row
		}
	}
	c.True(entry != nil, "Ticket fehlt im Index")
	c.Equal("privat", acc.Str(entry, "fabric"))
	c.Equal("herdr-app", acc.Str(entry, "team"))
	c.Equal([]string{"standard", "privat"}, acc.Strs(data, "fabrics"))
}

func TestFabrics_report_filtert_nach_fabric(t *testing.T) {
	t.Parallel()
	c := acc.NewCase(t)
	repo := c.DefaultRepo()
	fabWriteFabrics(c, []any{fabTeam("herdr-app", []string{repo}, "privat")}, nil)
	c.New("Fabric-Ticket")
	data := acc.DecodeJSON[map[string]any](c,
		c.OK("report", "--days", "7", "--fabric", "privat", "--json"))
	c.Equal("privat", acc.Str(data, "fabric"))
	c.True(acc.Get(data, "team") == nil, "team gesetzt")
	c.Equal(1, acc.Int(data, "overview", "tickets"))
	c.Equal([]any{"herdr-app"}, []any{acc.Str(acc.Objs(data, "teams")[0], "name")})
	c.Equal("privat", acc.Str(data, "teams", 0, "fabric"))

	data = acc.DecodeJSON[map[string]any](c,
		c.OK("report", "--days", "7", "--fabric", "standard", "--json"))
	c.Equal(0, acc.Int(data, "overview", "tickets"))
	c.Equal([]any{}, acc.List(data, "teams"))

	result := c.Fail("report", "--fabric", "gibtsnicht", "--json")
	c.Contains(result.Stderr, "Unbekanntes Fabric")

	c.Fail("report", "--team", "herdr-app", "--fabric", "privat", "--json")
}
