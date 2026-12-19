# API contract and UI mapping

The registered Huma hub and agent routes produce `api/openapi.json`. Run
`pnpm install --dir web` and `pnpm run contract:generate` at the repository root
after changing a route or wire DTO. The command uses the Go `openapi` subcommand
without starting a service, then runs pinned `openapi-typescript` 7.13.0 to write
`web/src/api/generated/schema.ts`. It also refreshes the spec's provenance hash.
`pnpm run contract:check` compares both committed files with fresh output. Root
lint and test invoke this check, so CI rejects either kind of drift. Generated
DTOs belong at the transport boundary; feature components use the view models
in `web/src/domain/` and the adapter port in `web/src/data/`.
The generated declaration header takes its retrieval date from the OpenAPI
source's provenance record, so repeat generation produces identical bytes.

The generated declaration file has an exact size exemption because the current
schema produces more than 19,000 lines. ESLint ignores only that exact file;
TypeScript still compiles it as part of the web project. The generator is an
MIT-licensed development dependency and adds no runtime client.

## Activity list source completeness

`GET /api/environments/{id}/activities` adds the optional response header
`X-Docklet-Host-Reason: agent.unavailable` only to HTTP 200 pages that fall back
to hub-stored summaries because a remote transport is unavailable. The existing
paginated body keeps `success: true`: the hub read succeeded, while the agent
source is incomplete. Empty partial pages carry the same header. Stored summaries
retain their status and timestamps and are attributed to the registered host ID;
this metadata supplies no fresh observation time or execution-completion evidence.

The signal applies per page. Readers must inspect every page and treat the entire
host read as incomplete if any page is marked. Such a read must preserve earlier
agent observations instead of treating their absence as deletion. Only a complete
successful host read can clear the incomplete-source condition. Healthy complete
local/remote reads, including empty reads and recovery, omit the header.

Only typed transport-unavailable errors (Direct dial/timeout or disconnected
Edge transport) permit this fallback. Credential rejection, authorization,
upstream HTTP errors, decode/mapping failures and caller cancellation keep their
existing error behavior and do not become partial HTTP 200 responses. This
endpoint-specific hub read metadata grants no runtime execution or negative
authority. Agent compatibility is governed by the lifecycle contract below;
`tunnel/v1` and inventory-read behavior are unchanged.

## DTO to view-model gaps

Each row names one mapping gap and exactly one accountable issue or planned
milestone. Names refer to OpenAPI component schemas and current web types; where
several DTOs share one transformation, they are grouped as one feature boundary.
The planned milestones are not yet GitHub milestones. An owner must implement
the mapping and its contract tests before that feature claims live data.

