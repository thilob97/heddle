package acceptance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/tests/acceptance"
)

// ------------------------------------------------------------- Hilfen

func configRosterJSON(t *testing.T, c *acceptance.Case) map[string]any {
	t.Helper()
	return acceptance.DecodeAny(c, c.RosterConfig()).(map[string]any)
}

func configWriteRawRoster(t *testing.T, c *acceptance.Case, data map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("Roster kodieren: %v", err)
	}
	c.SetConfigText(store.RosterKey, string(encoded))
}

func configDeleteConfig(t *testing.T, c *acceptance.Case, key string) {
	t.Helper()
	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	err = db.Locked(func(tx *store.Tx) error {
		_, err := tx.Exec("DELETE FROM config WHERE key=?", key)
		return err
	})
	if err != nil {
		t.Fatalf("config %s löschen: %v", key, err)
	}
}

func configPromptPath(t *testing.T, c *acceptance.Case, name string) string {
	t.Helper()
	return filepath.Join(c.RosterDir, "prompts", name+".md")
}

func configPromptText(t *testing.T, c *acceptance.Case, name string) (string, bool) {
	t.Helper()
	return c.PromptGet("prompts/" + name + ".md")
}

func configEventTexts(rows []acceptance.Event) []string {
	out := []string{}
	for _, row := range rows {
		out = append(out, row.Text)
	}
	return out
}

func configStringNames(data map[string]any, key string) []string {
	out := []string{}
	for _, row := range acceptance.Objs(data, key) {
		out = append(out, acceptance.Str(row, "name"))
	}
	return out
}

func configAgentRows(payload map[string]any) map[string]map[string]any {
	rows := map[string]map[string]any{}
	for _, row := range acceptance.Objs(payload, "agents") {
		rows[acceptance.Str(row, "name")] = row
	}
	return rows
}

// ------------------------------------------------------------- Roster

func TestConfig_roster_json_mit_abgeleiteten_feldern(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteRoster(map[string]any{
		"agents": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": []any{"omp", "--model=foo/bar", "--max-cost=5"}},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
				"prompt": "prompts/ada.md", "argv": []any{"claude", "--model", "opus"}},
		},
	})
	tid := c.New("Offen")
	c.OK("assign", tid, "zap", "--from", "mensch")
	c.SetTerminals([]map[string]any{
		{"address": "t5", "name": "heddle-zap-t-1", "state": "live", "status": "working"},
		{"address": "t0", "name": "heddle-orchestrator", "state": "live", "status": "idle"},
	})
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal("heddle.db/config.roster", acceptance.Str(payload, "path"))
	c.Equal(4, acceptance.Int(payload, "max_sessions"))
	c.Equal("ada", acceptance.Str(payload, "reviewer"))
	c.Equal("true", acceptance.Str(payload, "orchestrator", "argv", 0))
	c.Equal("prompts/orchestrator.md", acceptance.Str(payload, "orchestrator", "prompt"))
	rows := configAgentRows(payload)
	zap := rows["zap"]
	c.Equal(3, len(acceptance.List(zap, "argv")))
	c.Equal("omp", acceptance.Str(zap, "program"))
	c.Equal("foo/bar", acceptance.Str(zap, "model"))
	c.Equal([]any{"--max-cost=5"}, acceptance.List(zap, "flags"))
	c.Equal("prompts/zap.md", acceptance.Str(zap, "prompt"))
	c.Equal(1, acceptance.Int(zap, "open_tickets"))
	sessions := acceptance.Objs(zap, "sessions")
	c.Equal(1, len(sessions))
	c.Equal("heddle-zap-t-1", acceptance.Str(sessions[0], "name"))
	c.Equal("t5", acceptance.Str(sessions[0], "terminal"))
	c.Equal("working", acceptance.Str(sessions[0], "status"))
	ada := rows["ada"]
	c.Equal("claude", acceptance.Str(ada, "program"))
	c.Equal("opus", acceptance.Str(ada, "model"))
	c.Equal(0, len(acceptance.List(ada, "flags")))
	c.Equal(0, len(acceptance.List(ada, "sessions")))
	c.Equal(0, acceptance.Int(ada, "open_tickets"))

	c.OK("index")
	rosterIndex := map[string]map[string]any{}
	for _, row := range acceptance.Objs(c.Index(), "roster") {
		rosterIndex[acceptance.Str(row, "name")] = row
	}
	c.Equal("omp", acceptance.Str(rosterIndex["zap"], "program"))
	c.Equal("foo/bar", acceptance.Str(rosterIndex["zap"], "model"))
	c.Equal("opus", acceptance.Str(rosterIndex["ada"], "model"))
	text := c.OK("roster").Stdout
	c.Contains(text, "zap")
	c.Contains(text, "ada")
}

func TestConfig_roster_json_ohne_hc(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OKEnv(map[string]string{"PATH": "/usr/bin:/bin"}, "roster", "--json")
	payload := acceptance.DecodeAny(c, result.Stdout).(map[string]any)
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(payload, "agents")))
	c.Equal(0, len(acceptance.List(acceptance.Objs(payload, "agents")[0], "sessions")))
}

func TestConfig_roster_fehlt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	configDeleteConfig(t, c, store.RosterKey)
	result := c.Run("roster", "--json")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Roster fehlt")
	c.Contains(result.Stderr, "heddle.db/config.roster")
}

// ------------------------------------------------------------- Agenten

func TestConfig_agent_add_legt_prompt_und_eintrag_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteRoster(map[string]any{
		"agents": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": []any{"true"}},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c3",
				"prompt": "prompts/ada.md", "argv": []any{"true"}},
		},
	})
	mark := c.Mark()
	result := c.OK("agent", "add", "mira", "--role", "recherche",
		"--argv-json", `["pi", "--model", "sonnet", "--flag"]`, "--from", "mensch")
	c.Contains(result.Stdout, "mira")
	data := configRosterJSON(t, c)
	agents := acceptance.Objs(data, "agents")
	last := agents[len(agents)-1]
	c.Equal("mira", acceptance.Str(last, "name"))
	c.Equal("recherche", acceptance.Str(last, "role"))
	c.Equal("c2", acceptance.Str(last, "color"))
	c.Equal("prompts/mira.md", acceptance.Str(last, "prompt"))
	c.Equal([]any{"pi", "--model", "sonnet", "--flag"}, acceptance.List(last, "argv"))
	text, ok := configPromptText(t, c, "mira")
	c.True(ok, "Prompt mira fehlt")
	c.Contains(text, "mira")
	c.Contains(text, "recherche")
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	mira := configAgentRows(payload)["mira"]
	c.Equal("pi", acceptance.Str(mira, "program"))
	c.Equal("sonnet", acceptance.Str(mira, "model"))
	c.Equal([]any{"--flag"}, acceptance.List(mira, "flags"))
	configs := c.EventsSince(mark, "config")
	c.Equal(1, len(configs))
	c.Contains(configs[0].Text, "mira")
}

