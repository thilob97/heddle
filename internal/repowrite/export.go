// Exporte für andere Pakete: dieselben geprüften `.fabric`-Schreibschritte,
// die die Repo-Befehle nutzen. Keine eigenen Regeln, nur Namen.
package repowrite

import "os"

// FabricFolder entspricht repos._fabric_folder.
func FabricFolder(top string) (string, error) { return fabricFolder(top) }

// AtomicWriteFile entspricht store.atomic_write.
func AtomicWriteFile(path, text string, mode os.FileMode) error {
	return atomicWrite(path, text, mode)
}

// CommitPaths entspricht git.commit_paths.
func CommitPaths(top string, files []string, message string) bool {
	return commitPaths(top, files, message)
}
