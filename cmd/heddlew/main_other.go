//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "heddlew.exe gibt es nur unter Windows; nutze heddle tick.")
	os.Exit(1)
}