| DTO schemas or absent wire shape | Web view models and port | Mapping gap | Owner |
| --- | --- | --- | --- |
| `EnvironmentEnvironment`, `EnvironmentAgentPairResponse` | `Host`, `AgentReport`, `HostsApi` | Identity, connection state, last successful contact and nullable agent checks map through the host HTTP reader. Onboarding writes and installation metadata remain separate. | M5 #81 reads and state; #84 onboarding |
| `SystemActorHostInfo`, `SystemActorInstance` | `SystemComponent`, `HostsApi` | Actor diagnostics need a host component projection and availability state. | Planned M5 Hosts, transport and read inventory |
| `EnvironmentHubDiscovery` | `HubDiscovery`, `HubApi` | Admin-only inspection supplies the agent image (operator override, else the release pin) and configured-first URL candidates with unverified reachability hints. | M5 #84 onboarding |
| `ProjectDetails`, `ProjectRuntimeService`, `ProjectTag` | `Stack`, `StackDetail`, `Service` | Host-scoped IDs, runtime service status/health/ports and project tags map into stack reads; retained observations accompany disconnected reads. | M5 #82 |
| `ContainerDetails`, `ContainerSummary`, `ContainerComposeInfo` | `ContainerInfo`, `DockletAdapter` | Container summaries map host-scoped IDs, compose/run/unclear origin, protected recreation restrictions and display state. | M5 #82 |
| `DashboardSnapshot`, `DashboardSnapshotContainers`, `DashboardSnapshotImages` | `HostMetrics`, `ContainerMetrics`, `MetricsSnapshot` | Aggregate dashboard payloads do not directly provide the per-host view and metric units. | Planned M5 Hosts, transport and read inventory |
| `ActivityActivity`, `ActivityMessage`, `EventEvent` | `ActionRun`, `OpsEvent`, `CodedActionRun`, `CodedEvent` | Map persisted step traces, affected services and message codes into the HTTP adapter view models. | #38 |
| `JobscheduleConfig`, `JobscheduleJobStatus`, `JobscheduleJobRunResponse` | `ScheduledJob`, `DockletAdapter` | Job state and next-run time need a common schedule projection using the M4 hub time zone. | Planned M10 Images and updates |
| `StreamEvent`, `ActivityStreamEvent`, `EventStreamEvent` | `subscribeActions`, `subscribeChanges` | SSE channel envelopes need parsing, reconnect and query invalidation. | #38 |
| `ProjectDeployOptions`, `ProjectCreateReponse`, `SystemConvertDockerRunResponse` | `DeployInput`, `ImportResult` | UI drafts need lossless Compose fields and action identity; one-time import stays demo-only. | [M7 stack authoring](stack-authoring.md) |
| Single-container `MessageResponse`; bulk `ContainerActionResult` remains separate | `ActionRun`, `runContainerCommand` | Map single start/stop/restart admission IDs and outcome knowledge; bulk partial results do not prove a single run succeeded. Edit/health/recreation are outside this mapping. | [M6 runtime control](runtime-control.md) |
| Project lifecycle NDJSON and message responses | `runStackCommand`, `StackCommand` | Map start→deploy/up, stop→down, restart and redeploy admission and outcomes; preserve legacy stream/message callers. | [M6 runtime control](runtime-control.md) |
| Echo WS JSON `LogMessage` (outside OpenAPI) | `LogLine`, `subscribeLogs`, `subscribeContainerLogs` | Use subscription-attempt/seq identity and optional stream/truncation metadata; seq is arrival order, without cross-service chronology or durable replay. | [M6 runtime control](runtime-control.md) |
| `WorkspaceFileEntry`, `WorkspaceFileContent` | `DirListing`, `FileContent`, `VolumesApi` | Wire file entries need tree, path and editable-content projections. | [M8 storage contract](storage-workspace.md) |
| `VolumeVolume` | `Volume`, `VolumeDetail` | Storage kind and consumers need a host-aware projection. | [M8 storage contract](storage-workspace.md) |
| `VolumePrunePlan`, `VolumePruneResult` | `VolumePrunePlan`, `VolumesApi` | Candidate reasons and execution re-check results need a server contract. | [M8 storage contract](storage-workspace.md) |
| `NetworkInspect`, `NetworkTopology` | `Topology`, `TopologyNetwork` | Docker topology needs a graph projection across hosts. | Planned M5 Hosts, transport and read inventory |
| `NetworkCreateRequest` | `NetworkDraft` | IPAM and validation fields need a writable form projection. | M9 host-side validation and IPv4/IPv6 wire mapping; see [network management](network-management.md) |
| `NetworkConnectContainerRequest`, `NetworkDisconnectContainerRequest`, `NetworkContainerEndpoint` | `ConnectNetworkInput`, `NetworkAttachment`, `connectNetwork`, `disconnectNetwork` | Container attachments need host-aware validation and fixed IPv4/IPv6 address mapping. | M9 host-side validation and IPv4/IPv6 wire mapping; see [network management](network-management.md) |
| `ImageSummary`, `ImageListResponse` | `DockerImage`, `ImagesApi` | Image records need consumers and UI usage state. | Planned M5 Hosts, transport and read inventory |
| `ImagePullOptions`, `PruneImagesInputBody`, `ImagePruneReport` | `PullImageInput`, `pullImage`, `removeImage`, `pruneImages` | PR1 supplies host guards, typed partial reports and the v7 base; dependent action UI mapping follows. | M10 PR1 backend safety; see [images and updates](images-updates.md) |
| `ContainerregistryContainerRegistry` | `ImagesApi` | PR1 supplies explicit write-only credentials and safe public metadata; management UI follows. | M10 PR1 backend projection |
| `ImageUpdateInfo`, `ImageupdateResponse`, `ProjectServiceUpdateInfo` | `UpdateInfo`, `AutoUpdatePolicy` | PR1 supplies read-only comparable-platform states; policies/schedules require PR2b. | M10 PR1 reads; lifecycle PR2a and policy PR2b remain gated |
| No restore-point DTO | `restoreRestorePoint` | A saved pre-update image and configuration need a selectable restore point and action identity. | Planned M10 Images and updates |
| `VulnerabilityRiskOverview`, `VulnerabilityRiskFinding`, `VulnerabilityScanResult` | `SecurityOverview`, `Finding`, `ScanRun` | Scan risk and finding DTOs need host/image grouping and severity presentation. | Planned M11 Vulnerability scanning |
| `BackupSystemBackupRun`, `BackupSystemBackupPolicy` | Hub archive settings and history | Hub database archives retain their own routes and scope; they do not describe volume snapshots. | [Hub database backup](hub-backup.md) |
| `BackupTargetTestOperation`, `BackupTargetCheck`, `BackupProblem` | `testBackupTarget` | The accepted activity identifies asynchronous testing; results retain admitted settings and safe codes. | Contract v9; [volume backups](volume-backups.md) |
| `VolumeBackupPolicy`, `VolumeBackupEntry`, `VolumeBackupOverview`, `VolumeRestoreOperation` | `BackupPolicy`, `BackupRun` | The owning host reports schedules, running IDs, restore phases and restart obligations. | Contract v9; [volume backups](volume-backups.md) |
| `AuthAuthenticationResponse`, `AuthLogin`, `SettingsSettingDto` | `AuthSettings`, `HubSettings`, `SettingsApi` | Sign-in modes and settings categories need typed, server-backed UI preferences. | Planned M4 Identity, setup and hub settings |
| `UserPreferences` | `HubSettings` | Personal preferences need a server-backed profile projection. | Planned M4 Identity, setup and hub settings |
| `UserUser`, `UserRoleAssignmentSummary` | `HubUser` | User rights need the agreed simple access projection. | Planned M15 Simple users with resource rights |
| `NotificationResponse`, `NotificationUpdate`, `NotificationTestResponse` | `NotificationChannel`, `SettingsApi` | Typed provider configurations, `credentialsSet` and classified test codes give the UI channel kinds and safe status. | Contract v10; [notifications](notifications.md) |
| `AutoHealSettings` | `AutoHealSettings` | Restart limits, exceptions and the environment-managed flag are a distinct persisted contract per host. | Contract v10; [Auto Heal](auto-heal.md) |
| `WidgetSummary`, `WidgetResult`, `WidgetConfig`, `WidgetConfigUpdate` | Dashboard service widget cards and settings | Hub-fetched results carry stale age and typed `widget.*` codes; configurations report only whether a credential exists. | Contract v13; [service widgets](service-widgets.md) |

