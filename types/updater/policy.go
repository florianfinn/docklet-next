// Source: docklet-next/docs/design/update-policies.md
// Revision: cdfe93c3dd2557cb21586ae542ebc05cae9bc0af
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Hub-owned policy, schedule and durable notification projections; M16 bind mounts and backup completion; M17 history and preference codes in the shared reason catalogue. M21 #438: candidate scans and verified manifest binding. M24 recovery evidence, validation and reason contracts.

package updater

import (
	"github.com/florianfinn/docklet-next/types/image"
	"time"
)

const MinimumAgeContractVersion = 26

type ExpectedCandidate struct {
	Service  string `json:"service" maxLength:"256"`
	Manifest string `json:"manifest" pattern:"^sha256:[a-f0-9]{64}$"`
}

type PolicyBinding struct {
	Expected   []ExpectedCandidate   `json:"expected,omitempty" maxItems:"256"`
	Suppressed []SuppressedCandidate `json:"suppressed,omitempty" maxItems:"64"`
	PolicyID   string                `json:"policyId"`
	Revision   uint64                `json:"revision"`
	JobRunID   string                `json:"jobRunId"`
	ChildID    string                `json:"childId"`
}
type AutoUpdatePolicy struct {
	Mode            string            `json:"mode" enum:"check,scheduled"`
	Window          *UpdateWindow     `json:"window,omitempty"`
	TargetMissing   bool              `json:"targetMissing"`
	TargetName      string            `json:"targetName"`
	Revision        uint64            `json:"revision"`
	EnvironmentID   string            `json:"environmentId"`
	RegistrationID  string            `json:"registrationId"`
	TargetKind      string            `json:"targetKind" enum:"stack,container"`
	TargetID        string            `json:"targetId"`
	TargetIdentity  string            `json:"targetIdentity"`
	JobID           string            `json:"jobId"`
	CheckedAt       *time.Time        `json:"checkedAt,omitempty"`
	Stale           bool              `json:"stale"`
	Code            image.ReasonCode  `json:"code,omitempty" enum:"compose.env-attribution-unavailable,compose.drift-unavailable,compose.revision-conflict,compose.label-edit-unsupported,agent.unavailable,container.origin-locked,container.recreate-ambiguous,container.recreate-recovered,autoheal.interrupted,autoheal.limit-reached,autoheal.restart-failed,autoheal.restarted,backup.copy.insufficient-space,backup.copy.mount-failed,backup.copy.write-failed,deploy.point-unavailable,deploy.point-no-baseline,feature-disabled,history.invalid-range,history.sample-invalid,history.sample-too-large,history.unavailable,host.restarting,image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,job.skipped,preferences.invalid,preferences.no-user,preferences.too-large,preferences.unknown-section,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.exists,registry.inline-credentials-not-allowed,registry.invalid-config,registry.not-found,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,settings.invalid-time-zone,run.busy,run.cancelling,runtime.interrupted,runtime.outcome-unknown,runtime.parent-unresolved,runtime.target-changed,runtime.target-unavailable,runtime.invalid-acknowledgement,update.agent-local-job-disabled,update.auto-excluded,update.baseline-unavailable,update.check-unavailable,update.image-not-pulled,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-policy,update.invalid-target,update.path-retired,update.permission-denied,update.persistence-failed,update.policy-changed,update.requires-hub-update,update.schedule-hub-owned,update.schedule-owner-unset,update.service-coupled,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,volume.workspace-busy,vulnerability.agent-job-retired,vulnerability.busy,vulnerability.database-unavailable,vulnerability.dispatch-interrupted,vulnerability.dispatch-unknown,vulnerability.host-incompatible,vulnerability.host-offline,vulnerability.host-pending,vulnerability.image-not-found,vulnerability.image-removed,vulnerability.no-eligible-hosts,vulnerability.platform-unavailable,vulnerability.report-invalid,vulnerability.request-too-large,vulnerability.response-too-large,vulnerability.run-not-found,vulnerability.scan-cancelled,vulnerability.scan-failed,vulnerability.scan-interrupted,vulnerability.scan-timeout,vulnerability.scanner-unavailable,vulnerability.storage-full,candidate.deferred,candidate.unavailable,vulnerability.storage-unavailable,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,update.minimum-age-young,update.minimum-age-unknown,update.minimum-age-agent,restore.files-changed,container.auto-remove,compose.image-drift,deploy.rebuild-unsupported-agent"`
	ApplyCheckedAt  *time.Time        `json:"applyCheckedAt,omitempty"`
	ApplyCode       image.ReasonCode  `json:"applyCode,omitempty" enum:"compose.env-attribution-unavailable,compose.drift-unavailable,compose.revision-conflict,compose.label-edit-unsupported,agent.unavailable,container.origin-locked,container.recreate-ambiguous,container.recreate-recovered,autoheal.interrupted,autoheal.limit-reached,autoheal.restart-failed,autoheal.restarted,backup.copy.insufficient-space,backup.copy.mount-failed,backup.copy.write-failed,deploy.point-unavailable,deploy.point-no-baseline,feature-disabled,history.invalid-range,history.sample-invalid,history.sample-too-large,history.unavailable,host.restarting,image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,job.skipped,preferences.invalid,preferences.no-user,preferences.too-large,preferences.unknown-section,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.exists,registry.inline-credentials-not-allowed,registry.invalid-config,registry.not-found,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,settings.invalid-time-zone,run.busy,run.cancelling,runtime.interrupted,runtime.outcome-unknown,runtime.parent-unresolved,runtime.target-changed,runtime.target-unavailable,runtime.invalid-acknowledgement,update.agent-local-job-disabled,update.auto-excluded,update.baseline-unavailable,update.check-unavailable,update.image-not-pulled,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-policy,update.invalid-target,update.path-retired,update.permission-denied,update.persistence-failed,update.policy-changed,update.requires-hub-update,update.schedule-hub-owned,update.schedule-owner-unset,update.service-coupled,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,volume.workspace-busy,vulnerability.agent-job-retired,vulnerability.busy,vulnerability.database-unavailable,vulnerability.dispatch-interrupted,vulnerability.dispatch-unknown,vulnerability.host-incompatible,vulnerability.host-offline,vulnerability.host-pending,vulnerability.image-not-found,vulnerability.image-removed,vulnerability.no-eligible-hosts,vulnerability.platform-unavailable,vulnerability.report-invalid,vulnerability.request-too-large,vulnerability.response-too-large,vulnerability.run-not-found,vulnerability.scan-cancelled,vulnerability.scan-failed,vulnerability.scan-interrupted,vulnerability.scan-timeout,vulnerability.scanner-unavailable,vulnerability.storage-full,candidate.deferred,candidate.unavailable,vulnerability.storage-unavailable,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,update.minimum-age-young,update.minimum-age-unknown,update.minimum-age-agent,restore.files-changed,container.auto-remove,compose.image-drift,deploy.rebuild-unsupported-agent"`
	BookkeepingAt   *time.Time        `json:"bookkeepingAt,omitempty"`
	BookkeepingCode image.ReasonCode  `json:"bookkeepingCode,omitempty" enum:"compose.env-attribution-unavailable,compose.drift-unavailable,compose.revision-conflict,compose.label-edit-unsupported,agent.unavailable,container.origin-locked,container.recreate-ambiguous,container.recreate-recovered,autoheal.interrupted,autoheal.limit-reached,autoheal.restart-failed,autoheal.restarted,backup.copy.insufficient-space,backup.copy.mount-failed,backup.copy.write-failed,deploy.point-unavailable,deploy.point-no-baseline,feature-disabled,history.invalid-range,history.sample-invalid,history.sample-too-large,history.unavailable,host.restarting,image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,job.skipped,preferences.invalid,preferences.no-user,preferences.too-large,preferences.unknown-section,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.exists,registry.inline-credentials-not-allowed,registry.invalid-config,registry.not-found,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,settings.invalid-time-zone,run.busy,run.cancelling,runtime.interrupted,runtime.outcome-unknown,runtime.parent-unresolved,runtime.target-changed,runtime.target-unavailable,runtime.invalid-acknowledgement,update.agent-local-job-disabled,update.auto-excluded,update.baseline-unavailable,update.check-unavailable,update.image-not-pulled,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-policy,update.invalid-target,update.path-retired,update.permission-denied,update.persistence-failed,update.policy-changed,update.requires-hub-update,update.schedule-hub-owned,update.schedule-owner-unset,update.service-coupled,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,volume.workspace-busy,vulnerability.agent-job-retired,vulnerability.busy,vulnerability.database-unavailable,vulnerability.dispatch-interrupted,vulnerability.dispatch-unknown,vulnerability.host-incompatible,vulnerability.host-offline,vulnerability.host-pending,vulnerability.image-not-found,vulnerability.image-removed,vulnerability.no-eligible-hosts,vulnerability.platform-unavailable,vulnerability.report-invalid,vulnerability.request-too-large,vulnerability.response-too-large,vulnerability.run-not-found,vulnerability.scan-cancelled,vulnerability.scan-failed,vulnerability.scan-interrupted,vulnerability.scan-timeout,vulnerability.scanner-unavailable,vulnerability.storage-full,candidate.deferred,candidate.unavailable,vulnerability.storage-unavailable,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,update.minimum-age-young,update.minimum-age-unknown,update.minimum-age-agent,restore.files-changed,container.auto-remove,compose.image-drift,deploy.rebuild-unsupported-agent"`
	Candidates      []UpdateCandidate `json:"candidates"`
}
type UpdatePolicyInput struct {
	Mode             string        `json:"mode" enum:"check,scheduled"`
	Window           *UpdateWindow `json:"window,omitempty"`
	ExpectedRevision uint64        `json:"expectedRevision"`
}
type UpdateCandidate struct {
	Manifest          string     `json:"manifest,omitempty"`
	EligibleAt        *time.Time `json:"eligibleAt,omitempty"`
	Service           string     `json:"service"`
	ImageRef          string     `json:"imageRef"`
	Version           string     `json:"version"`
	Digest            string     `json:"digest"`
	Platform          string     `json:"platform"`
	EntryID           string     `json:"entryId,omitempty"`
	NotificationState string     `json:"notificationState" enum:"pending,sending,sent,unconfigured,failed,not-requested"`
}
