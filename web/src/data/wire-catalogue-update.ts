// Source: docklet-next/issues/357
// Revision: b5068aff3da7eac11f208d1f4d8c9068d4a8c073
// Retrieved: 2026-11-06
// License: Apache-2.0
// Deviations: Original total catalogue maps for rendered contract enums. M24 recovery reason catalogue entries. M63 #871 preparation states. M64 #853: env-write label save codes. M64 #533 drift-unavailable reasons.

import type { components } from "@/api/generated/schema";
import type { CatalogueKey } from "./wire-catalogue";
import { IMAGE_ERROR_KEYS } from "./wire-catalogue-errors";

type Schema = components["schemas"];

// Update admission accepts this contract family, independently of other image-error consumers.
export const UPDATE_REASON_KEYS = {
  "compose.env-attribution-unavailable": IMAGE_ERROR_KEYS["compose.env-attribution-unavailable"],
  "compose.drift-unavailable": IMAGE_ERROR_KEYS["compose.drift-unavailable"],
  "compose.revision-conflict": IMAGE_ERROR_KEYS["compose.revision-conflict"],
  "compose.label-edit-unsupported": IMAGE_ERROR_KEYS["compose.label-edit-unsupported"],
 "runtime.invalid-acknowledgement": IMAGE_ERROR_KEYS["runtime.invalid-acknowledgement"],
  "update.unstable": IMAGE_ERROR_KEYS["update.unstable"],
  "update.auto-restored": IMAGE_ERROR_KEYS["update.auto-restored"],
  "update.auto-restore-failed": IMAGE_ERROR_KEYS["update.auto-restore-failed"],
  "update.auto-restore-unavailable": IMAGE_ERROR_KEYS["update.auto-restore-unavailable"],
  "update.interrupted": IMAGE_ERROR_KEYS["update.interrupted"],
  "update.minimum-age": IMAGE_ERROR_KEYS["update.minimum-age"],
  "update.minimum-age-young": IMAGE_ERROR_KEYS["update.minimum-age-young"],
  "update.minimum-age-unknown": IMAGE_ERROR_KEYS["update.minimum-age-unknown"],
  "update.minimum-age-agent": IMAGE_ERROR_KEYS["update.minimum-age-agent"],
  "update.candidate-failed": IMAGE_ERROR_KEYS["update.candidate-failed"],
  "restore.files-changed": IMAGE_ERROR_KEYS["restore.files-changed"],
  "container.auto-remove": IMAGE_ERROR_KEYS["container.auto-remove"],
  "compose.image-drift": IMAGE_ERROR_KEYS["compose.image-drift"],
  "deploy.rebuild-unsupported-agent": IMAGE_ERROR_KEYS["deploy.rebuild-unsupported-agent"],

  "candidate.unavailable": IMAGE_ERROR_KEYS["candidate.unavailable"],
  "candidate.deferred": IMAGE_ERROR_KEYS["candidate.deferred"],
  "update.candidate-changed": IMAGE_ERROR_KEYS["update.candidate-changed"],
  "agent.unavailable": IMAGE_ERROR_KEYS["agent.unavailable"],
  "container.origin-locked": IMAGE_ERROR_KEYS["container.origin-locked"],
  "container.recreate-ambiguous": IMAGE_ERROR_KEYS["container.recreate-ambiguous"],
  "container.recreate-recovered": IMAGE_ERROR_KEYS["container.recreate-recovered"],
  "autoheal.interrupted": IMAGE_ERROR_KEYS["autoheal.interrupted"],
  "autoheal.limit-reached": IMAGE_ERROR_KEYS["autoheal.limit-reached"],
  "autoheal.restart-failed": IMAGE_ERROR_KEYS["autoheal.restart-failed"],
  "autoheal.restarted": IMAGE_ERROR_KEYS["autoheal.restarted"],
  "backup.copy.insufficient-space": IMAGE_ERROR_KEYS["backup.copy.insufficient-space"],
  "backup.copy.mount-failed": IMAGE_ERROR_KEYS["backup.copy.mount-failed"],
  "backup.copy.write-failed": IMAGE_ERROR_KEYS["backup.copy.write-failed"],
  "deploy.point-unavailable": IMAGE_ERROR_KEYS["deploy.point-unavailable"],
  "deploy.point-no-baseline": IMAGE_ERROR_KEYS["deploy.point-no-baseline"],
  "feature-disabled": IMAGE_ERROR_KEYS["feature-disabled"],
  "history.invalid-range": IMAGE_ERROR_KEYS["history.invalid-range"],
  "history.sample-invalid": IMAGE_ERROR_KEYS["history.sample-invalid"],
  "history.sample-too-large": IMAGE_ERROR_KEYS["history.sample-too-large"],
  "history.unavailable": IMAGE_ERROR_KEYS["history.unavailable"],
  "host.restarting": IMAGE_ERROR_KEYS["host.restarting"],
  "image.active-update-protected": IMAGE_ERROR_KEYS["image.active-update-protected"],
  "image.busy": IMAGE_ERROR_KEYS["image.busy"],
  "image.changed": IMAGE_ERROR_KEYS["image.changed"],
  "image.in-use": IMAGE_ERROR_KEYS["image.in-use"],
  "image.invalid-archive": IMAGE_ERROR_KEYS["image.invalid-archive"],
  "image.invalid-prune": IMAGE_ERROR_KEYS["image.invalid-prune"],
  "image.invalid-reference": IMAGE_ERROR_KEYS["image.invalid-reference"],
  "image.load-failed": IMAGE_ERROR_KEYS["image.load-failed"],
  "image.not-found": IMAGE_ERROR_KEYS["image.not-found"],
  "image.prune-failed": IMAGE_ERROR_KEYS["image.prune-failed"],
  "image.pull-failed": IMAGE_ERROR_KEYS["image.pull-failed"],
  "image.remove-failed": IMAGE_ERROR_KEYS["image.remove-failed"],
  "image.reserved-reference": IMAGE_ERROR_KEYS["image.reserved-reference"],
  "image.restore-point-protected": IMAGE_ERROR_KEYS["image.restore-point-protected"],
  "image.system-protected": IMAGE_ERROR_KEYS["image.system-protected"],
  "image.tag-failed": IMAGE_ERROR_KEYS["image.tag-failed"],
  "image.usage-unavailable": IMAGE_ERROR_KEYS["image.usage-unavailable"],
  "job.skipped": IMAGE_ERROR_KEYS["job.skipped"],
  "preferences.invalid": IMAGE_ERROR_KEYS["preferences.invalid"],
  "preferences.no-user": IMAGE_ERROR_KEYS["preferences.no-user"],
  "preferences.too-large": IMAGE_ERROR_KEYS["preferences.too-large"],
  "preferences.unknown-section": IMAGE_ERROR_KEYS["preferences.unknown-section"],
  "registry.authentication-failed": IMAGE_ERROR_KEYS["registry.authentication-failed"],
  "registry.authentication-required": IMAGE_ERROR_KEYS["registry.authentication-required"],
  "registry.credential-unavailable": IMAGE_ERROR_KEYS["registry.credential-unavailable"],
  "registry.exists": IMAGE_ERROR_KEYS["registry.exists"],
  "registry.inline-credentials-not-allowed": IMAGE_ERROR_KEYS["registry.inline-credentials-not-allowed"],
  "registry.invalid-config": IMAGE_ERROR_KEYS["registry.invalid-config"],
  "registry.not-found": IMAGE_ERROR_KEYS["registry.not-found"],
  "registry.persistence-failed": IMAGE_ERROR_KEYS["registry.persistence-failed"],
  "registry.rate-limited": IMAGE_ERROR_KEYS["registry.rate-limited"],
  "registry.sync-failed": IMAGE_ERROR_KEYS["registry.sync-failed"],
  "registry.unavailable": IMAGE_ERROR_KEYS["registry.unavailable"],
  "restore.deploy-failed": IMAGE_ERROR_KEYS["restore.deploy-failed"],
  "restore.image-mismatch": IMAGE_ERROR_KEYS["restore.image-mismatch"],
  "restore.in-use": IMAGE_ERROR_KEYS["restore.in-use"],
  "restore.not-found": IMAGE_ERROR_KEYS["restore.not-found"],
  "restore.shared-reference": IMAGE_ERROR_KEYS["restore.shared-reference"],
  "restore.unavailable": IMAGE_ERROR_KEYS["restore.unavailable"],
  "settings.invalid-time-zone": IMAGE_ERROR_KEYS["settings.invalid-time-zone"],
  "run.busy": IMAGE_ERROR_KEYS["run.busy"],
  "run.cancelling": IMAGE_ERROR_KEYS["run.cancelling"],
  "runtime.interrupted": IMAGE_ERROR_KEYS["runtime.interrupted"],
  "runtime.outcome-unknown": IMAGE_ERROR_KEYS["runtime.outcome-unknown"],
  "runtime.parent-unresolved": IMAGE_ERROR_KEYS["runtime.parent-unresolved"],
  "runtime.target-changed": IMAGE_ERROR_KEYS["runtime.target-changed"],
  "runtime.target-unavailable": IMAGE_ERROR_KEYS["runtime.target-unavailable"],
  "runtime.volume-busy": IMAGE_ERROR_KEYS["runtime.volume-busy"],
  "update.agent-local-job-disabled": IMAGE_ERROR_KEYS["update.agent-local-job-disabled"],
  "update.auto-excluded": IMAGE_ERROR_KEYS["update.auto-excluded"],
  "update.baseline-unavailable": IMAGE_ERROR_KEYS["update.baseline-unavailable"],
  "update.check-unavailable": IMAGE_ERROR_KEYS["update.check-unavailable"],
  "update.image-not-pulled": IMAGE_ERROR_KEYS["update.image-not-pulled"],
  "update.config-drift": IMAGE_ERROR_KEYS["update.config-drift"],
  "update.deploy-failed": IMAGE_ERROR_KEYS["update.deploy-failed"],
  "update.image-binding-unsupported": IMAGE_ERROR_KEYS["update.image-binding-unsupported"],
  "update.invalid-policy": IMAGE_ERROR_KEYS["update.invalid-policy"],
  "update.invalid-target": IMAGE_ERROR_KEYS["update.invalid-target"],
  "update.path-retired": IMAGE_ERROR_KEYS["update.path-retired"],
  "update.permission-denied": IMAGE_ERROR_KEYS["update.permission-denied"],
  "update.persistence-failed": IMAGE_ERROR_KEYS["update.persistence-failed"],
  "update.policy-changed": IMAGE_ERROR_KEYS["update.policy-changed"],
  "update.requires-hub-update": IMAGE_ERROR_KEYS["update.requires-hub-update"],
  "update.schedule-hub-owned": IMAGE_ERROR_KEYS["update.schedule-hub-owned"],
  "update.schedule-owner-unset": IMAGE_ERROR_KEYS["update.schedule-owner-unset"],
  "update.service-coupled": IMAGE_ERROR_KEYS["update.service-coupled"],
  "update.snapshot-unavailable": IMAGE_ERROR_KEYS["update.snapshot-unavailable"],
  "update.system-version-unknown": IMAGE_ERROR_KEYS["update.system-version-unknown"],
  "update.target-changed": IMAGE_ERROR_KEYS["update.target-changed"],
  "update.target-not-found": IMAGE_ERROR_KEYS["update.target-not-found"],
  "volume.workspace-busy": IMAGE_ERROR_KEYS["volume.workspace-busy"],
  "vulnerability.agent-job-retired": IMAGE_ERROR_KEYS["vulnerability.agent-job-retired"],
  "vulnerability.busy": IMAGE_ERROR_KEYS["vulnerability.busy"],
  "vulnerability.database-unavailable": IMAGE_ERROR_KEYS["vulnerability.database-unavailable"],
  "vulnerability.dispatch-interrupted": IMAGE_ERROR_KEYS["vulnerability.dispatch-interrupted"],
  "vulnerability.dispatch-unknown": IMAGE_ERROR_KEYS["vulnerability.dispatch-unknown"],
  "vulnerability.host-incompatible": IMAGE_ERROR_KEYS["vulnerability.host-incompatible"],
  "vulnerability.host-offline": IMAGE_ERROR_KEYS["vulnerability.host-offline"],
  "vulnerability.host-pending": IMAGE_ERROR_KEYS["vulnerability.host-pending"],
  "vulnerability.image-not-found": IMAGE_ERROR_KEYS["vulnerability.image-not-found"],
  "vulnerability.image-removed": IMAGE_ERROR_KEYS["vulnerability.image-removed"],
  "vulnerability.no-eligible-hosts": IMAGE_ERROR_KEYS["vulnerability.no-eligible-hosts"],
  "vulnerability.platform-unavailable": IMAGE_ERROR_KEYS["vulnerability.platform-unavailable"],
  "vulnerability.report-invalid": IMAGE_ERROR_KEYS["vulnerability.report-invalid"],
  "vulnerability.request-too-large": IMAGE_ERROR_KEYS["vulnerability.request-too-large"],
  "vulnerability.response-too-large": IMAGE_ERROR_KEYS["vulnerability.response-too-large"],
  "vulnerability.run-not-found": IMAGE_ERROR_KEYS["vulnerability.run-not-found"],
  "vulnerability.scan-cancelled": IMAGE_ERROR_KEYS["vulnerability.scan-cancelled"],
  "vulnerability.scan-failed": IMAGE_ERROR_KEYS["vulnerability.scan-failed"],
  "vulnerability.scan-interrupted": IMAGE_ERROR_KEYS["vulnerability.scan-interrupted"],
  "vulnerability.scan-timeout": IMAGE_ERROR_KEYS["vulnerability.scan-timeout"],
  "vulnerability.scanner-unavailable": IMAGE_ERROR_KEYS["vulnerability.scanner-unavailable"],
  "vulnerability.storage-full": IMAGE_ERROR_KEYS["vulnerability.storage-full"],
  "vulnerability.storage-unavailable": IMAGE_ERROR_KEYS["vulnerability.storage-unavailable"],
} satisfies Record<NonNullable<
  | Schema["JobscheduleJobStatus"]["code"]
  | Schema["ProjectUpdateInfo"]["policyCode"]
  | Schema["SchedulerOutcome"]["code"]
  | Schema["SchedulerTargetOutcome"]["code"]
  | Schema["UpdaterAutoUpdatePolicy"]["code"]
  | Schema["UpdaterBaselineStatus"]["code"]
  | Schema["UpdaterLifecycleResult"]["baselineCode"]
  | Schema["UpdaterLifecycleResult"]["code"]
  | Schema["UpdaterLifecycleResult"]["pointCode"]
  | Schema["UpdaterRecoveryResult"]["code"]
  | Schema["UpdaterRestorePoint"]["code"]
  | Schema["UpdaterSystemImageHint"]["code"]
