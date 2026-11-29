package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/envconfig"
)

func configEnv(t *testing.T) (string, Env) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("HEDDLE_CONFIG", path)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg"))
	envconfig.Reset()
	t.Cleanup(envconfig.Reset)
	var stdout, stderr bytes.Buffer
	return path, Env{Stdout: &stdout, Stderr: &stderr}
}

func TestConfigPathUeberlebtKaputteDatei(t *testing.T) {
	path, env := configEnv(t)
	if err := os.WriteFile(path, []byte("home = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envconfig.Reset()
	if code := Run([]string{"config", "path"}, env); code != 0 {
		t.Fatalf("config path: Exit %d", code)
	}
	if got := env.Stdout.(*bytes.Buffer).String(); got != path+"\n" {
		t.Fatalf("config path: %q", got)
	}
}

func TestKaputteKonfigurationBrichtBefehlAb(t *testing.T) {
	path, env := configEnv(t)
	if err := os.WriteFile(path, []byte("unbekannt = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envconfig.Reset()
	if code := Run([]string{"list"}, env); code != 1 {
		t.Fatalf("list: Exit %d", code)
	}
	stderr := env.Stderr.(*bytes.Buffer).String()
	if !strings.HasPrefix(stderr, "Fehler: "+path+": ") ||
		!strings.Contains(stderr, "unbekannter Schlüssel") {
		t.Fatalf("list: stderr %q", stderr)
	}
}

func TestConfigShowJSON(t *testing.T) {
	path, env := configEnv(t)
	if err := os.WriteFile(path, []byte("lock_timeout = 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envconfig.Reset()
	if code := Run([]string{"config", "show", "--json"}, env); code != 0 {
		t.Fatalf("config show: Exit %d, stderr %q", code, env.Stderr.(*bytes.Buffer).String())
	}
	var payload struct {
		Path   string `json:"path"`
		Datei  bool   `json:"datei"`
		Values []struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Source string `json:"source"`
		} `json:"values"`
	}
	if err := json.Unmarshal(env.Stdout.(*bytes.Buffer).Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Path != path || !payload.Datei {
		t.Fatalf("payload: %+v", payload)
	}
	rows := map[string]string{}
	sources := map[string]string{}
	for _, row := range payload.Values {
		rows[row.Key] = row.Value
		sources[row.Key] = row.Source
	}
	if rows["lock_timeout"] != "7" || sources["lock_timeout"] != "datei" {
		t.Fatalf("lock_timeout: %q %q", rows["lock_timeout"], sources["lock_timeout"])
	}
}