func TestConfig_agent_add_erhaelt_unbekannte_felder(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := c.WriteRoster(nil)
	data["extra"] = map[string]any{"a": 1}
	agents := acceptance.Objs(data, "agents")
	agents[1]["note"] = "bleibt"
	configWriteRawRoster(t, c, data)
	c.OK("agent", "add", "mira", "--role", "recherche", "--argv-json", `["pi"]`,
		"--from", "mensch")
	fresh := configRosterJSON(t, c)
	c.Equal(1, acceptance.Int(fresh, "extra", "a"))
	c.Equal("bleibt", acceptance.Str(fresh, "agents", 1, "note"))
	c.Equal([]any{"zap", "ada", "mira"}, names(acceptance.Objs(fresh, "agents")))
}

func TestConfig_agent_add_nutzt_bestehenden_prompt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	before, ok := configPromptText(t, c, "zap")
	c.True(ok, "Prompt zap fehlt")
	c.OK("agent", "rm", "zap", "--from", "mensch")
	c.OK("agent", "add", "zap", "--role", "umsetzer", "--argv-json", `["true"]`,
		"--from", "mensch")
	after, ok := configPromptText(t, c, "zap")
	c.True(ok, "Prompt zap fehlt nach add")
	c.Equal(before, after)
	agents := acceptance.Objs(configRosterJSON(t, c), "agents")
	c.Equal("prompts/zap.md", acceptance.Str(agents[len(agents)-1], "prompt"))
}

func TestConfig_agent_add_mit_prompt_text(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("agent", "add", "mira", "--role", "recherche", "--argv-json", `["pi"]`,
		"--prompt-text", "Eigene Rolle\n", "--from", "mensch")
	text, ok := configPromptText(t, c, "mira")
	c.True(ok, "Prompt mira fehlt")
	c.Equal("Eigene Rolle\n", text)
}

func TestConfig_agent_add_weist_ungueltiges_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	cases := []struct {
		args    []string
		message string
	}{
		{[]string{"add", "Mira", "--role", "r", "--argv-json", `["x"]`}, "ungültig"},
		{[]string{"add", "1zap", "--role", "r", "--argv-json", `["x"]`}, "ungültig"},
		{[]string{"add", strings.Repeat("a", 17), "--role", "r", "--argv-json", `["x"]`}, "ungültig"},
		{[]string{"add", "orchestrator", "--role", "r", "--argv-json", `["x"]`}, "reserviert"},
		{[]string{"add", "mensch", "--role", "r", "--argv-json", `["x"]`}, "reserviert"},
		{[]string{"add", "heddle", "--role", "r", "--argv-json", `["x"]`}, "reserviert"},
		{[]string{"add", "preamble", "--role", "r", "--argv-json", `["x"]`}, "reserviert"},
		{[]string{"add", "zap", "--role", "r", "--argv-json", `["x"]`}, "gibt es schon"},
		{[]string{"add", "mira", "--role", "r", "--argv-json", `["x"]`, "--color", "c9"}, "Farbe"},
		{[]string{"add", "mira", "--role", "r", "--argv-json", "[]"}, "nicht-leere"},
		{[]string{"add", "mira", "--role", "r", "--argv-json", `[""]`}, "leeren Eintrag"},
		{[]string{"add", "mira", "--role", "r", "--argv-json", "[1]"}, "keinen String"},
		{[]string{"add", "mira", "--role", "r", "--argv-json", "kein json"}, "kein gültiges JSON"},
		{[]string{"add", "mira", "--role", " ", "--argv-json", `["x"]`}, "Rolle"},
	}
	before := c.RosterConfig()
	for _, item := range cases {
		args := append([]string{"agent"}, item.args...)
		args = append(args, "--from", "mensch")
		result := c.Run(args...)
		c.NotEqual(0, result.Code)
		c.Contains(result.Stderr, item.message)
		c.Equal(before, c.RosterConfig())
	}
	result := c.Run("agent", "add", "mira", "--role", "r", "--argv-json", `["x"]`)
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "--from")
}

