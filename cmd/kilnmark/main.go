// Command kilnmark (alias km) records and verifies signed, portable proofs
// that a change was verified.
package main

import (
	"os"

	"kilnmark.dev/kilnmark/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
