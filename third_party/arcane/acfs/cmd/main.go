// Source: getarcaneapp/kit/acfs/cmd/main.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: Local module identity go.getarcane.app/acfs and adopted Kit import paths.

package main

import (
	"context"
	"os"

	"go.getarcane.app/acfs/internal/cli"
)

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