func TestConfig_agent_edit_erhaelt_unbekannte_felder(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := c.WriteRoster(nil)
	data["unknown_top"] = map[string]any{"keep": true}
	acceptance.Objs(data, "agents")[0]["notes"] = "bleibt"
	configWriteRawRoster(t, c, data)
	mark := c.Mark()
	result := c.OK("agent", "edit", "zap", "--role", "pruefer", "--color", "c5",
		"--argv-json", `["claude", "--model", "opus"]`, "--from", "mensch")
	c.Contains(result.Stdout, "zap")
	fresh := configRosterJSON(t, c)
	c.Equal(true, acceptance.Bool(fresh, "unknown_top", "keep"))
	zap := acceptance.Objs(fresh, "agents")[0]
	c.Equal("bleibt", acceptance.Str(zap, "notes"))
	c.Equal("pruefer", acceptance.Str(zap, "role"))
	c.Equal("c5", acceptance.Str(zap, "color"))
	c.Equal([]any{"claude", "--model", "opus"}, acceptance.List(zap, "argv"))
	c.OK("agent", "edit", "zap", "--prompt-text", "Neue Rolle\n", "--from", "mensch")
	prompt, _ := configPromptText(t, c, "zap")
	c.Equal("Neue Rolle\n", prompt)
	c.Equal(2, len(c.EventsSince(mark, "config")))
	result = c.Run("agent", "edit", "zap", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Nichts zu ändern")
	result = c.Run("agent", "edit", "zap", "--color", "c9", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Farbe")
}

func TestConfig_agent_edit_rename_zieht_prompt_und_reviewer_nach(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("agent", "edit", "ada", "--rename", "pruefer", "--from", "mensch")
	data := configRosterJSON(t, c)
	c.Equal([]any{"zap", "pruefer"}, names(acceptance.Objs(data, "agents")))
	c.Equal("pruefer", acceptance.Str(data, "reviewer"))
	c.Equal("prompts/pruefer.md", acceptance.Str(data, "agents", 1, "prompt"))
	_, ok := configPromptText(t, c, "pruefer")
	c.True(ok, "Prompt pruefer fehlt")
	_, ok = configPromptText(t, c, "ada")
	c.False(ok, "Prompt ada existiert noch")
}

func TestConfig_agent_edit_rename_verweigert_bei_arbeit(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	before := c.RosterConfig()
	c.SetLive(map[string]string{"heddle-zap-t-1": "t5"})
	result := c.Run("agent", "edit", "zap", "--rename", "zoe", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "nicht umbenannt")
	c.Contains(result.Stderr, "laufende Sessions: heddle-zap-t-1")
	c.Equal(before, c.RosterConfig())

	c.SetLive(map[string]string{})
	tid := c.New("Offen")
	c.OK("assign", tid, "zap", "--from", "mensch")
	result = c.Run("agent", "edit", "zap", "--rename", "zoe", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "offene Tickets: "+tid+" (draft)")

	result = c.Run("agent", "edit", "zap", "--rename", "ada", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "gibt es schon")
	result = c.Run("agent", "edit", "zap", "--rename", "Zoe", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "ungültig")
}

func TestConfig_agent_rm_entfernt_nur_freie_agenten(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	mark := c.Mark()
	result := c.Run("agent", "rm", "ada", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Prüfer")
	result = c.OK("agent", "rm", "zap", "--from", "mensch")
	c.Equal([]any{"ada"}, names(acceptance.Objs(configRosterJSON(t, c), "agents")))
	c.Contains(result.Stdout, "prompts/zap.md")
	_, ok := configPromptText(t, c, "zap")
	c.True(ok, "Prompt zap wurde entfernt")
	c.Equal(1, len(c.EventsSince(mark, "config")))
}

func TestConfig_agent_rm_nennt_alle_gruende(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Offen")
	c.OK("assign", tid, "ada", "--from", "mensch")
	c.SetLive(map[string]string{"heddle-ada-t-1": "t5"})
	result := c.Run("agent", "rm", "ada", "--from", "mensch")
	c.NotEqual(0, result.Code)
	for _, part := range []string{"Prüfer", tid + " (draft)", "heddle-ada-t-1"} {
		c.Contains(result.Stderr, part)
	}
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(configRosterJSON(t, c), "agents")))
}

// ------------------------------------------------------------- Einstellungen

func TestConfig_settings_set_max_sessions_und_reviewer(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	mark := c.Mark()
	c.OK("settings", "set", "max_sessions", "3", "--from", "mensch")
	c.Equal(3, acceptance.Int(configRosterJSON(t, c), "max_sessions"))
	c.OK("settings", "set", "reviewer", "zap", "--from", "mensch")
	c.Equal("zap", acceptance.Str(configRosterJSON(t, c), "reviewer"))
	texts := configEventTexts(c.EventsSince(mark, "config"))
	c.Equal([]string{"max_sessions: 4 → 3", "reviewer: zap"}, texts)
	for _, value := range []string{"0", "17", "viele"} {
		result := c.Run("settings", "set", "max_sessions", value, "--from", "mensch")
		c.NotEqual(0, result.Code)
		c.Contains(result.Stderr, "max_sessions")
	}
	result := c.Run("settings", "set", "reviewer", "fremd", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Roster")
	result = c.Run("settings", "set", "quatsch", "1", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Unbekannte Einstellung")
}

func TestConfig_settings_orchestrator_argv_erhaelt_felder(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	data := c.WriteRoster(nil)
	acceptance.Obj(data, "orchestrator")["extra"] = "bleibt"
	data["unknown"] = []any{1, 2}
	configWriteRawRoster(t, c, data)
	c.OK("settings", "set", "orchestrator_argv",
		`["omp", "--approval-mode=always-ask-cached"]`, "--from", "mensch")
	fresh := configRosterJSON(t, c)
	c.Equal([]any{"omp", "--approval-mode=always-ask-cached"},
		acceptance.List(fresh, "orchestrator", "argv"))
	c.Equal("bleibt", acceptance.Str(fresh, "orchestrator", "extra"))
	c.Equal("prompts/orchestrator.md", acceptance.Str(fresh, "orchestrator", "prompt"))
	c.Equal(1, acceptance.Int(fresh, "unknown", 0))
	c.Equal(2, acceptance.Int(fresh, "unknown", 1))
	result := c.Run("settings", "set", "orchestrator_argv", "[]", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "nicht-leere")
}

// ------------------------------------------------------------- Prompts

func TestConfig_prompt_list_und_show(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("prompt", "list", "--json"))
	c.Equal([]any{"orchestrator", "preamble", "zap", "ada"}, names(rows))
	kinds := []any{}
	for _, row := range rows {
		kinds = append(kinds, acceptance.Str(row, "kind"))
	}
	c.Equal([]any{"orchestrator", "preamble", "agent", "agent"}, kinds)
	preamble := rows[1]
	c.Equal("prompts/preamble.md", acceptance.Str(preamble, "path"))
	preambleText, _ := configPromptText(t, c, "preamble")
	c.Equal(len([]byte(preambleText)), acceptance.Int(preamble, "bytes"))
	c.Equal([]any{"id", "title", "agent", "role", "worktree", "branch", "base", "reviewer"},
		acceptance.List(preamble, "placeholders"))
	c.Equal(0, len(acceptance.List(rows[0], "placeholders")))
	c.Equal(preambleText, c.OK("prompt", "show", "preamble").Stdout)
	c.Contains(c.OK("prompt", "show", "zap").Stdout, "Zap-Rolle")
	c.Contains(c.OK("prompt", "show", "orchestrator").Stdout, "Orchestrator-Rolle")
	result := c.Run("prompt", "show", "fremd")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "orchestrator, preamble, zap, ada")

	db, err := store.OpenHome(c.Home)
	if err != nil {
		t.Fatalf("Ablage: %v", err)
	}
	defer db.Close()
	if err := db.Locked(func(tx *store.Tx) error {
		return db.PromptDelete(tx, "prompts/ada.md")
	}); err != nil {
		t.Fatalf("Prompt löschen: %v", err)
	}
	rows = acceptance.DecodeJSON[[]map[string]any](c, c.OK("prompt", "list", "--json"))
	byName := map[string]map[string]any{}
	for _, row := range rows {
		byName[acceptance.Str(row, "name")] = row
	}
	c.Equal(0, acceptance.Int(byName["ada"], "bytes"))
	c.Equal(0, len(acceptance.List(byName["ada"], "placeholders")))
}

func TestConfig_prompt_set_warnt_bei_unbekannten_platzhaltern(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	mark := c.Mark()
	result := c.OK("prompt", "set", "preamble", "--text",
		"# {id} von {agent}\n\nUnbekannt: {quatsch}\n", "--from", "mensch")
	c.Contains(result.Stderr, "Warnung")
	c.Contains(result.Stderr, "{quatsch}")
	c.Contains(result.Stderr, "bekannt sind")
	text, _ := configPromptText(t, c, "preamble")
	c.Equal("# {id} von {agent}\n\nUnbekannt: {quatsch}\n", text)
	configs := c.EventsSince(mark, "config")
	c.Equal(1, len(configs))
	c.Contains(configs[0].Text, "preamble")
	result = c.OK("prompt", "set", "zap", "--text", "Nur {id}\n", "--from", "mensch")
	c.NotContains(result.Stderr, "Warnung")
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("prompt", "list", "--json"))
	byName := map[string]map[string]any{}
	for _, row := range rows {
		byName[acceptance.Str(row, "name")] = row
	}
	c.Equal([]any{"id"}, acceptance.List(byName["zap"], "placeholders"))
	c.Equal([]any{"id", "agent", "quatsch"}, acceptance.List(byName["preamble"], "placeholders"))
}