The table records existing mismatches, not a promise that every listed API
operation is ready for production use. Some schema types are nested Docker
structures rather than separately callable operations. The owning milestone
resolves each mapping when its endpoint and UI slice are implemented.

## Runtime lifecycle contract

[Runtime control](runtime-control.md) defines receipt-backed lifecycle admission.
Contract v11 includes project deploy/down/stop/restart/redeploy/update/restore and
container start/stop/restart/recreate/redeploy. These twelve operations share
one application-owned runtime with receipt-backed admission, exclusion,
cancellation and settlement. Existing operation and activity-read permissions
apply before admission, joins or conflict details. Generic activity writers
cannot complete a runtime-owned run or release its execution slot.

`Prefer: respond-async` returns HTTP 202 for a new admission and HTTP 200 for a
retained or joined admission. Both carry `activityId`, `code` and `activity`;
`activityId` equals `activity.id` and the executor's run UUID. Acceptance never
proves successful execution. A retained `Idempotency-Key` resolves to its original
run after ten minutes and without fresh Docker access. Another caller or changed
digest receives `run.request-mismatch` without the bound ID. Removal retains a
registration tombstone and returns HTTP 410 `runtime.target-removed`.

Legacy project down/restart and container start/stop/restart return HTTP 200
`MessageResponse` with the run ID only after confirmed workflow success. Admitted
unknown, interrupted, cancelled, failed, waiter timeout and writable waiter
cancellation return their coded non-2xx envelopes and the same ID. Project
up/redeploy retain NDJSON activity-started and output frames. A successful stream
ends with `done`; after flushing, non-success is an error frame with `code` and
`activityId` on the existing HTTP 200 stream. Pre-flush admission failures retain
their HTTP status. Disconnect detaches the waiter and cannot cancel execution.

Runtime snapshots require the paired `outcomeState` and `cancelRequested` fields.
Generic historical or unrelated activities may omit both.

Remote admission also projects `outcomeState: unknown` while delivery is pending
or in flight and no authoritative executor answer has arrived. This alone is not
evidence of a lost outcome. Command consumers must read the existing targeted
`RuntimeHubDetail.recovery.unknownReason`: absent means delivery remains
unconfirmed without a recorded evidence-loss reason; present identifies actual
uncertainty such as transport or executor continuity loss. Generic list/SSE
knowledge alone must not trigger an outcome-loss warning on every remote Start.
If targeted detail is unavailable, keep the outcome unconfirmed; do not infer
success, progress, evidence loss or permission to replay. These semantics add no
projection field or vocabulary and apply before command UI capabilities open.

Manual recovery
requires effective global administration plus activity read/cancel access,
reason and acknowledgment that the executor stopped and Docker state was checked.
Recovery details preserve executor evidence beside the immutable hub disposition;
release cannot fabricate successful effects or replay execution.

