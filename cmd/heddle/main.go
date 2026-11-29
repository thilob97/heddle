// heddle ist die Fabric-CLI: Tickets, Agenten und Wecken.
package main

import (
	"os"

	"github.com/thilob97/heddle/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.DefaultEnv()))
}