func TestConfig_prompt_je_team_und_blueprint_ausserhalb_des_ersten_teams(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("roster", "--json")
	data := configRosterJSON(t, c)
	data["teams"] = append(acceptance.List(data, "teams"), map[string]any{
		"name":  "zweit",
		"repos": []any{c.Path("zweit-repo")},
		"orchestrator": map[string]any{"argv": []any{"true"},
			"prompt": "prompts/zweit-orchestrator.md"},
		"members":      []any{map[string]any{"blueprint": "ada"}, map[string]any{"blueprint": "nur"}},
		"reviewer":     "ada",
		"max_sessions": 2,
	})
	data["blueprints"] = append(acceptance.List(data, "blueprints"), map[string]any{
		"name": "nur", "role": "recherche", "color": "c6",
		"prompt": "prompts/nur.md", "argv": []any{"true"},
	})
	data["max_sessions_total"] = 6
	configWriteRawRoster(t, c, data)
	c.SetPrompt("prompts/zweit-orchestrator.md", "Zweites Team.\n")
	c.SetPrompt("prompts/nur.md", "Nur-Rolle.\n")

	c.Equal("Zweites Team.\n", c.OK("prompt", "show", "orchestrator", "--team", "zweit").Stdout)
	c.Contains(c.OK("prompt", "show", "orchestrator").Stdout, "Orchestrator-Rolle")
	c.Equal("Nur-Rolle.\n", c.OK("prompt", "show", "nur").Stdout)

	c.OK("prompt", "set", "orchestrator", "--team", "zweit", "--text",
		"Neu für zwei.\n", "--from", "mensch")
	text, _ := configPromptText(t, c, "zweit-orchestrator")
	c.Equal("Neu für zwei.\n", text)
	text, _ = configPromptText(t, c, "orchestrator")
	c.Contains(text, "Orchestrator-Rolle")
	result := c.Run("prompt", "show", "orchestrator", "--team", "fehlt")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Unbekanntes Team")
}

// ------------------------------------------------------------- Orchestrator

func TestConfig_status_json_ohne_lauf(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("orchestrator", "status", "--json"))
	c.Equal(map[string]any{
		"team": "herdr-app", "live": false,
		"name": "heddle-herdr-app-orchestrator", "terminal": nil,
		"status": nil, "started_at": nil, "start": nil,
	}, payload)
	c.Contains(c.OK("orchestrator", "status").Stdout, "läuft nicht")
}

func TestConfig_status_json_mit_lauf(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("orchestrator", "start")
	c.SetTerminals([]map[string]any{
		{"address": "t0", "name": "heddle-orchestrator", "state": "live", "status": "working"},
	})
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("orchestrator", "status", "--json"))
	c.True(acceptance.Bool(payload, "live"), "live fehlt")
	c.Equal("t0", acceptance.Str(payload, "terminal"))
	c.Equal("working", acceptance.Str(payload, "status"))
	if _, ok := payload["started_at"].(json.Number); !ok {
		c.T.Fatalf("started_at ist keine Zahl: %#v", payload["started_at"])
	}
	c.Contains(c.OK("orchestrator", "status").Stdout, "läuft (t0)")
}

func TestConfig_status_ohne_hc(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OKEnv(map[string]string{"PATH": "/usr/bin:/bin"}, "orchestrator", "status", "--json")
	payload := acceptance.DecodeAny(c, result.Stdout).(map[string]any)
	c.False(acceptance.Bool(payload, "live"), "live trotz fehlendem hc")
}

func TestConfig_restart_bricht_ab_wenn_kill_scheitert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetLive(map[string]string{"heddle-herdr-app-orchestrator": "t0"})
	c.ClearLog()
	result := c.FailEnv(map[string]string{"HC_KILL_FAIL": "1"},
		"orchestrator", "restart", "--from", "mensch")
	c.Contains(result.Stderr, "ließ sich nicht beenden")
	c.Equal(0, len(c.HCCalls("run")))
}

func TestConfig_restart_mit_from(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetLive(map[string]string{"heddle-orchestrator": "t0"})
	mark := c.Mark()
	c.ClearLog()
	result := c.OK("orchestrator", "restart", "--from", "mensch")
	c.Contains(result.Stdout, "neu gestartet")
	calls := c.ReadFile(c.HCLog)
	c.Contains(calls, `"kill"`)
	c.Contains(calls, `"run"`)
	kinds := []any{}
	for _, row := range c.EventsSince(mark, "") {
		kinds = append(kinds, row.Kind)
	}
	c.True(contains(configStrings(kinds), "config"), "config fehlt in %v", kinds)
	c.True(contains(configStrings(kinds), "orchestrator"), "orchestrator fehlt in %v", kinds)
	result = c.Run("orchestrator", "restart")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "--from")
}