The trusted agent receiver registers execute/query/cancel and registration/target
metadata routes with the existing manager credential. Ordinary bearer,
administrator and bootstrap credentials cannot grant receiver authority. Direct
and Edge requests recheck agent access and compatibility; Edge has no Direct
fallback. Numeric agent contract version and minimum are both 11. The fingerprint
hashes the exact `types/contract/testdata/agent-hub-v11.json` bytes, retaining the
historical fixtures and the accepted runtime, image and vulnerability surfaces.
It includes volume backup routes, schemas, codes, upload reasons and transport
limits, plus agent-only target sync metadata.
See [images and updates](images-updates.md) for update, restore and policy execution.

Preparation progress (contract 34, #871): `RuntimeTargetRequest.preparationKey` is sent
only to agents admitted at contract 34 or later. The agent route
`GET /api/environments/0/runtime-target/progress/{key}` (Edge command
`runtime.resolve_progress`) takes `managerId`, `registrationId`, `executorGeneration`
and `targetId` and answers only for its current registration and the target its
Resolve validated. The hub route
`GET /environments/{id}/updater/projects/{projectId}/update-preparation/{key}` stays on
the hub, requires the stack update grants and the starting actor, and forwards remote
reads through the runtime sender. Both answer `UpdatePreparation`; unknown, expired,
evicted and foreign keys share the `available: false` shape. Details:
[update and deploy clarity](update-deploy-clarity.md).
The v3 and v4 fixtures are preserved. Runtime queries have no compatibility
exception. Existing health/version/self-upgrade exceptions, `tunnel/v1`, historical OpenAPI and
shipped migrations remain unchanged.

The shared foundation owns runtime wire types, current exports and route
snapshots. Command, log and session mappings retain their own consumer boundaries;
UI capabilities stay unavailable until their complete mappings pass. Runtime JSON
logs reuse Echo WS outside the Huma export. The CLI treats EOF before explicit
`done` as interruption while preserving progress and terminal errors.

Lifecycle result reasons include `deploy.point-unavailable`, `deploy.point-no-baseline`, `update.service-coupled` and
`settings.invalid-time-zone`, declared by `types/image/reason.go`.

## Stable message codes

`types/activity/code.go` owns the code catalogue. OpenAPI exposes these values as
`messageCode` enums for activity and event responses. Display text is separate;
callers creating events must send a listed code. A run status transition uses
`activity.<status>`; admission results use `run.*`. The catalogue is:

| Family | Codes |
| --- | --- |
| `run` | `run.started`, `run.joined`, `run.fresh`, `run.busy`, `run.cancelling`, `run.request-mismatch` |
| `runtime` | `runtime.outcome-unknown`, `runtime.interrupted`, `runtime.cancelled`, `runtime.failed`, `runtime.wait-timeout`, `runtime.waiter-disconnected`, `runtime.parent-unresolved`, `runtime.target-removed`, `runtime.target-changed`, `runtime.target-unavailable`, `runtime.invalid-acknowledgement`, `runtime.peer-acknowledged`, `runtime.parent-acknowledged`, `runtime.idempotency-mismatch` |
| `activity` | `activity.queued`, `activity.running`, `activity.success`, `activity.failed`, `activity.cancelled`, `activity.message` |
| `deploy` | `deploy.pull`, `deploy.rebuild-unsupported-agent` |
| `job` | `job.queued`, `job.waiting`, `job.running`, `job.retrying`, `job.succeeded`, `job.partial`, `job.skipped`, `job.failed`, `job.needs_attention`, `job.canceled` |
| `container` | `container.die`, `container.oom`, `container.rename`, `container.unhealthy`, `container.start`, `container.stop`, `container.restart`, `container.delete`, `container.create`, `container.scan`, `container.update`, `container.deploy`, `container.kill`, `container.pause`, `container.unpause`, `container.error`, `container.origin-locked`, `container.recreate-recovered`, `container.recreate-ambiguous` |
| `image` | `image.untag`, `image.import`, `image.prune`, `image.pull`, `image.load`, `image.tag`, `image.commit`, `image.delete`, `image.scan`, `image.error`, `image.vulnerability_scan` |
| `volume` | `volume.prune`, `volume.create`, `volume.rename`, `volume.delete`, `volume.error`, `volume.file.create`, `volume.file.delete`, `volume.file.upload`, `volume.file.update`, `volume.workspace.update`, `volume.backup.create`, `volume.backup.delete`, `volume.backup.restore`, `volume.backup.restore_files`, `volume.backup.download`, `volume.backup.target.key_viewed` |
| `network` | `network.prune`, `network.create`, `network.delete`, `network.connect`, `network.disconnect`, `network.error` |
| `project` | `project.deploy`, `project.delete`, `project.start`, `project.stop`, `project.create`, `project.update`, `project.error` |
| `system` | `system.prune`, `system.auto_update`, `system.upgrade` |
| `user` | `user.login`, `user.logout` |
| `environment` | `environment.create`, `environment.connect`, `environment.disconnect`, `environment.update`, `environment.delete`, `environment.api_key.regenerated`, `environment.mtls.ca_generated`, `environment.mtls.cert_issued`, `environment.mtls.enroll`, `environment.mtls.download` |
| `notification` | `notification.send` |
| `load` | `load.sustained` |
| `container.condition` | `container.condition.down`, `container.condition.unhealthy`, `container.condition.restart-loop`, `container.condition.running-again` |

## Run gate

The agreed single-hub model, including admission, cancellation, restart
recovery, operational error codes and adapter contract consequences, is in the
[run-gate record](run-gate.md).

Run detail returns the most recent 256 distinct step transitions. Repeated
messages within one step do not consume this limit. A closed step before the
last step is reported as `success` when the next step starts, even if that step
logged warning or error messages; the last step inherits the run's terminal
status. Clients should use message levels for per-step warnings and errors.

Event history keeps the newest `activityEventLimit` entries hub-wide (default 500).
Completed activity history keeps `activityRunLimit` entries per environment
(default 100); active runs are never pruned ([activity retention](activity-retention.md)). Environment overrides follow Arcane settings
initialization and do not fail startup on invalid values. Generic cancellation
resolves runtime receipt ownership before falling back to a legacy worker signal.
Receipt-backed cancellation and outcome knowledge do not introduce new terminal
activity statuses.

## Volume backup admissions and target metadata

Backup create, the three restore kinds, repository check and target test return
202 after admission; restore responses carry `activityId` and `restoreId`.
Overview preserves running identifiers for clients that lost an admission response.
A lost response never implies permission to repeat a POST. The owning host supplies
`timeZone` and scheduler-derived `nextRunAt` without hub recomputation.

`BackupProblem` advertises safe stable codes and upload reasons through OpenAPI,
generated TypeScript, the v9 fingerprint and EN/DE catalogues. Ordinary target
projections contain no secret or recovery key. Agent-only sync schemas are
referenced by `x-agent-volume-target-sync` in the hub export, without registering
a hub metadata receiver. Hub database archive routes retain their separate
contract. The retired system-managed volume routes are absent.

Snapshot availability is a stored observation with an optional timestamp; execution
outcomes remain separate. List, overview and repository GET perform metadata reads
only. Explicit snapshot reads and repository checks reconcile observations. Download
activities remain discoverable through overview until streaming and confirmed helper
cleanup finish. The synchronous delete route propagates request cancellation to its
worker; accepted create/restore/check workers retain their application lifetime.

Auto Heal outcome codes: `autoheal.restarted`, `autoheal.restart-failed`, `autoheal.limit-reached`, `autoheal.interrupted`.
A failed target delivery writes the event code `notification.delivery-failed` with the provider and a classified reason.

## Notification and Auto Heal foundation

Contract v10/minimum v10 adds typed provider configuration components, the event
map, `credentialsSet`, classified notification test results and host dispatch
shapes. New delivery kinds are `backup_failed` and the v10 `auto_heal` shape;
`deploy_failed` and availability are hub-owned. Legacy fan-out kinds retain their
existing payloads without an `eventId` requirement.

Auto Heal GET/PUT uses a dedicated typed contract on hub, Direct and Edge hosts.
Validation returns a 400 `autoheal.settings-invalid` with a JSON-pointer field;
environment management returns 409 `autoheal.settings-env-managed`. Generic
settings reject Auto Heal keys before any partial write. Agent-access transport
refusals retain their shared envelope. Notification settings/configuration
failures and single-provider probe contention have typed problem responses.

## Container and host operations contract v11

Container summary and detail expose detected `origin` and `originSource`. The hub
applies registration-bound manual assignments to local, Direct and Edge inventory
responses. PUT/DELETE `…/containers/{containerId}/origin` use `containers:edit`;
assignment checks a fresh Docker identity. External replacement or name reuse
makes an assignment unconfirmed. Compose children, Unraid and protected-self
containers remain locked at admission and at the Docker effect boundary.

POST `…/containers/{containerId}/recreate` requires `{edit}`, an
`Idempotency-Key` and `Prefer: respond-async`. Redeploy uses the same runtime
contract without a body. Recreate edits are strictly decoded and bounded to
64 KiB at both intake and receiver; absent pointer sections preserve inspected
values, while supplied empty sections clear them. The semantic digest owns a deep
copy, sorts maps and preserves array order. Changed edits under a retained key
return `runtime.idempotency-mismatch`. The old synchronous edit route and
headerless redeploy return 409 `update.path-retired`.

Successful run snapshots and queries carry `result: {oldId,newId,oldName,newName}`.
That result is owned by the compact receipt, survives activity-history clearing
and process restart, and is returned when retrying the removed old ID with the
original key. Terminal projection conditionally moves an existing manual origin
assignment in the same transaction; a reset or removed registration cannot be
recreated by a late result. Recreate and redeploy hold container scope and also
exclude the parent stack and policy operations. Activity metadata carries changed
field names only. Startup journal recovery precedes ordinary interruption
settlement and never replays pull or create; uncertain Docker observations retain
`container.recreate-ambiguous`, while restored originals use
`container.recreate-recovered`.

POST `…/projects/{projectId}/stop` accepts no options and stops the explicit full
resolved service list. Down keeps removing containers. Both write stopped status
only after success. Hub setting `stackStopMode` is `down` by default and accepts
`down` or `stop`; it is read from environment 0 and never proxied to agents. Tracked
stacks without containers expose resolved definition services as `not-created`;
invalid definitions yield `definitionHint: definition-invalid` with no services.
The dependency-aware cache follows includes, env inputs and standard overrides,
with at most four concurrent Compose reads. Single-service restart remains
`restart-project` with `restartServices: [service]`; its key includes the service
selection and admission remains stack-scoped.

The `x-docklet-container-host-v11` OpenAPI extension retains the shared shell,
host-maintenance and availability DTOs. Shell protocol v1 includes binary
stdin/stdout, strict resize and close client controls, and the authoritative
server exit. D5 adds `ContainerShellClose` to the unreleased v11 fixture and
fingerprint while keeping version/minimum 11. Browser-first closure drains the
agent exit for at most five seconds; unknown ends carry no shell-specific code.
The `openContainerShell` descriptor uses `containers:exec`, current running/host
availability, standby eligibility and no origin lock (D4).
See [container shell](container-shell.md) for the complete protocol.
The extension also includes host name/colour,
restart run states and typed problem codes. The agent-only POST `/api/system/agent/restart` now answers 202
`{instanceId}` after resolving and inspecting self; unsupported receivers return
409 `agent.restart-unsupported` before any restart effect. The hub-only POST
`/environments/{id}/agent/restart` returns 202 with `AgentRestartRun`; GET
`/environments/{id}/agent/restarts/{runId}` reads its durable state and code.
Reservation excludes all runtime intake in the same SQLite write transaction.
`sent` commits before the single POST; `awaiting` records an acknowledgement
received before the deadline, independently of the optional Direct response
body. Only 202 and 409 `agent.restart-unsupported` are definitive answers; any
other response is kept like a lost answer. Late replies/proofs cannot replace the deadline
result; timely joined evidence can be persisted later. Recovery never resends: an unsent reservation settles
`agent.restart-interrupted`, while sent runs observe until the stored deadline.
Terminal codes survive history pruning and process restart. `/health` includes a UUID generated once per process;
`health.InstanceID()` exposes that same identity to host-maintenance wiring.

Host edits validate trimmed names of 1–40 Unicode code points and
case-insensitive uniqueness in the registration/rename write transaction.
The optional colour is lowercase `#rrggbb` or null. Endpoint, API-key and
access-token writes atomically increment `credential_revision`, including manual
token replacement that retains the key ID. An unchanged value supplied again
also advances the revision conservatively.

The deliberate connection test uses `resource_action` activity history and
returns `EnvironmentTest.status` `online` or `standby-opened`; offline returns
502 `host.unreachable`. Typed agent refusals keep their host-access envelope.
Periodic health checks use the service directly without creating user activities.

For upstream 401/403, the shared bounded refusal classifier maps 403
`settings.ui-configuration-disabled` to `agent.ui-configuration-disabled` and
401/403 `agent.update-required` to the same code. Unknown, malformed or oversized
bodies map to `agent.invalid-token`. These upstream refusals always return 502
and cannot clear the browser's hub identity. Local compatibility-gate refusals
retain the existing 409 `agent.update-required` response.

Host refusal declarations include `EnvironmentHostProblem` on host mutation,
check/reconnect, agent settings and runtime admission errors. The final image API
pass preserves both this schema and the typed error body. A policy child refused
by restart admission persists `host.restarting` in the shared reason vocabulary
instead of a generic persistence error. Contract version 11 remains the boundary.

## Bind mounts and backup completion (v12)

Agent contract v12, minimum v12, adds bind list and size routes and the agent-only
target probe. Bind keys reuse volume workspace and backup routes with literal
host-path admission and per-operation type witnesses. The target probe is published
in `x-agent-volume-target-probe`; hub client forwarding to it is refused.
`volume.binds.list`, `volume.binds.size` and `volume.backup.target.probe` are explicit
Edge commands. Hub and agents upgrade together; `tunnel/v1` is unchanged.

Target delivery exposes identity-scoped per-host receipt/attempt projections.
Environment DTOs include the non-secret `registrationRevision`. The
`backupDefaultRetentionCount` setting initializes new plans only (default 7,
0 keeps all, maximum 3650). Hub archives retain independent local and target-copy
outcomes. No database migration or helper image change is required.

## Runtime history, service widgets and preferences (v13)

Agent contract v13, minimum v13, adds `GET /api/environments/0/history/sample` and the
Edge command `history.sample` (`HistorySample`, 4 MiB on both transports). The hub
alone serves the history, runtime-condition and capacity reads (`HistoryResponse`,
`HistoryConditions`, `HistoryCapacity`); they are never forwarded to an agent. Service
widget routes (`/api/service-widgets/...`) exist only in the hub. Profile preferences
use `GET /auth/me/ui-preferences` and `PUT /auth/me/ui-preferences/{section}`
(`PreferencesDocument`). New codes: `history.*`, `widget.*`, `preferences.*` and the
notification event `sustained_load`. Migrations 016 and 017 run forward at hub and agent
start. Hub and agents upgrade together; `tunnel/v1` is unchanged. Details:
[runtime history](runtime-history.md), [service widgets](service-widgets.md),
[preferences](preferences.md).

## Pre-release hardening (v16)

Agent contract v16, minimum v16, is a protocol break: hub and agents upgrade together and
a v15 agent is shown as update-required. The webhook module is removed: its four routes
and `POST /api/webhooks/trigger/{token}` answer 404, `webhooks:*` permissions and
`webhook.*` event codes are gone, and migration 020 drops the table, its grants, role
entries and events. Notification webhooks (generic, Discord, Google Chat, Matrix) are
unchanged. The remote CLI is removed; hub commands (`generate`, `version`, `health`,
`openapi`, `config-schema`, `restore-hub`, `upgrade`) stay in the hub binary.

Paths under `/api/environments/` have one route identity before any check or forwarding,
on hub-local, Direct and Edge hosts alike. An encoded unreserved byte (letters, digits,
`- . _ ~`), an encoded `/ ? # % \`, a decoded whitespace or control character or malformed UTF-8 answers
400 with the request problem `request.path-encoded` (`RequestProblem`, separate from
activity codes). An empty segment, a trailing `/` or a literal `.` or `..` segment answers
404 like an unmatched route. Other escapes (`%3A` in image IDs, non-ASCII names) and
query strings are unchanged. On the hub's shared HTTP/gRPC listener these paths always
reach the API router, never the Edge tunnel gRPC endpoint. Image routes are addressed by image ID; a reference
containing `/` cannot be used as a path segment. Every literal segment of a registered
environment route and of the Edge command table uses unreserved characters only.

An agent restart refused by a busy agent (a running volume backup, bind snapshot or
restore) ends as a failed restart run with code `host.busy`; migration 020 admits that
code in `agent_restart_requests`. Details: [host maintenance](host-maintenance.md).

The unreleased v17 self-update recovery envelope is described in [in-app updates](app-updates.md).
Terminal health failures use `update.self-failed`; a helper refusal of an unsupported
Compose layout (a literal hub image) uses `update.self-unsupported-layout` from contract 34;
an unconfirmed interrupted operation uses `update.outcome-unknown`. From contract 35 a Compose
input the helper cannot read (permission or IO) uses `update.self-file-unreadable`; unlike the
layout refusal it is not remembered, so a fixed permission is eligible again. Both retain the existing failed activity
status and are separate from the immutable helper phase evidence.

The proxy module records a confirmed administrator override as `proxy.operation.released`.
The audit event and reservation release commit together; actor, operation and target hashes remain available.

### Peer identity confirmation (agent contract v20)

Runtime target metadata and execution options accept an optional
`acknowledgedUncertainty` SHA-256 digest. Empty acknowledgements preserve the
v18/v19 semantic encoding and are omitted from the wire. Confirmed requests
require agent contract v20 before dispatch. Direct and Edge carry the explicit
`X-Docklet-Hub-Contract` announcement; missing or invalid announcements select the
legacy three-field blocker and cannot authorize a confirmation. The supported
v18/v19 fingerprints remain frozen.

A confirmable `runtime.target-unavailable` response includes a sanitized
`uncertainty` digest, total count, and at most sixteen display peers. The digest
covers the complete sorted peer ID/reason set, with newline separators. Display
pagination is independent of fleet size. A changed set requires another explicit
confirmation; a proven duplicate is always non-confirmable. Admission bodies for
ordinary project actions and flat deployment options accept the digest. Update
admission preserves all lifecycle request fields alongside it. Unknown members
remain rejected. Container recreate (`RecreateRequest`), container image update
(`VerifiedImageRequest`) and container image restore carry no acknowledgement; their
confirmable refusals stay refusals in the web.

Receipts retain `acknowledged_uncertainty` and a bounded `peer_overrides` snapshot
independently of activity history. Actual-use audit uses
`runtime.peer-acknowledged` with count and at most sixteen safe peer descriptions.
Unused supplied acknowledgements do not create audit entries.

Since M34 an M34 or newer hub or agent never produces the confirmable response:
unreadable peers are skipped and a duplicate refuses only name-addressed lookups
([independent stacks](stack-env-and-peers.md)). The v20 wire, validation and
receipt fields stay unchanged for 1.2.0 peers. A supplied digest is accepted and
leaves the result unchanged.

## Compose attribution refusal

Contract v27 adds `compose.env-attribution-unavailable` to operation problems,
HTTP runtime failures and lifecycle result reasons. Deploy/redeploy keep the
terminal `runtime.failed` message code and carry the safe 503 refusal in
`imageLifecycle.code`. The minimum agent contract remains 18; older agents
retain their previous behaviour. Historical v26 manifest bytes remain frozen.

## Outside-project binding path

Contract v28 adds an optional `path` to `ImageProblem.binding`. Only the
`outside-project` reason sets it, and only for a literal `env_file`, `configs`
or `secrets` path as written in the Compose file of at most 512 bytes. Resolved
inputs may carry interpolated values or host translations, so they stay
unnamed. The UI names the input and otherwise keeps the generic text. The minimum
agent contract remains 18; historical v27 manifest bytes remain frozen.

Without a contract change, `outside-project` later narrowed: an `env_file`
beside the stack inside the projects directory is a hash-only lifecycle input;
every other file outside the stack directory still refuses
(see stack-env-and-peers.md). Older agents keep refusing beside env files too.

## Rebuild advice (v29)

Contract v29 adds an optional `rebuildAdvice` object to `ImageUpdateInfo`:
image ID, qualifying finding count, highest severity, KEV flag, completed scan
time and image creation time. It appears only on results with state `local`
whose latest completed scan of that image ID (and platform) has fixable findings
that are not ignored and are High, Critical or, with threat intelligence
enabled, KEV-listed. Container details may add `compose` (`build`, `image` or
`external`). Only `build` carries a path: the host directory of the Docklet
stack whose recorded build outputs include the container's image reference or
the Compose default corresponding to its deterministic deploy tag.
No path from container labels is read.
The node that owns the scan data produces the field; the hub transports it
unchanged. Callers without `vulnerabilities:read` never receive it: the hub
marks forwarded requests with `X-Docklet-Vulnerabilities-Hidden` and keeps their
inventory snapshots apart. The nested advice schemas are part of the
fingerprint. The minimum agent contract remains 18; historical v28 manifest
bytes remain frozen.

`GET /api/environments/{id}/image-updates/check-local?imageRef=<ref>` uses the
same permission and response as the reference check. It observes Docker
provenance and stores checked-local results for the image and matching running
image IDs. Digest and registry-backed references return `unchecked` with no
write. An inspect failure returns a check-unavailable error with no write.
The agent endpoint uses environment `0` and Edge command
`image_update.check_local`. The hub gates remote dispatch at contract 29.
The operation skips policy bookkeeping and performs no registry reads.

## Final deployment health-wait control (v30)

Contract v30 adds `POST /api/environments/0/runtime-runs/{runId}/skip-health-wait`
and Edge command `runtime.skip_health_wait`. The hub route uses the existing
activity cancellation grants. The receiver checks the full receipt identity;
absent and pending runs refuse without fencing or dispatch effects. Both HTTP
200 and 409 carry `RuntimeHealthSkip`. Send admission requires contract 30 on
the credential session and exact Direct endpoint or Edge tunnel carrying the call.
An absent verdict or older agent returns `unsupported-agent` without skip traffic.
The global minimum stays 18 and v29 manifest bytes and fingerprints stay frozen.

Only plain deploy/redeploy final waits can be released. Acceptance lives in
memory; an executor crash before settlement interrupts the run. The hub stores
no skip intent and never replays it after restart. Successful settlement alone
stores `deploy.health-wait-skipped` at warning level with three bounded service
lists; `runtime.health-wait-skip-accepted` is a best-effort informational audit.
Cancelled or failed runs have no outcome warning. Previously recorded baseline
payloads and restore points remain; the new deployment has no available baseline.
An external actor replacing a replica between the snapshot and Compose Start's
own container list is outside the supported wait parity boundary.

## Compact finding list (v30, additive)

`GET /api/environments/{id}/vulnerabilities/all?compact=true` returns the same
rows, order and pagination without `description` and `references`. Those two
fields make up most of a row; the advisory read
(`vulnerabilities/advisories/{key}`) still returns them. The web transport
always requests the compact form for its full per-host list, which keeps the
relayed response below `vulnerability.ResponseLimit` (32 MiB). Agents up to
contract 29 ignore the parameter and send full rows. The minimum agent contract
remains 18; historical v29 manifest bytes remain frozen.
The option belongs to the same unreleased v30 surface as the health-wait
control; agents need no separate negotiation for it.
