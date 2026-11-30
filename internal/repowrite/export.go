// Exporte für andere Pakete: dieselben geprüften `.fabric`-Schreibschritte,
// die die Repo-Befehle nutzen. Keine eigenen Regeln, nur Namen.
package repowrite

import "os"

// FabricFolder liefert das echte `.fabric`-Verzeichnis eines Repos.
func FabricFolder(top string) (string, error) { return fabricFolder(top) }

// AtomicWriteFile schreibt erst in eine temporäre Datei und ersetzt dann die
// Zieldatei.
func AtomicWriteFile(path, text string, mode os.FileMode) error {
	return atomicWrite(path, text, mode)
}

// CommitPaths committet nur die genannten Dateien.
func CommitPaths(top string, files []string, message string) bool {
	return commitPaths(top, files, message)
}
