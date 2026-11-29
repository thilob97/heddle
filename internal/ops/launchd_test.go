package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thilob97/heddle/internal/selfpath"
)

// TestPayloadTextPrueftPlistlibBytes vergleicht die Plist byte-gleich mit der
// Ausgabe von `plistlib.dumps(payload(), sort_keys=True)`.
func TestPayloadTextPrueftPlistlibBytes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("launchd/Homebrew gibt es unter Windows nicht")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin")
	t.Setenv("HEDDLE_LAUNCH_AGENTS_DIR", "")

	home := filepath.Join(dir, ".local", "share", "heddle")
	self := selfpath.Executable()
	want := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
		<key>HEDDLE_HOME</key>
		<string>%s</string>
		<key>PATH</key>
		<string>/usr/local/bin:/usr/bin:/bin</string>
	</dict>
	<key>Label</key>
	<string>dev.heddle.tick</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>tick</string>
	</array>
	<key>RunAtLoad</key>
	<false/>
	<key>StartInterval</key>
	<integer>60</integer>
</dict>
</plist>
`, home, self)
	if got := PayloadText(); got != want {
		t.Fatalf("Plist weicht ab:\n-- ist --\n%s\n-- soll --\n%s", got, want)
	}
}

func TestPlistHomeLiestUmgebung(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("launchd/Homebrew gibt es unter Windows nicht")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HEDDLE_LAUNCH_AGENTS_DIR", filepath.Join(dir, "LaunchAgents"))
	target := PlistPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(PayloadText()), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := plistHome(target), StandardHome(); got != want {
		t.Fatalf("plistHome = %q, will %q", got, want)
	}
	if err := os.WriteFile(target, []byte("kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := plistHome(target); got != "" {
		t.Fatalf("kaputte Plist: %q, will \"\"", got)
	}
}

func TestPlistEscapedSonderzeichen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("launchd/Homebrew gibt es unter Windows nicht")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir+"&<x>")
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HEDDLE_LAUNCH_AGENTS_DIR", "")
	text := PayloadText()
	if !strings.Contains(text, "&amp;&lt;x&gt;") {
		t.Fatalf("Sonderzeichen nicht maskiert:\n%s", text)
	}
}

func TestAutostartNurFuerInstalliertesHeddle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd nur auf macOS")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv(autostartEnv, "")
	if AutostartEnabled() {
		t.Fatalf("Test-Binary %s ist nicht installiert, Autostart muss aus sein", ProgramPath())
	}
	t.Setenv(autostartEnv, "1")
	if !AutostartEnabled() {
		t.Fatal("HEDDLE_TICK_AUTOSTART=1 muss den Autostart erzwingen")
	}
	installed := filepath.Join(os.Getenv("HOME"), ".local", "bin", "heddle")
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(selfpath.Executable(), installed); err != nil {
		t.Fatal(err)
	}
	t.Setenv(autostartEnv, "")
	if !AutostartEnabled() {
		t.Fatal("das installierte heddle muss den Wächter anlegen")
	}
}
