//go:build windows

package acceptance

import "os"

// exitSignal gibt es unter Windows nicht: dort endet ein Prozess mit einem
// Exit-Code, nicht mit einem Signal.
func exitSignal(*os.ProcessState) int { return 0 }