>, CatalogueKey>;

// Why an image reference cannot be rewritten safely (#594); rendered with the service and the variable name.
export const IMAGE_BINDING_KEYS = {
  "variable-shape": "images.errors.binding_variable-shape",
  "variable-external": "images.errors.binding_variable-external",
  "variable-shared": "images.errors.binding_variable-shared",
  "variable-reference": "images.errors.binding_variable-reference",
  "digest-pinned": "images.errors.binding_digest-pinned",
  "build-service": "images.errors.binding_build-service",
  "include-extends": "images.errors.binding_include-extends",
  "multiple-compose-files": "images.errors.binding_multiple-compose-files",
  "outside-project": "images.errors.binding_outside-project",
  "shared-image-anchor": "images.errors.binding_shared-image-anchor",
  "nested-compose-file": "images.errors.binding_nested-compose-file",
  "unwritable-file": "images.errors.binding_unwritable-file",
  "unparsable": "images.errors.binding_unparsable",
  "file-missing": "images.errors.binding_file-missing",
} satisfies Record<Schema["ImageBinding"]["reason"], CatalogueKey>;

export const PREPARATION_STATE_KEYS = {
  "waiting": "common.stackUpdates.preparationWaiting",
  "checking": "common.stackUpdates.preparationChecking",
  "update": "common.stackUpdates.preparationUpdate",
  "current": "common.stackUpdates.preparationCurrent",
  "failed": "common.stackUpdates.preparationFailed",
} satisfies Record<Schema["UpdaterPreparationService"]["state"], CatalogueKey>;

// Rendered by DriftUnavailableText; a compose-file reason without a file uses compose-file-unnamed.
export const DRIFT_UNAVAILABLE_REASON_KEYS = {
  "compose-file": "common.stackUpdates.driftUnavailable.compose-file",
  "baseline": "common.stackUpdates.driftUnavailable.baseline",
  "containers": "common.stackUpdates.driftUnavailable.containers",
} satisfies Record<Schema["ProjectDriftUnavailable"]["reason"], CatalogueKey>;

// The dependent detail renderer uses this frozen recovery vocabulary.
export const RECOVERY_OUTCOME_KEYS = {
  "restored": "images.errors.recovery_restored",
  "restore-failed": "images.errors.recovery_restore-failed",
  "unavailable": "images.errors.recovery_unavailable",
  "not-needed": "images.errors.recovery_not-needed",
  "interrupted": "images.errors.recovery_interrupted",
} satisfies Record<Schema["UpdaterRecoveryResult"]["outcome"], CatalogueKey>;
