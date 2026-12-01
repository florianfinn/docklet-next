// Source: getarcaneapp/arcane/backend/pkg/projects/env.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-12-01
// License: BSD-3-Clause
// Deviations: COMPOSE_PROFILES parsing extracted from ParseComposeEnvOptions so the outside-project pre-scan shares it (#751).

package projects

import (
	"strings"

	"github.com/compose-spec/compose-go/v2/consts"
	kit "go.getarcane.app/kit/pkg"
)

// ComposeProfilesFromEnv returns the COMPOSE_PROFILES selection declared in env
// (comma-separated), or nil when unset.
func ComposeProfilesFromEnv(env EnvMap) []string {
	if raw := strings.TrimSpace(env[consts.ComposeProfiles]); raw != "" {
		return kit.TrimNonEmpty(strings.Split(raw, ","))
	}
	return nil
}
