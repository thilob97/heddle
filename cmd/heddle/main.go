// heddle ist die Go-Fassung der Fabric-CLI `fab`. Befehle, die es noch
// nicht selbst kann, gibt es an die Python-CLI weiter.
package main

import (
	"os"

	"github.com/thilob97/heddle/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.DefaultEnv()))
}
