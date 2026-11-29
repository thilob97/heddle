package ops

import (
	"path/filepath"
	"testing"
)

// TestAutostartPathPrueftInstallationsorte deckt die Orte ab, an denen eine
// Paket-Installation heddle ablegt (Installer, Homebrew, deb/rpm), und die
// Entwicklungs-Builds, die keinen Dauerauftrag auf sich selbst einrichten.
func TestAutostartPathPrueftInstallationsorte(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(home, ".local", "bin", "heddle"), true},
		{"/usr/bin/heddle", true},
		{"/opt/homebrew/opt/heddle/bin/heddle", true},
		{"/usr/local/opt/heddle/bin/heddle", true},
		{"/home/linuxbrew/.linuxbrew/opt/heddle/bin/heddle", true},
		// Cellar-Pfade sind nicht dauerhaft; ProgramPath bildet sie vorher ab.
		{"/opt/homebrew/Cellar/heddle/0.3.0/bin/heddle", false},
		{filepath.Join(home, "go", "bin", "heddle"), false},
		{filepath.Join(home, "Developer", "heddle", "bin", "heddle"), false},
		{"/tmp/opt/heddle/bin/andere", false},
		{"bin/heddle", false},
		{"", false},
	}
	for _, test := range cases {
		if got := autostartPath(test.path); got != test.want {
			t.Errorf("autostartPath(%q) = %v, will %v", test.path, got, test.want)
		}
	}
}
