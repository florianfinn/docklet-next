// Source: getarcaneapp/arcane/backend/pkg/projects/env.go
// Revision: 807056fda9182d3704017ae3e8545529be5b4a55
// Retrieved: 2026-12-27
// License: BSD-3-Clause
// Deviations: Separate file; parse errors never quote the env line.

package projects

import (
	"io"
	"strings"

	"github.com/compose-spec/compose-go/v2/dotenv"
	"github.com/docker/cli/pkg/kvfile"
)

// The Compose CLI registers env_file `format: raw` in its command package, which Docklet does not import.
func init() { dotenv.RegisterFormat("raw", parseRawEnvFile) }

// parseRawEnvFile reads lines like `docker run --env-file`: no quotes and no interpolation.
func parseRawEnvFile(r io.Reader, _ string, vars map[string]string, lookup func(key string) (string, bool)) error {
	lines, err := kvfile.ParseFromReader(r, lookup)
	if err != nil {
		return errMalformedEnv // The parser quotes the line.
	}
	for _, line := range lines {
		key, value, _ := strings.Cut(line, "=")
		vars[key] = value
	}
	return nil
}
