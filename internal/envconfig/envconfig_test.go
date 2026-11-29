package envconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	t.Setenv("HEDDLE_CONFIG", path)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	Reset()
	t.Cleanup(Reset)
	return path
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
}

func TestPathAusEnvUndXDG(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "eigene.toml")
	t.Setenv("HEDDLE_CONFIG", path)
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := Path(); got != path {
		t.Fatalf("Path() = %q, will %q", got, path)
	}

	t.Setenv("HEDDLE_CONFIG", "")
	if runtime.GOOS == "windows" {
		appdata := filepath.Join(dir, "appdata")
		t.Setenv("APPDATA", appdata)
		if got, want := Path(), filepath.Join(appdata, "heddle", "config.toml"); got != want {
			t.Fatalf("Path() = %q, will %q", got, want)
		}
		return
	}
	xdg := filepath.Join(dir, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got, want := Path(), filepath.Join(xdg, "heddle", "config.toml"); got != want {
		t.Fatalf("Path() = %q, will %q", got, want)
	}
}

func TestVorrangUndTypen(t *testing.T) {
	path := isolate(t)
	write(t, path, "home = \"~/daten\"\nlock_timeout = 7\nwake_retry_delay = 0.5\ntick_autostart = true\n")

	t.Setenv("HEDDLE_HOME", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := Get("HEDDLE_HOME"), filepath.Join(home, "daten"); got != want {
		t.Fatalf("HEDDLE_HOME = %q, will %q", got, want)
	}
	if got := Get("HEDDLE_LOCK_TIMEOUT"); got != "7" {
		t.Fatalf("HEDDLE_LOCK_TIMEOUT = %q", got)
	}
	if got := Get("HEDDLE_WAKE_RETRY_DELAY"); got != "0.5" {
		t.Fatalf("HEDDLE_WAKE_RETRY_DELAY = %q", got)
	}
	if got := Get("HEDDLE_TICK_AUTOSTART"); got != "1" {
		t.Fatalf("HEDDLE_TICK_AUTOSTART = %q", got)
	}

	t.Setenv("HEDDLE_LOCK_TIMEOUT", "9")
	if got := Get("HEDDLE_LOCK_TIMEOUT"); got != "9" {
		t.Fatalf("Umgebung muss die Datei schlagen, bekam %q", got)
	}
}

func TestStandardIgnoriertUmgebung(t *testing.T) {
	path := isolate(t)
	write(t, path, "home = \"/srv/heddle\"\n")
	t.Setenv("HEDDLE_HOME", "/tmp/anders")
	if got, ok := Standard("HEDDLE_HOME"); !ok || got != "/srv/heddle" {
		t.Fatalf("Standard(HEDDLE_HOME) = %q, %v", got, ok)
	}
	if got := Get("HEDDLE_HOME"); got != "/tmp/anders" {
		t.Fatalf("Get(HEDDLE_HOME) = %q", got)
	}
}

func TestValuesQuellen(t *testing.T) {
	path := isolate(t)
	write(t, path, "lock_timeout = 7\n")
	t.Setenv("HEDDLE_TICK_AUTOSTART", "off")
	values, err := Values()
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]Value{}
	for _, value := range values {
		rows[value.Key] = value
	}
	if rows["lock_timeout"].Value != "7" || rows["lock_timeout"].Source != SourceFile {
		t.Fatalf("lock_timeout: %+v", rows["lock_timeout"])
	}
	if rows["tick_autostart"].Value != "off" || rows["tick_autostart"].Source != SourceEnv {
		t.Fatalf("tick_autostart: %+v", rows["tick_autostart"])
	}
	if rows["verify_wait"].Source != SourceDefault || rows["verify_wait"].Value != "1800" {
		t.Fatalf("verify_wait: %+v", rows["verify_wait"])
	}
}

func TestFehler(t *testing.T) {
	path := isolate(t)
	write(t, path, "home = \n")
	if err := Load(); err == nil || !strings.HasPrefix(err.Error(), path+": ") {
		t.Fatalf("kaputtes TOML: %v", err)
	}
	write(t, path, "foo = 1\n")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "unbekannter Schlüssel") {
		t.Fatalf("unbekannter Schlüssel: %v", err)
	}
	write(t, path, "lock_timeout = \"viel\"\n")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "erwartet eine Zahl") {
		t.Fatalf("falscher Typ: %v", err)
	}
	write(t, path, "tick_autostart = 1\n")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "erwartet eine Zeichenkette") {
		t.Fatalf("falscher Toggle-Typ: %v", err)
	}
}

func TestInitUndTemplate(t *testing.T) {
	path := isolate(t)
	if _, err := Init(false); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(text), "\n") {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			t.Fatalf("Vorlage ist nicht durchgehend kommentiert: %q", line)
		}
	}
	if _, err := Init(false); err == nil || !strings.Contains(err.Error(), "existiert bereits") {
		t.Fatalf("zweites Init: %v", err)
	}
	if _, err := Init(true); err != nil {
		t.Fatalf("Init mit force: %v", err)
	}
}
