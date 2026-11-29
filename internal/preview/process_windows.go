//go:build windows

package preview

import "github.com/thilob97/heddle/internal/proc"

// supportedPlatform: Die Vorschau braucht die Prozessgruppe (ps/lsof,
// kill -pgid) von Unix. Unter Windows bleibt nur Zustand und Aufräumen.
func supportedPlatform() bool { return false }

func pidAlive(pid any) bool {
	value, ok := pidOf(pid)
	return ok && proc.Alive(value)
}

func processStarted(int) (string, bool) { return "", false }
func processGroup(int) (int, bool)      { return 0, false }
func processMarker(int) (bool, string)  { return false, "" }
func processCwd(int) (string, bool)     { return "", false }
func signalGroup(pgid int, hard bool)   { proc.GroupKill(pgid) }
