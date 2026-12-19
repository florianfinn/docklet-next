// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 host removal that releases unsettled runs (W4).

package environment

// EnvironmentRemovalRequest is the optional DELETE body. ReleaseRuns names exactly
// the unsettled runs a previous refusal listed; the hub releases them and removes
// the host in one transaction or changes nothing.
type EnvironmentRemovalRequest struct {
	ReleaseRuns *EnvironmentRemovalRelease `json:"releaseRuns,omitempty"`
}

type EnvironmentRemovalRelease struct {
	RunIDs       []string `json:"runIds" minItems:"1" maxItems:"64" uniqueItems:"true"`
	Acknowledged bool     `json:"acknowledged"`
}

// EnvironmentRemovalBlocked lists every unsettled run of the host. Code is
// environment.runs-unsettled when all are releasable, else run.busy.
type EnvironmentRemovalBlocked struct {
	Code   string                  `json:"code" enum:"environment.runs-unsettled,run.busy"`
	Status int                     `json:"status"`
	Runs   []EnvironmentRemovalRun `json:"runs"`
}

type EnvironmentRemovalRun struct {
	RunID      string `json:"runId"`
	Type       string `json:"type"`
	Target     string `json:"target"`
	State      string `json:"state" enum:"outcome-unknown,running,dispatching"`
	Releasable bool   `json:"releasable"`
}

func (p *EnvironmentRemovalBlocked) Error() string  { return p.Code }
func (p *EnvironmentRemovalBlocked) GetStatus() int { return p.Status }

const CodeEnvironmentRunsUnsettled = "environment.runs-unsettled"
