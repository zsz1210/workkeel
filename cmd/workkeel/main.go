// Command workkeel is the Go entry for Workkeel. See internal/cli.
package main

import (
	"os"

	"github.com/zsz1210/workkeel/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