func configStrings(values []any) []string {
	out := []string{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// ------------------------------------------------------------- Repos

func TestConfig_repos_json_aus_tickets_und_add(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	second := c.MakeRepo("zwei")
	plain := c.Path("kein-repo")
	if err := os.MkdirAll(plain, 0o777); err != nil {
		t.Fatalf("plain: %v", err)
	}
	c.NewIn("Ticket mit Repo", repo, "")
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK(
		"repos", "--json", "--add", second, plain, repo))
	paths := []string{}
	for _, row := range rows {
		paths = append(paths, acceptance.Str(row, "path"))
	}
	sorted := []string{realPath(t, repo), realPath(t, second)}
	if sorted[0] > sorted[1] {
		sorted[0], sorted[1] = sorted[1], sorted[0]
	}
	c.Equal(sorted, paths)
	c.Equal(len(paths), len(configUniqueStrings(paths)))
	first := map[string]any{}
	for _, row := range rows {
		if acceptance.Str(row, "path") == realPath(t, repo) {
			first = row
		}
	}
	c.Equal("main", acceptance.Str(first, "branch"))
	c.Equal(1, acceptance.Int(first, "open_tickets"))
	c.Equal(false, acceptance.Bool(first, "verify_exists"))
	c.Equal(false, acceptance.Bool(first, "lessons_exists"))
	secondRow := map[string]any{}
	for _, row := range rows {
		if acceptance.Str(row, "path") != acceptance.Str(first, "path") {
			secondRow = row
		}
	}
	c.Equal(0, acceptance.Int(secondRow, "open_tickets"))
	c.Contains(c.OK("repos", "--add", second).Stdout, realPath(t, second))
}

func configUniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func TestConfig_repo_show_set_und_test(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	data := acceptance.DecodeJSON[map[string]any](c, c.OK("repo", "show", repo, "--json"))
	c.Equal(realPath(t, repo), acceptance.Str(data, "path"))
	c.Equal("main", acceptance.Str(data, "branch"))
	c.Equal(false, acceptance.Bool(data, "verify", "exists"))
	c.True(acceptance.Get(data, "verify", "text") == nil, "verify.text: %v", acceptance.Get(data, "verify", "text"))
	c.Equal(false, acceptance.Bool(data, "lessons", "exists"))
	c.True(acceptance.Get(data, "lessons", "text") == nil, "lessons.text: %v", acceptance.Get(data, "lessons", "text"))

	mark := c.Mark()
	c.OK("repo", "set", repo, "verify", "--text", "#!/bin/sh\necho 'ok'\nexit 0\n", "--from", "mensch")
	script := filepath.Join(repo, ".fabric", "verify.sh")
	c.True(acceptance.Exists(script), "verify.sh fehlt")
	c.AssertMode(script, 0o755)
	c.AssertMode(filepath.Join(repo, ".fabric"), 0o755)
	c.OK("repo", "set", repo, "lessons", "--text", "# Notizen\n", "--from", "mensch")
	lessons := filepath.Join(repo, ".fabric", "lessons.md")
	c.AssertMode(lessons, 0o644)
	c.Equal(2, len(c.EventsSince(mark, "config")))

	shown := acceptance.DecodeJSON[map[string]any](c, c.OK("repo", "show", repo, "--json"))
	c.True(acceptance.Bool(shown, "verify", "exists"), "verify fehlt")
	c.Contains(acceptance.Str(shown, "verify", "text"), "echo 'ok'")
	c.Equal("# Notizen\n", acceptance.Str(shown, "lessons", "text"))

	result := c.OK("repo", "test", repo, "--json")
	c.Equal(0, acceptance.Int(acceptance.DecodeAny(c, result.Stdout), "exit"))
	text := c.OK("repo", "test", repo).Stdout
	c.Contains(text, "Exit 0")
	c.Contains(text, "ok")
}

func TestConfig_repo_test_ohne_skript_und_mit_fehler(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	result := c.Run("repo", "test", repo, "--json")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Prüfskript fehlt")
	c.Contains(result.Stderr, "verify.sh")
	all := []string{}
	for number := 1; number <= 50; number++ {
		all = append(all, "zeile "+itoa(number))
	}
	body := "#!/bin/sh\ncat <<'EOF'\n" + strings.Join(all, "\n") + "\nEOF\nexit 3\n"
	c.OK("repo", "set", repo, "verify", "--text", body, "--from", "mensch")
	result = c.OK("repo", "test", repo, "--json")
	payload := acceptance.DecodeAny(c, result.Stdout).(map[string]any)
	c.Equal(3, acceptance.Int(payload, "exit"))
	tail := strings.Split(acceptance.Str(payload, "tail"), "\n")
	c.Equal(40, len(tail))
	c.Equal("zeile 11", tail[0])
	c.Equal("zeile 50", tail[len(tail)-1])
}

func TestConfig_repo_set_verweigert_symlink_fabric(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	outside := c.Path("aussen")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatalf("aussen: %v", err)
	}
	c.Symlink(outside, filepath.Join(repo, ".fabric"))
	for _, kind := range []string{"verify", "lessons"} {
		result := c.Run("repo", "set", repo, kind, "--text", "x", "--from", "mensch")
		c.NotEqual(0, result.Code)
		c.Contains(result.Stderr, "kein echtes Verzeichnis")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatalf("aussen lesen: %v", err)
	}
	c.Equal(0, len(entries))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(outside)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		c.Equal(os.FileMode(0o700), info.Mode().Perm())
	}
}

func TestConfig_repo_set_laesst_bestehende_rechte(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows kennt keine Unix-Dateirechte (0o700)")
	}
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	folder := filepath.Join(repo, ".fabric")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("fabric: %v", err)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	c.OK("repo", "set", repo, "lessons", "--text", "x", "--from", "mensch")
	info, err := os.Stat(folder)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	c.Equal(os.FileMode(0o700), info.Mode().Perm())
}

func TestConfig_repo_set_verweigert_ziel_ausserhalb(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	if err := os.MkdirAll(filepath.Join(repo, ".fabric"), 0o777); err != nil {
		t.Fatalf("fabric: %v", err)
	}
	outside := c.Path("ziel.sh")
	c.WriteFile(outside, "bleibt\n")
	c.Symlink(outside, filepath.Join(repo, ".fabric", "verify.sh"))
	result := c.Run("repo", "set", repo, "verify", "--text", "neu\n", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "außerhalb")
	c.Equal("bleibt\n", c.ReadFile(outside))
}

func TestConfig_repo_befehle_nutzen_den_haupt_checkout(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	linked := c.Path("linked")
	c.GitOut(repo, "worktree", "add", "-q", linked, "-b", "neben")
	shown := acceptance.DecodeJSON[map[string]any](c, c.OK("repo", "show", linked, "--json"))
	c.Equal(realPath(t, repo), acceptance.Str(shown, "path"))
	rows := acceptance.DecodeJSON[[]map[string]any](c, c.OK("repos", "--json", "--add", linked))
	paths := []string{}
	for _, row := range rows {
		paths = append(paths, acceptance.Str(row, "path"))
	}
	c.Equal([]string{realPath(t, repo)}, paths)
	c.OK("repo", "set", linked, "verify", "--text", "#!/bin/sh\nexit 0\n", "--from", "mensch")
	c.True(acceptance.Exists(filepath.Join(repo, ".fabric", "verify.sh")), "verify.sh fehlt im Haupt-Checkout")
	c.False(acceptance.Exists(filepath.Join(linked, ".fabric")), ".fabric im verlinkten Worktree")
	result := c.OK("repo", "test", linked, "--json")
	c.Equal(0, acceptance.Int(acceptance.DecodeAny(c, result.Stdout), "exit"))
}

func TestConfig_repo_verweigert_ausserhalb_von_git(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	folder := c.Path("nur-ordner")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatalf("ordner: %v", err)
	}
	result := c.Run("repo", "set", folder, "verify", "--text", "x", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "keine Git-Wurzel")
	result = c.Run("repo", "show", folder, "--json")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "keine Git-Wurzel")
	result = c.Run("repo", "test", folder)
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "keine Git-Wurzel")
	repo := c.MakeRepo("repo")
	result = c.Run("repo", "set", repo, "quatsch", "--text", "x", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "ungültige Auswahl")
}

// ------------------------------------------------------------- Ticketpflege

