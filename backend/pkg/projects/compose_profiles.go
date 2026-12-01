// Source: docklet-next/issues/751
// Revision: 860196a1091557dcc5ee529833c8707a61991f4c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original COMPOSE_PROFILES parser shared by the loader and the outside-project pre-scan.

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
