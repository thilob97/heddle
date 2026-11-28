package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPayloadTextPrueftPlistlibBytes vergleicht die Plist byte-gleich mit der
// Ausgabe von `plistlib.dumps(payload(), sort_keys=True)`.
func TestPayloadTextPrueftPlistlibBytes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin")
	t.Setenv("HEDDLE_FALLBACK", filepath.Join(dir, "fabric", "fab"))
	t.Setenv("FAB_LAUNCH_AGENTS_DIR", "")

	home := filepath.Join(dir, ".config", "herdr-app", "data", "fabric")
	fab := filepath.Join(dir, "fabric", "fab")
	want := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
		<key>FAB_HOME</key>
		<string>%s</string>
		<key>PATH</key>
		<string>/usr/local/bin:/usr/bin:/bin</string>
	</dict>
	<key>Label</key>
	<string>de.herdr.fabric.tick</string>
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
`, home, fab)
	if got := PayloadText(); got != want {
		t.Fatalf("Plist weicht ab:\n-- ist --\n%s\n-- soll --\n%s", got, want)
	}
}

func TestPlistHomeLiestUmgebung(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("HEDDLE_FALLBACK", filepath.Join(dir, "fabric", "fab"))
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("FAB_LAUNCH_AGENTS_DIR", filepath.Join(dir, "LaunchAgents"))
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
	dir := t.TempDir()
	t.Setenv("HOME", dir+"&<x>")
	t.Setenv("HEDDLE_FALLBACK", filepath.Join(dir, "fabric", "fab"))
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("FAB_LAUNCH_AGENTS_DIR", "")
	text := PayloadText()
	if !strings.Contains(text, "&amp;&lt;x&gt;") {
		t.Fatalf("Sonderzeichen nicht maskiert:\n%s", text)
	}
}