func TestConfig_link_remove(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	first := c.New("A")
	second := c.New("B")
	third := c.New("C")
	c.OK("link", first, "--blocked-by", second, third, "--from", "mensch")
	mark := c.Mark()
	result := c.OK("link", first, "--remove", second, "--from", "mensch")
	c.Contains(result.Stdout, third)
	c.Equal([]any{third}, []any{acceptance.Str(c.Ticket(first), "blocked_by", 0)})
	c.Equal(1, len(c.EventsSince(mark, "config")))
	result = c.Run("link", first, "--remove", second, "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "nichts zu entfernen")
	c.Equal([]any{third}, []any{acceptance.Str(c.Ticket(first), "blocked_by", 0)})
}

func TestConfig_new_no_wake_legt_nur_entwurf(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.ClearLog()
	mark := c.Mark()
	result := c.OK("new", "Nur ein Entwurf", "--no-wake", "--repo", c.DefaultRepo())
	tid := configLastLine(result.Stdout)
	ticket := c.Ticket(tid)
	c.Equal("draft", acceptance.Str(ticket, "status"))
	c.Equal(0, len(acceptance.List(ticket, "comments")))
	c.Equal(0, len(c.WakeSince(mark, "")))
	c.Equal(0, len(c.HCCalls("run")))
	created := c.EventsSince(mark, "created")
	c.Equal(tid, created[len(created)-1].Ticket)
}

func configLastLine(text string) string {
	parts := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(parts[len(parts)-1])
}

// ------------------------------------------------------------- Freitext

var configMarks = []string{"-wichtig", "---"}

func TestConfig_new_nimmt_fuehrende_striche(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	for _, mark := range configMarks {
		result := c.OK("new", "--no-wake", "--repo", c.DefaultRepo(), "--", mark)
		ticket := c.Ticket(configLastLine(result.Stdout))
		c.Equal(mark, acceptance.Str(ticket, "title"))
		c.Equal("## Auftrag\n"+mark, acceptance.Str(ticket, "body"))
	}
}

func TestConfig_comment_nimmt_dashdash(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Kommentar")
	for _, mark := range configMarks {
		c.OK("comment", tid, "--from", "zap", "--", mark)
		comments := acceptance.Objs(c.Ticket(tid), "comments")
		c.Equal(mark, acceptance.Str(comments[len(comments)-1], "text"))
	}
}

func TestConfig_edit_optionen_mit_gleichheitszeichen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Titel")
	reversed := []string{configMarks[1], configMarks[0]}
	for index, title := range configMarks {
		c.OK("edit", tid, "--title="+title, "--body="+reversed[index], "--from", "mensch")
		ticket := c.Ticket(tid)
		c.Equal(title, acceptance.Str(ticket, "title"))
		c.Equal(reversed[index], acceptance.Str(ticket, "body"))
	}
}

func TestConfig_prompt_set_und_repo_set_mit_gleichheitszeichen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	for _, mark := range configMarks {
		c.OK("prompt", "set", "preamble", "--text="+mark+"\n", "--from", "mensch")
		text, _ := configPromptText(t, c, "preamble")
		c.Equal(mark+"\n", text)
	}
	repo := c.MakeRepo("repo")
	for _, mark := range configMarks {
		c.OK("repo", "set", repo, "lessons", "--text="+mark, "--from", "mensch")
		c.Equal(mark, c.ReadFile(filepath.Join(repo, ".fabric", "lessons.md")))
	}
}

func TestConfig_wake_nimmt_dashdash(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Hand")
	for _, mark := range configMarks {
		result := c.OK("wake", tid, "mensch", "--from", "zap", "--", mark)
		c.Contains(result.Stdout, "@mensch: unterdrückt: mensch")
	}
}

func TestConfig_wake_schickt_den_text_mit(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Hand")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	for _, mark := range configMarks {
		c.OK("wake", tid, "zap", "--from", "mensch", "--", mark)
		sends := c.HCCalls("send")
		last := sends[len(sends)-1]
		c.Contains(last[len(last)-1], "„"+mark+"“")
	}
}

func TestConfig_wake_ohne_dashdash_bleibt_moeglich(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := c.New("Hand")
	c.OK("wake", tid, "mensch", "--from", "zap")
	c.SetLive(map[string]string{"heddle-zap-t-1": "t7"})
	c.OK("wake", tid, "zap", "--from", "mensch", "hallo welt")
	sends := c.HCCalls("send")
	last := sends[len(sends)-1]
	c.Contains(last[len(last)-1], "„hallo welt“")
}

func TestConfig_verdict_und_handover_nehmen_dashdash(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	_, tid, worktree := c.ReadyTicket("Kurzer Titel")
	c.CommitIn(worktree, "aenderung.txt", "inhalt\n")
	c.PassingVerify(worktree, true)
	c.OK("verify", tid)
	for _, mark := range configMarks {
		c.OK("verdict", tid, "pass", "--from", "ada", "--", mark)
		c.Equal(mark, acceptance.Str(c.Ticket(tid), "verdict", "summary"))
	}
	result := c.OK("handover", tid, "--from", "zap", "--", "---")
	c.Contains(result.Stdout, "übergeben")
	comments := acceptance.Objs(c.Ticket(tid), "comments")
	c.Equal("---", acceptance.Str(comments[len(comments)-1], "text"))
}

func TestConfig_reject_und_drop_nehmen_dashdash(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	for _, mark := range configMarks {
		tid := c.New("Zurück")
		c.PatchTicket(tid, map[string]any{"status": "review"})
		c.OK("reject", tid, "--", mark)
		ticket := c.Ticket(tid)
		c.Equal("doing", acceptance.Str(ticket, "status"))
		comments := acceptance.Objs(ticket, "comments")
		c.Equal(mark, acceptance.Str(comments[len(comments)-1], "text"))
		tid = c.New("Weg")
		c.OK("drop", tid, "--from", "zap", "--", mark)
		ticket = c.Ticket(tid)
		c.Equal("dropped", acceptance.Str(ticket, "status"))
		comments = acceptance.Objs(ticket, "comments")
		c.Equal(mark, acceptance.Str(comments[len(comments)-1], "text"))
	}
}

// ------------------------------------------------------------- Version

func TestConfig_version_nennt_datum_und_head(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("--version")
	c.Regex(`^heddle \S+ · (\d{4}-\d{2}-\d{2}|unbekannt) · ([0-9a-f]{7,}|ohne Git)`,
		strings.TrimSpace(result.Stdout))
}

// ------------------------------------------------------------- AutoCommit

func configGitRosterRepo(t *testing.T, c *acceptance.Case) {
	t.Helper()
	c.GitOut(c.RosterDir, "init", "-q", "-b", "main")
	c.GitOut(c.RosterDir, "config", "user.email", "test@example.com")
	c.GitOut(c.RosterDir, "config", "user.name", "Test")
	c.GitOut(c.RosterDir, "add", "roster.json", "prompts")
	c.GitOut(c.RosterDir, "commit", "-qm", "start")
}

func configRosterHead(c *acceptance.Case) string {
	return c.GitOut(c.RosterDir, "rev-parse", "HEAD")
}

func configRosterStatus(c *acceptance.Case) string {
	return c.GitOut(c.RosterDir, "status", "--porcelain")
}

func TestConfig_settings_aendern_nur_die_db(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	configGitRosterRepo(t, c)
	c.WriteFile(configPromptPath(t, c, "ada"), "lokal\n")
	before := configRosterHead(c)
	c.OK("settings", "set", "max_sessions", "5", "--from", "mensch")
	c.Equal(before, configRosterHead(c))
	c.Equal(5, acceptance.Int(configRosterJSON(t, c), "max_sessions"))
	c.Equal("M prompts/ada.md", configRosterStatus(c))
}

func TestConfig_prompt_set_aendert_nur_die_db(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	configGitRosterRepo(t, c)
	c.WriteFile(configPromptPath(t, c, "ada"), "lokal\n")
	before := configRosterHead(c)
	c.OK("prompt", "set", "zap", "--text", "Neuer Text\n", "--from", "mensch")
	c.Equal(before, configRosterHead(c))
	text, _ := configPromptText(t, c, "zap")
	c.Equal("Neuer Text\n", text)
	c.Equal("M prompts/ada.md", configRosterStatus(c))
}

