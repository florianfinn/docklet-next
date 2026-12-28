// Source: docklet-next/issues/315
// Revision: 1e13c0e4d6fc576a464fa92b145063016c27a1c2
// Retrieved: 2026-10-30
// License: Apache-2.0
// Deviations: Original M14 container and host operations foundation; M25 latest agent restart read; M64 unreadable backup state on restart.

package environment

import "time"

type AgentRestartResponse struct {
	InstanceID string `json:"instanceId"`
}

// AgentRestartRun is bound to a hub registration and credential revision.
type AgentRestartRun struct {
	RunID     string     `json:"runId"`
	State     string     `json:"state" enum:"reserved,sent,awaiting,connected,failed,unknown"`
	CreatedAt time.Time  `json:"createdAt"`
	Deadline  time.Time  `json:"deadline"`
	SettledAt *time.Time `json:"settledAt,omitempty"`
	Code      string     `json:"code,omitempty" enum:"agent.restart-superseded,agent.restart-timeout,agent.restart-unsupported,agent.restart-interrupted,agent.restart-unconfirmed,host.unreachable,host.busy,host.backup-state-unknown"`
}

// LatestAgentRestart carries the host's active restart, else its newest settled one;
// Run is absent when the host never restarted its agent.
type LatestAgentRestart struct {
	Run *AgentRestartRun `json:"run,omitempty"`
}

// AgentRestartBody is the optional body of the hub and agent restart routes.
// The hub sends it only to agents at BackupStateContract or later.
type AgentRestartBody struct {
	AcknowledgeBackupStateUnknown bool `json:"acknowledgeBackupStateUnknown,omitempty" doc:"Restart although the agent cannot read whether a backup or restore runs"`
}

// BackupStateContract is the first agent and hub contract that knows
// host.backup-state-unknown and its acknowledgement.
const BackupStateContract = 35

type HostProblem struct {
	Code   string `json:"code" enum:"agent.restart-unsupported,agent.restart-superseded,agent.restart-timeout,agent.restart-unconfirmed,agent.restart-interrupted,host.busy,host.backup-state-unknown,host.restarting,host.name-invalid,host.name-taken,host.unreachable,host.address-redirects,edge.heartbeat-stale,agent.ui-configuration-disabled,settings.ui-configuration-disabled"`
	Status int    `json:"status"`
}

func (p *HostProblem) Error() string  { return p.Code }
func (p *HostProblem) GetStatus() int { return p.Status }
