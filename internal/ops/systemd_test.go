package ops

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/selfpath"
	"github.com/thilob97/heddle/internal/store"
)

func TestSystemdServiceText(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin")
	t.Setenv("HEDDLE_SYSTEMD_USER_DIR", filepath.Join(dir, "units"))

	text := systemdServiceText()
	for _, want := range []string{
		"[Service]\n",
		"Type=oneshot\n",
		"ExecStart=" + systemdQuote(selfpath.Executable()) + " tick\n",
		"Environment=" + systemdQuote("HEDDLE_HOME="+StandardHome()) + "\n",
		"Environment=PATH=/usr/local/bin:/usr/bin:/bin\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Service ohne %q:\n%s", want, text)
		}
	}
}

func TestSystemdTimerText(t *testing.T) {
	text := systemdTimerText()
	for _, want := range []string{
		"OnBootSec=1min\n",
		"OnUnitActiveSec=1min\n",
		"AccuracySec=10s\n",
		"Unit=heddle-tick.service\n",
		"WantedBy=timers.target\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Timer ohne %q:\n%s", want, text)
		}
	}
}

func TestSystemdUserDirFolgtUmgebung(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	t.Setenv("HEDDLE_SYSTEMD_USER_DIR", "~/units")
	if got, want := systemdUserDir(), filepath.Join(dir, "units"); got != want {
		t.Fatalf("systemdUserDir = %q, will %q", got, want)
	}

	t.Setenv("HEDDLE_SYSTEMD_USER_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	if got, want := systemdUserDir(), filepath.Join(dir, "xdg", "systemd", "user"); got != want {
		t.Fatalf("systemdUserDir = %q, will %q", got, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	if got, want := systemdUserDir(), filepath.Join(dir, ".config", "systemd", "user"); got != want {
		t.Fatalf("systemdUserDir = %q, will %q", got, want)
	}
}

func TestSystemdHomeLiestService(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HEDDLE_SYSTEMD_USER_DIR", filepath.Join(dir, "units"))
	target := systemdServicePath()
	if err := atomicWrite(target, systemdServiceText(), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := systemdHome(target), StandardHome(); got != want {
		t.Fatalf("systemdHome = %q, will %q", got, want)
	}
	if err := os.WriteFile(target, []byte("kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := systemdHome(target); got != "" {
		t.Fatalf("kaputte Unit: %q, will \"\"", got)
	}
}

func TestSystemdQuoteSchuetztSonderzeichen(t *testing.T) {
	if got, want := systemdQuote("/tmp/a b"), `"/tmp/a b"`; got != want {
		t.Fatalf("systemdQuote = %q, will %q", got, want)
	}
	if got, want := systemdQuote("100%"), "100%%"; got != want {
		t.Fatalf("systemdQuote = %q, will %q", got, want)
	}
	quoted := systemdQuote(`/tmp/a"b\c`)
	if got := systemdUnescape(quoted[1 : len(quoted)-1]); got != `/tmp/a"b\c` {
		t.Fatalf("Roundtrip = %q", got)
	}
}

func TestSystemdInstallUndUninstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("systemd gibt es unter Windows nicht")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, ".local", "share", "heddle")
	t.Setenv("HOME", dir)
	t.Setenv("HEDDLE_HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HEDDLE_SYSTEMD_USER_DIR", filepath.Join(dir, "units"))
	t.Setenv("HEDDLE_TICK_NO_SYSTEMCTL", "1")
	t.Setenv("HEDDLE_TICK_AUTOSTART", "0")
	if err := bootstrap.EnsureHome(home); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	platform := systemdWatcher{}
	path, ok, detail, err := platform.install(db)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("ohne systemctl darf install nicht gelingen")
	}
	if !strings.Contains(detail, noSystemctlEnv) {
		t.Fatalf("Hinweis = %q", detail)
	}
	if path != systemdServicePath() {
		t.Fatalf("Pfad = %q", path)
	}
	for _, target := range []string{systemdServicePath(), systemdTimerPath()} {
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("%s fehlt: %v", target, err)
		}
	}
	if disabled, err := TickDisabled(db); err != nil || disabled {
		t.Fatalf("tick_off nach install: %v, %v", disabled, err)
	}

	path, ok, detail, err = platform.uninstall(db, true)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("ohne systemctl darf uninstall nicht gelingen")
	}
	if !strings.Contains(detail, noSystemctlEnv) {
		t.Fatalf("Hinweis = %q", detail)
	}
	if path != systemdServicePath() {
		t.Fatalf("Pfad = %q", path)
	}
	for _, target := range []string{systemdServicePath(), systemdTimerPath()} {
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("%s blieb liegen: %v", target, err)
		}
	}
	if disabled, err := TickDisabled(db); err != nil || !disabled {
		t.Fatalf("tick_off nach uninstall: %v, %v", disabled, err)
	}

	if _, _, _, err := platform.install(db); err != nil {
		t.Fatal(err)
	}
	if disabled, err := TickDisabled(db); err != nil || disabled {
		t.Fatalf("tick_off nach erneutem install: %v, %v", disabled, err)
	}
}
