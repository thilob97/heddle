//go:build !unix && !windows

package argparse

import "os"

// terminalColumns gibt es auf Systemen ohne Winsize-Abfrage nicht.
func terminalColumns(*os.File) int { return 0 }
