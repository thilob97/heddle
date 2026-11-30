package acceptance_test

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

// configFileTicketID legt ein Ticket im Standard-Repo an.
func configFileTicketID(c *acceptance.Case) string {
	c.T.Helper()
	return c.NewIn("Konfig-Heim", c.DefaultRepo(), "")
}

// configFileTOMLPath kodiert einen Pfad als TOML-Basic-String. Windows-Pfade
// brauchen verdoppelte Backslashes; JSON liefert genau diese Maskierung (wie
// json.dumps im Python-Orakel), aber keine TOML-fremden \x-Escapes.
func configFileTOMLPath(c *acceptance.Case, path string) string {
	c.T.Helper()
	encoded, err := json.Marshal(path)
	if err != nil {
		c.T.Fatalf("Pfad kodieren: %v", err)
	}
	return string(encoded)
}

func TestConfigFile_hidden_config_und_xdg(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("config", "path")
	c.Equal(c.Config, strings.TrimSpace(result.Stdout))

	if runtime.GOOS == "windows" {
		appdata := c.Path("appdata")
		result = c.OKEnv(map[string]string{
			"HEDDLE_CONFIG": "", "APPDATA": appdata,
		}, "config", "path")
		c.Equal(filepath.Join(appdata, "heddle", "config.toml"),
			strings.TrimSpace(result.Stdout))
		return
	}
	xdg := c.Path("xdg")
	result = c.OKEnv(map[string]string{
		"HEDDLE_CONFIG": "", "XDG_CONFIG_HOME": xdg,
	}, "config", "path")
	c.Equal(filepath.Join(xdg, "heddle", "config.toml"), strings.TrimSpace(result.Stdout))
}

func TestConfigFile_show_json_quellen(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "lock_timeout = 7\nhome = "+configFileTOMLPath(c, c.Home)+"\n")
	payload := acceptance.DecodeJSON[map[string]any](c,
		c.OKEnv(map[string]string{"HEDDLE_HOME": ""}, "config", "show", "--json"))
	c.Equal(c.Config, acceptance.Str(payload, "path"))
	c.True(acceptance.Bool(payload, "datei"), "datei fehlt")
	rows := map[string]map[string]any{}
	for _, row := range acceptance.Objs(payload, "values") {
		rows[acceptance.Str(row, "key")] = row
	}
	c.Equal("7", acceptance.Str(rows["lock_timeout"], "value"))
	c.Equal("datei", acceptance.Str(rows["lock_timeout"], "source"))
	c.Equal(c.Home, acceptance.Str(rows["home"], "value"))
	c.Equal("datei", acceptance.Str(rows["home"], "source"))
	c.Equal("600", acceptance.Str(rows["verify_stall"], "value"))
	c.Equal("standard", acceptance.Str(rows["verify_stall"], "source"))
}

func TestConfigFile_env_schlaegt_datei(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "lock_timeout = 7\n")
	payload := acceptance.DecodeJSON[map[string]any](c,
		c.OKEnv(map[string]string{"HEDDLE_LOCK_TIMEOUT": "9"}, "config", "show", "--json"))
	rows := map[string]map[string]any{}
	for _, row := range acceptance.Objs(payload, "values") {
		rows[acceptance.Str(row, "key")] = row
	}
	c.Equal("9", acceptance.Str(rows["lock_timeout"], "value"))
	c.Equal("env", acceptance.Str(rows["lock_timeout"], "source"))
}

func TestConfigFile_show_text_hat_alle_schluessel(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("config", "show")
	for _, key := range []string{
		"home", "lock_timeout", "tick_autostart", "claude_json",
		"claude_projects", "omp_sessions", "preview_root", "verify_wait",
		"verify_stall", "wake_retry_delay", "launch_agents_dir",
		"systemd_user_dir",
	} {
		c.Contains(result.Stdout, key)
	}
	c.NotContains(result.Stdout, "roster")
}

