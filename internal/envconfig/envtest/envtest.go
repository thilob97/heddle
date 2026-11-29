// Package envtest isoliert Tests von der echten Konfigurationsdatei: eigener
// HEDDLE_CONFIG-Pfad unter einem Temp-Ordner, kein XDG-Verzeichnis.
package envtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thilob97/heddle/internal/envconfig"
)

// Isolate lenkt die Konfiguration in ein frisches Temp-Verzeichnis und liefert
// die Aufräumfunktion.
func Isolate() (cleanup func()) {
	dir, err := os.MkdirTemp("", "heddle-config-test-")
	if err != nil {
		panic("envtest: Temp-Ordner: " + err.Error())
	}
	os.Setenv("HEDDLE_CONFIG", filepath.Join(dir, "config.toml")) //nolint:errcheck
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))       //nolint:errcheck
	envconfig.Reset()
	return func() {
		os.RemoveAll(dir) //nolint:errcheck
		envconfig.Reset()
	}
}

// Main ist der Rumpf eines TestMain mit isolierter Konfiguration.
func Main(m *testing.M) int {
	cleanup := Isolate()
	defer cleanup()
	return m.Run()
}
