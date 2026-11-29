//go:build !windows

package roster

// canonicalPath ist auf Unix die Identität; EvalSymlinks genügt.
func canonicalPath(path string) string { return path }

// sameRepoPath vergleicht zwei normalisierte Repo-Pfade.
func sameRepoPath(a, b string) bool { return a == b }
