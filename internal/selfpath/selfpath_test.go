package selfpath

import (
	"runtime"
	"testing"
)

// TestStablePrueftHomebrewCellar bildet den Pfad einer Homebrew-Installation
// auf den versionierungsfreien opt-Pfad ab; alles andere bleibt stehen.
// `brew upgrade` entfernt das Cellar-Verzeichnis, ein Dauerauftrag auf einen
// Cellar-Pfad liefe danach ins Leere.
func TestStablePrueftHomebrewCellar(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Homebrew-Pfade gibt es unter Windows nicht")
	}
	cases := []struct {
		path string
		want string
	}{
		{
			"/opt/homebrew/Cellar/heddle/0.3.0/bin/heddle",
			"/opt/homebrew/opt/heddle/bin/heddle",
		},
		{
			"/usr/local/Cellar/heddle/0.10.1/bin/heddle",
			"/usr/local/opt/heddle/bin/heddle",
		},
		{
			"/home/linuxbrew/.linuxbrew/Cellar/heddle/0.3.0/bin/heddle",
			"/home/linuxbrew/.linuxbrew/opt/heddle/bin/heddle",
		},
		{
			"/Users/x/homebrew/Cellar/heddle/1.2.3/bin/heddle",
			"/Users/x/homebrew/opt/heddle/bin/heddle",
		},
		// Kein Cellar-Pfad: unverändert.
		{"/opt/homebrew/opt/heddle/bin/heddle", "/opt/homebrew/opt/heddle/bin/heddle"},
		{"/usr/bin/heddle", "/usr/bin/heddle"},
		{"/home/x/.local/bin/heddle", "/home/x/.local/bin/heddle"},
		{"/home/x/dev/heddle/bin/heddle", "/home/x/dev/heddle/bin/heddle"},
		{"/home/x/Cellar/heddle/bin/heddle", "/home/x/Cellar/heddle/bin/heddle"},
		{"/home/x/Cellar/andere/0.3.0/bin/heddle", "/home/x/Cellar/andere/0.3.0/bin/heddle"},
		{"/home/x/Cellar/heddle/0.3.0/bin/anders", "/home/x/Cellar/heddle/0.3.0/bin/anders"},
		// Relative Pfade bleiben relativ: der opt-Pfad braucht ein Präfix.
		{"Cellar/heddle/0.3.0/bin/heddle", "Cellar/heddle/0.3.0/bin/heddle"},
	}
	for _, test := range cases {
		if got := Stable(test.path); got != test.want {
			t.Errorf("Stable(%q) = %q, will %q", test.path, got, test.want)
		}
	}
}