func TestConfig_agent_add_und_rename_committen_nichts(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	configGitRosterRepo(t, c)
	before := configRosterHead(c)
	c.OK("agent", "add", "mira", "--role", "recherche", "--argv-json", `["true"]`,
		"--from", "mensch")
	c.OK("agent", "edit", "ada", "--rename", "pruefer", "--from", "mensch")
	c.Equal(before, configRosterHead(c))
	c.Equal("", configRosterStatus(c))
	_, ok := configPromptText(t, c, "mira")
	c.True(ok, "Prompt mira fehlt")
	_, ok = configPromptText(t, c, "ada")
	c.False(ok, "Prompt ada existiert noch")
	_, ok = configPromptText(t, c, "pruefer")
	c.True(ok, "Prompt pruefer fehlt")
}

// ------------------------------------------------------------- Migration

func TestConfig_migration_beim_lesen_schreibt_einmal(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	legacy := map[string]any{
		"max_sessions": 10,
		"reviewer":     "ada",
		"orchestrator": map[string]any{
			"argv": []any{"true"}, "prompt": "prompts/orchestrator.md",
		},
		"agents": []any{
			map[string]any{"name": "zap", "role": "umsetzer", "color": "c1",
				"prompt": "prompts/zap.md", "argv": []any{"true"}},
			map[string]any{"name": "ada", "role": "pruefer", "color": "c2",
				"prompt": "prompts/ada.md", "argv": []any{"true"}},
		},
	}
	configWriteRawRoster(t, c, legacy)
	configGitRosterRepo(t, c)
	c.OK("roster", "--json")
	data := configRosterJSON(t, c)
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(data, "blueprints")))
	team := acceptance.Objs(data, "teams")[0]
	c.Equal("herdr-app", acceptance.Str(team, "name"))
	c.Equal([]any{realPath(t, filepath.Join(c.FakeHome, ".config", "herdr-app"))},
		acceptance.List(team, "repos"))
	c.Equal([]any{"zap", "ada"}, blueprintNames(acceptance.Objs(team, "members")))
	c.Equal("ada", acceptance.Str(team, "reviewer"))
	c.Equal(10, acceptance.Int(team, "max_sessions"))
	c.Equal(10, acceptance.Int(data, "max_sessions"))
	c.Equal(10, acceptance.Int(data, "max_sessions_total"))
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(data, "agents")))

	raw := c.ReadFile(c.RosterPath)
	c.OK("roster", "--json")
	c.Equal(raw, c.ReadFile(c.RosterPath))
	c.Equal("1", c.GitOut(c.RosterDir, "rev-list", "--count", "HEAD"))
	c.Equal(data, configRosterJSON(t, c))
}

// ------------------------------------------------------------- Blaupausen

func TestConfig_edit_erhaelt_zusatzfelder_und_zieht_rename_nach(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("roster", "--json")
	data := configRosterJSON(t, c)
	acceptance.Objs(data, "blueprints")[0]["note"] = "bleibt"
	configWriteRawRoster(t, c, data)

	result := c.OK("blueprint", "edit", "zap", "--role", "bauleiter",
		"--argv-json", `["claude", "--model", "opus"]`, "--from", "mensch")
	c.Contains(result.Stdout, "Blaupause „zap“ geändert")
	fresh := configRosterJSON(t, c)
	zap := acceptance.Objs(fresh, "blueprints")[0]
	c.Equal("bleibt", acceptance.Str(zap, "note"))
	c.Equal("bauleiter", acceptance.Str(zap, "role"))
	c.Equal([]any{"claude", "--model", "opus"}, acceptance.List(zap, "argv"))

	c.OK("blueprint", "edit", "ada", "--rename", "pruefer", "--from", "mensch")
	fresh = configRosterJSON(t, c)
	team := acceptance.Objs(fresh, "teams")[0]
	c.Equal("pruefer", acceptance.Str(team, "reviewer"))
	c.Equal([]any{"zap", "pruefer"}, blueprintNames(acceptance.Objs(team, "members")))
	c.Equal("pruefer", acceptance.Str(fresh, "reviewer"))
	c.Equal([]any{"zap", "pruefer"}, names(acceptance.Objs(fresh, "blueprints")))
	_, ok := configPromptText(t, c, "pruefer")
	c.True(ok, "Prompt pruefer fehlt")
	_, ok = configPromptText(t, c, "ada")
	c.False(ok, "Prompt ada existiert noch")
}

func TestConfig_rename_mit_eigenem_promptpfad(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("roster", "--json")
	data := configRosterJSON(t, c)
	acceptance.Objs(data, "blueprints")[0]["prompt"] = "prompts/shared.md"
	configWriteRawRoster(t, c, data)
	result := c.OK("blueprint", "edit", "zap", "--rename", "zoe", "--from", "mensch")
	c.Contains(result.Stdout, "Name zap → zoe")
	fresh := configRosterJSON(t, c)
	c.Equal([]any{"zoe", "ada"}, names(acceptance.Objs(fresh, "blueprints")))
	c.Equal("prompts/shared.md", acceptance.Str(fresh, "blueprints", 0, "prompt"))
}