func TestConfigFile_init_legt_kommentierte_vorlage_an(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	result := c.OK("config", "init")
	c.Contains(result.Stdout, c.Config)
	text := c.ReadFile(c.Config)
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			c.True(strings.HasPrefix(line, "#"), "Zeile nicht kommentiert: %q", line)
		}
	}
	c.Contains(text, "# home =")
	c.Contains(text, "# lock_timeout = 30")

	again := c.Run("config", "init")
	c.Equal(1, again.Code)
	c.Contains(again.Stderr, "existiert bereits")
	c.OK("config", "init", "--force")
}

func TestConfigFile_kaputte_datei_bricht_jeden_befehl_ab(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "home = \n")
	result := c.Run("list")
	c.Equal(1, result.Code)
	c.True(strings.HasPrefix(result.Stderr, "Fehler: "+c.Config+":"), "%s", result.Stderr)
	path := c.OK("config", "path")
	c.Equal(c.Config, strings.TrimSpace(path.Stdout))
	c.OK("list", "--help")
}

func TestConfigFile_unbekannter_schluessel(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "unbekannt = 1\n")
	result := c.Run("list")
	c.Equal(1, result.Code)
	c.Contains(result.Stderr, "unbekannter Schlüssel")
}

func TestConfigFile_roster_ist_kein_dateischluessel(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "roster = \"/tmp/roster.json\"\n")
	result := c.Run("list")
	c.Equal(1, result.Code)
	c.Contains(result.Stderr, "unbekannter Schlüssel \"roster\"")
}

func TestConfigFile_falscher_typ(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.WriteFile(c.Config, "lock_timeout = \"viel\"\n")
	result := c.Run("list")
	c.Equal(1, result.Code)
	c.Contains(result.Stderr, "erwartet eine Zahl")
}

func TestConfigFile_home_aus_datei_fuer_list(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := configFileTicketID(c)
	c.WriteFile(c.Config, "home = "+configFileTOMLPath(c, c.Home)+"\n")
	result := c.OKEnv(map[string]string{"HEDDLE_HOME": ""}, "list")
	c.Contains(result.Stdout, tid)
}

func TestConfigFile_env_home_schlaegt_datei(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	tid := configFileTicketID(c)
	other := c.Path("anderes-home")
	c.WriteFile(c.Config, "home = "+configFileTOMLPath(c, other)+"\n")
	result := c.OKEnv(map[string]string{"HEDDLE_HOME": c.Home}, "list")
	c.Contains(result.Stdout, tid)
}

func TestConfigFile_plist_backt_home_aus_datei(t *testing.T) {
	t.Parallel()
	darwinOnly(t)
	c := acceptance.NewCase(t)
	agents := c.Path("LaunchAgents")
	c.WriteFile(c.Config, "home = "+configFileTOMLPath(c, c.UnixStandardHome())+"\n")
	c.OKEnv(map[string]string{
		"HEDDLE_HOME":              "",
		"HEDDLE_LAUNCH_AGENTS_DIR": agents,
		"HEDDLE_TICK_NO_LAUNCHCTL": "1",
	}, "tick", "--install")
	data := acceptance.ReadPlist(c, filepath.Join(agents, "dev.heddle.tick.plist"))
	env, _ := data["EnvironmentVariables"].(map[string]any)
	c.Equal(c.UnixStandardHome(), acceptance.Str(env, "HEDDLE_HOME"))
}

func TestConfigFile_unit_backt_home_aus_datei(t *testing.T) {
	t.Parallel()
	linuxOnly(t)
	c := acceptance.NewCase(t)
	units := c.Path("systemd-user")
	c.WriteFile(c.Config, "home = "+configFileTOMLPath(c, c.UnixStandardHome())+"\n")
	c.OKEnv(map[string]string{
		"HEDDLE_HOME":              "",
		"HEDDLE_SYSTEMD_USER_DIR":  units,
		"HEDDLE_TICK_NO_SYSTEMCTL": "1",
	}, "tick", "--install")
	service := c.ReadFile(filepath.Join(units, "heddle-tick.service"))
	c.Contains(service, "HEDDLE_HOME="+c.UnixStandardHome())
}