func TestConfig_rm_verweigert_genutzte_und_entfernt_freie(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("roster", "--json")
	before := c.RosterConfig()
	result := c.Run("blueprint", "rm", "zap", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Blaupause „zap“ wird im Team „herdr-app“ genutzt")
	c.Equal(before, c.RosterConfig())

	c.OK("blueprint", "add", "nina", "--role", "hilfe", "--argv-json", `["true"]`,
		"--from", "mensch")
	result = c.OK("blueprint", "rm", "nina", "--from", "mensch")
	c.Contains(result.Stdout, "prompts/nina.md")
	c.False(contains(configStringNames(configRosterJSON(t, c), "blueprints"), "nina"),
		"nina ist noch Blaupause")
	_, ok := configPromptText(t, c, "nina")
	c.True(ok, "Prompt nina fehlt")
}

// ------------------------------------------------------------- Teams

func configAddTeam(t *testing.T, c *acceptance.Case, name, repo string) {
	t.Helper()
	c.OK("team", "add", name, "--repo", repo, "--members-json", `[{"blueprint": "zap"}]`,
		"--orchestrator-argv-json", `["true"]`, "--reviewer", "zap", "--from", "mensch")
}

func TestConfig_edit_aendert_team_und_rm_entfernt_es(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	configAddTeam(t, c, "zwei", repo)
	other := c.MakeRepo("neu-repo")
	members := `[{"blueprint": "zap", "model": "klein", "max_cost": 7}]`
	result := c.OK("team", "edit", "zwei", "--repo", other, "--members-json", members,
		"--reviewer", "zap", "--max-sessions", "5",
		"--orchestrator-argv-json", `["claude"]`,
		"--orchestrator-prompt", "prompts/zwei.md", "--from", "mensch")
	c.Contains(result.Stdout, "Team zwei geändert")

	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal("herdr-app", acceptance.Str(payload, "team"))
	row := acceptance.Objs(payload, "teams")[1]
	c.Equal("zwei", acceptance.Str(row, "name"))
	c.Equal([]any{realPath(t, other)}, acceptance.List(row, "repos"))
	c.Equal([]any{"klein"}, []any{acceptance.Str(row, "members", 0, "model")})
	c.Equal(7, acceptance.Int(row, "members", 0, "max_cost"))
	c.Equal("zap", acceptance.Str(row, "reviewer"))
	c.Equal(5, acceptance.Int(row, "max_sessions"))
	c.Equal([]any{"claude"}, acceptance.List(row, "orchestrator", "argv"))
	c.Equal("prompts/zwei.md", acceptance.Str(row, "orchestrator", "prompt"))
	c.True(strings.Contains(strings.Join(acceptance.Strs(row, "agents", 0, "argv"), " "), "--model=klein"),
		"argv ohne Modell: %v", acceptance.List(row, "agents", 0, "argv"))

	c.OK("team", "rm", "zwei", "--from", "mensch")
	c.Equal([]any{"herdr-app"}, names(acceptance.Objs(configRosterJSON(t, c), "teams")))
}

func TestConfig_rm_des_letzten_teams_bleibt_entfernt(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("roster", "--json")
	c.OK("team", "rm", "herdr-app", "--from", "mensch")
	data := configRosterJSON(t, c)
	c.Equal(0, len(acceptance.List(data, "teams")))
	c.Equal(0, len(acceptance.List(data, "agents")))
	c.Equal("", acceptance.Str(data, "reviewer"))
	raw := c.RosterConfig()
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.True(acceptance.Get(payload, "team") == nil, "team = %v", acceptance.Get(payload, "team"))
	c.Equal(0, len(acceptance.List(payload, "agents")))
	c.Equal(raw, c.RosterConfig())
}

func TestConfig_default_prompt_je_team_und_set_aendert_nur_ein_team(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	configAddTeam(t, c, "zwei", repo)
	herdrBefore, _ := configPromptText(t, c, "orchestrator")
	zwei, ok := configPromptText(t, c, "orchestrator-zwei")
	c.True(ok, "Prompt orchestrator-zwei fehlt")
	c.Equal(herdrBefore, zwei)

	c.OK("prompt", "set", "orchestrator", "--team", "zwei", "--text",
		"Nur für zwei.\n", "--from", "mensch")
	zwei, _ = configPromptText(t, c, "orchestrator-zwei")
	c.Equal("Nur für zwei.\n", zwei)
	herdr, _ := configPromptText(t, c, "orchestrator")
	c.Equal(herdrBefore, herdr)
}

func TestConfig_rm_verweigert_offene_tickets_und_laufenden_orchestrator(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	repo := c.MakeRepo("repo")
	configAddTeam(t, c, "zwei", repo)
	tid := c.NewIn("Offene Arbeit", repo, "")
	c.PatchTicket(tid, map[string]any{"status": "todo"})
	before := c.RosterConfig()

	result := c.Run("team", "rm", "zwei", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "Team „zwei“ lässt sich nicht löschen")
	c.Contains(result.Stderr, tid)
	c.Contains(result.Stderr, "(todo)")
	c.Equal(before, c.RosterConfig())

	c.PatchTicket(tid, map[string]any{"status": "done"})
	c.SetLive(map[string]string{"heddle-zwei-orchestrator": "t0"})
	result = c.Run("team", "rm", "zwei", "--from", "mensch")
	c.NotEqual(0, result.Code)
	c.Contains(result.Stderr, "heddle-zwei-orchestrator")
	c.Contains(result.Stderr, "heddle orchestrator stop zwei")
	c.Equal(before, c.RosterConfig())

	c.SetLive(map[string]string{})
	c.OK("team", "rm", "zwei", "--from", "mensch")
	c.Equal([]any{"herdr-app"}, names(acceptance.Objs(configRosterJSON(t, c), "teams")))
	_, ok := configPromptText(t, c, "orchestrator-zwei")
	c.True(ok, "Prompt orchestrator-zwei fehlt")
}

// ------------------------------------------------------------- GlobalLimit

func TestConfig_max_sessions_total_setzen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	mark := c.Mark()
	result := c.OK("settings", "set", "max_sessions_total", "12", "--from", "mensch")
	c.Contains(result.Stdout, "max_sessions_total")
	c.Equal(12, acceptance.Int(configRosterJSON(t, c), "max_sessions_total"))
	payload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	c.Equal(12, acceptance.Int(payload, "max_sessions_total"))
	configs := c.EventsSince(mark, "config")
	c.Equal(1, len(configs))
	c.True(strings.HasSuffix(configs[0].Text, "→ 12"), "Ereignis: %q", configs[0].Text)
}

func TestConfig_ungueltige_werte_lassen_datei_unveraendert(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.OK("settings", "set", "max_sessions_total", "12", "--from", "mensch")
	before := c.RosterConfig()
	for _, value := range []string{"0", "65", "viel"} {
		result := c.Run("settings", "set", "max_sessions_total", value, "--from", "mensch")
		c.NotEqual(0, result.Code)
		c.Contains(result.Stderr, "max_sessions_total")
		c.Equal(before, c.RosterConfig())
	}
}

// ------------------------------------------------------------- Legacy

func TestConfig_nach_migration_bleiben_agents_und_grenzen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	before := configRosterJSON(t, c)
	c.OK("roster", "--json")
	agentPayload := acceptance.DecodeJSON[map[string]any](c, c.OK("agents", "--json"))
	c.Equal([]any{"zap", "ada"}, names(acceptance.Objs(agentPayload, "agents")))
	roles := []any{}
	for _, row := range acceptance.Objs(agentPayload, "agents") {
		roles = append(roles, acceptance.Str(row, "role"))
	}
	c.Equal([]any{"umsetzer", "pruefer"}, roles)
	c.Equal(4, acceptance.Int(agentPayload, "max_sessions"))
	c.Equal("ada", acceptance.Str(agentPayload, "reviewer"))

	rosterPayload := acceptance.DecodeJSON[map[string]any](c, c.OK("roster", "--json"))
	argv := []any{}
	for _, row := range acceptance.Objs(rosterPayload, "agents") {
		argv = append(argv, acceptance.List(row, "argv"))
	}
	c.Equal([]any{[]any{"true"}, []any{"true"}}, argv)
	c.Equal(4, acceptance.Int(rosterPayload, "max_sessions"))
	c.Equal("ada", acceptance.Str(rosterPayload, "reviewer"))
	c.Equal([]any{"true"}, acceptance.List(rosterPayload, "orchestrator", "argv"))
	c.Equal("prompts/orchestrator.md", acceptance.Str(rosterPayload, "orchestrator", "prompt"))
	c.Equal(before["agents"], configRosterJSON(t, c)["agents"])
}
