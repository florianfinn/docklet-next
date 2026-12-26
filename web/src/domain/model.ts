/*
 * Typed domain of the prototype. UI code depends only on these types and the
 * adapter interface in data/adapter.ts, never on demo fixtures.
 */

import type { ScanSchedule } from "./scan-schedule";
import type { Schedule } from "./schedule";
import type { SecurityWorkload } from "./security-workloads";

export type Tone =
  | "ok"
  | "warn"
  | "err"
  | "info"
  | "accent"
  | "orange"
  | "lime"
  | "cyan"
  | "sky"
  | "violet"
  | "pink"
  | "teal"
  | "rose"
  | "indigo"
  | "gray";

export type HostConnection = "direct" | "edge";
/** "pending": registered during onboarding, agent has not connected yet. */
export type HostStatus = "online" | "standby" | "offline" | "pending" | "update-required" | "token-rejected";

/** File owner IDs used by the agent for project files (PUID/PGID). */
export interface FileOwner {
  uid: number;
  gid: number;
}

/**
 * What the installer checked locally on the host and the agent reported after
 * connecting. The hub cannot check anything before an agent runs there.
 */
export interface AgentReport {
  reportedAt: string;
  projectDirOwner: FileOwner & { name: string };
  projectDirWritable: boolean;
  /** IDs the agent writes project files with and where they came from. */
  fileOwner?: FileOwner;
  fileOwnerSource?: "manual" | "directory-owner";
  socketGid?: number;
  socketGidSource?: "manual" | "detected";
  note: "ok" | "root-owned" | "unraid";
  simulated?: boolean;
}

export interface InventoryObservation {
  recovery?: string;
  scopeStale?: boolean;
  observedAt?: string;
  stale: boolean;
  reason?: "agent.unavailable" | "agent.invalid-token" | "agent.update-required" | "inventory.read-error" | "inventory.mapping-error";
  /** Rows left out of this host's lists because they could not be read; set per kind by the reader that owns the kind. */
  unreadable?: Partial<Record<UnreadableKind, UnreadableRows>>;
}

export type UnreadableKind = "stacks" | "containers" | "images" | "volumes" | "networks";
export interface UnreadableRows { count: number; codes: string[]; names: string[] }

/** Docker daemon facts of a host, plus the hub's own project directory for the local host. */
export interface HostDetails {
  os?: string;
  dockerVersion?: string;
  projectDir?: string;
}

export interface Host {
  networkRoute?: import("./tailnet").NetworkRoute;
  tailnet?: import("./tailnet").TailnetPeer;
  inventory?: InventoryObservation;
  /** Inventory and system metadata have not been read; numeric fields are empty sentinels. */
  detailsUnavailable?: boolean;
  /** Non-secret registration and session identity; a change discards per-host detail reads. */
  identity?: string;
  id: string;
  name: string;
  /** Any CSS colour; used for host bars, chips and topology zones. */
  color: string;
  status: HostStatus;
  connection: HostConnection;
  os: string;
  dockerVersion: string;
  agentVersion: string;
  /** Historical display metadata; never evidence of current credentials or connectivity. */
  componentVersion?: import("@/api/generated/schema").components["schemas"]["VersionInfo"];
  address: string;
  projectDir: string;
  /** Directory holding the agent's own compose.yaml and .env; never a stack directory. */
  installDir: string;
  /** Manual PUID/PGID; undefined means the installer proposal from the directory check. */
  fileOwner?: FileOwner;
  /** Docker socket group, detected by the installer; separate from the file owner. */
  socketGid?: number;
  /** Local installer check, reported by the agent once connected; absent while pending. */
  agentReport?: AgentReport;
  /** Added through the onboarding flow in this demo session. */
  demoAdded?: boolean;
  cpuCores: number;
  memTotalGb: number;
  diskTotalGb: number;
  lastSeen: string;
}

export type ContainerState = "running" | "stopped" | "restarting" | "unknown";
export type Health = "healthy" | "unhealthy" | "starting" | "none";

/** A human-readable image reference; full digests never reach normal UI. */
export interface ImageVersion {
  repository: string;
  tag: string;
  /** Release version mapped from tag or OCI label; absent when unknown. */
  version?: string;
  /** Build or publication date of this image state (ISO). */
  published?: string;
  /** Creation of the running container, the deploy date shown when no build date is known (ISO). */
  deployed?: string;
}

export type RebuildAdvice = import("@/api/generated/schema").components["schemas"]["ImageRebuildAdvice"];
export type RebuildCompose = NonNullable<RebuildAdvice["compose"]>;

export type UpdateLevel = "major" | "minor" | "patch";

export type UpdateInfo = { runningImageRefs?: string[]; runningImageRefsTruncated?: boolean; runningImageRefsDigest?: string; definitionImage?: string; definitionBuildHint?: boolean; code?: string; authState?: string; stale?: boolean; incomplete?: boolean } & (
  | { state: "current"; current: ImageVersion; checkedAt: string; registry: string }
  | {
      state: "version";
      current: ImageVersion;
      latest: ImageVersion;
      level: UpdateLevel;
      checkedAt: string;
      registry: string;
    }
  | {
      /** Same tag, newer image state; version shown only if mapped. */
      state: "rebuild";
      current: ImageVersion;
      latest: ImageVersion;
      checkedAt: string;
      registry: string;
    }
  | { state: "local"; current: ImageVersion; rebuildAdvice?: RebuildAdvice }
  | { state: "error"; current: ImageVersion; message: string; checkedAt: string }
  | { state: "unchecked"; current: ImageVersion }
  | { state: "unknown"; current: ImageVersion; checkedAt?: string });

export interface PortMapping {
  host?: string;
  container: string;
  protocol?: "tcp" | "udp";
}

/**
 * Hub-side runtime condition of one container incarnation (see runtime history design).
 * `containerId` is the inventory id; a condition for another id never applies.
 */
export interface RuntimeCondition {
  containerId: string;
  condition: "running" | "unhealthy" | "down" | "stopped";
  reason: string;
  exitCode?: number;
  restarts10m?: number;
  sampledAt: string;
}

export interface Service {
  /** Hub condition of this service's container, merged from runtime conditions. */
  condition?: RuntimeCondition;
  containersRemoved?: boolean;
  containerId?: string;
  /** Docker container name; the hub keys runtime history by it. */
  containerName?: string;
  name: string;
  /** Empty for a service that is only built locally and was never created (`build:` without `image:`, `buildOnly`). */
  image: ImageVersion;
  buildOnly?: true;
  state: ContainerState;
  health: Health;
  ports: PortMapping[];
  networks: string[];
  restartPolicy: string;
  memLimitMb: number;
  startedAt?: string;
  restarts24h: number;
  update: UpdateInfo;
}

export type AutoUpdateMode = "check" | "scheduled";

/** Only check, or install updates on a typed schedule in the hub time zone. */
export type AutoUpdatePolicy = { mode: "check" } | { mode: "scheduled"; schedule: Schedule };

/** `missing`: image references without a check beyond the services that show none; `notPulled`: absent on the host. */
export interface UpdateGaps { missing: number; notPulled: number }

export interface Stack {
  /** Stack-level build presence; list rows carry no per-service names. */
  hasBuildDirective?: boolean;
  /** Build service names from the stack detail read; absent on list rows. */
  buildServices?: string[];
  /** Root-relative Compose base path when the stack root selects it in a subfolder (#833). */
  composeFile?: string;
  /** A running Compose project Docklet does not track, read only under Stacks → Updates; never selectable or editable. */
  runtimeOnly?: true;
  /** Runtime-only rows: the hub's count of images with updates for the whole project. */
  projectPending?: number;
  definitionHint?: "definition-invalid";
 definitionReason?: "compose.identity-unreadable" | "compose.selection-unsupported" | "compose.env-file-missing" | "compose.variable-missing" | "compose.env-label-invalid" | "compose.env-label-conflict";
 definitionFile?: string;
 /** Missing required variable name; never a value. */
 definitionVariable?: string;
 /** Other stacks with the same effective Compose name; a warning only. */
 composeNamePeers?: string[];
  /** Effective Compose project name when it differs from the display name. */
  composeName?: string;
  path?: string;
  reportedStatus?: string;
  serviceCount?: number;
  runningCount?: number;
  deployHistoryUnavailable?: boolean;
  inventory?: InventoryObservation;
  id: string;
  name: string;
  hostId: string;
  description?: string;
  labels: string[];
  url?: string;
  /** Producer image counts: `missing` images without a usable check (unrecorded or failed), `notPulled` distinct references absent on the host. */
  updateGaps?: UpdateGaps;
  services: Service[];
  autoUpdate: AutoUpdatePolicy;
  lastDeployAt?: string;
  /** Running action id when the stack is busy. */
  busyActionId?: string;
  /** Docker labels of the compose project; the system label marks Docklet's own agent. */
  dockerLabels?: Record<string, string>;
  /** The drift check could not be read; a deploy proceeds only with this digest confirmed (#533). */
  driftUnavailable?: DriftUnavailable;
}
export type DriftUnavailable = import("@/api/generated/schema").components["schemas"]["ProjectDriftUnavailable"];

export type DeployStepKey = "validate" | "pull" | "build" | "create" | "stop" | "start" | "health" | "scan" | "collect" | "save" | "wait" | "connect" | "other";
export type StepState = "pending" | "running" | "done" | "error" | "skipped";

export type SchedulerState = "queued" | "waiting" | "running" | "retrying" | "succeeded" | "partial" | "failed" | "skipped" | "canceled" | "needs_attention";

export interface ActionStep {
  /** Scheduler identity survives localization; terminal states describe outcomes, not phases. */
  schedulerState?: SchedulerState;
  key: DeployStepKey;
  label: string;
  detail?: string;
  state: StepState;
  startedAt?: string;
  finishedAt?: string;
}

export type ActionKind =
  | "activity"
  | "deploy"
  | "redeploy"
  | "update"
  | "restore"
  | "start"
  | "stop"
  | "restart"
  | "check-updates"
  | "scan"
  | "recreate"
  | "reconnect"
  | "onboard"
  | "backup"
  | "repository-check"
  | "volume-restore"
  | "pull"
  | "prune"
  | "agent-restart"
  | "auto-heal"
  | "load-alert";

export type ActionStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";

/** Receipt knowledge is independent of workflow status and verified Docker state. */
export type RuntimeOutcomeState = "known" | "unknown";

/** Both fields are required on runtime projections, including explicit false intent. */
export interface RuntimeKnowledge {
  outcomeState: RuntimeOutcomeState;
  cancelRequested: boolean;
}

/** "cmd" echoes the command, "note" marks the output as simulated; Docker writes progress to stderr. */
export type OutputStream = "cmd" | "stdout" | "stderr" | "note";

/** One line of an action's raw Docker or Compose output, separate from service runtime logs. */
export interface RunOutputLine {
  at: string;
  stream: OutputStream;
  text: string;
  step?: DeployStepKey;
  /** Diagnosis lines that explain a failure or a warning. */
  level?: "error" | "warn";
}

export interface BulkCheckCounts {
  unit: "target";
  planned: number;
  plannedKnown: boolean;
  completed: number;
  succeeded: number;
  failed: number;
  skipped: number;
  updates: number;
}

export interface ActionRun {
  /** Activity batch linkage supplied by the hub. */
  batchId?: string;
  /** Compact scheduler counts shared by list, detail and stream projections. */
  bulk?: BulkCheckCounts;
  recreateResult?: { oldId: string; newId: string; oldName: string; newName: string };
  updateRecovery?: { outcome: "restored" | "restore-failed" | "unavailable" | "not-needed" | "interrupted"; code?: string };
  jobRef?: { jobId: string; runId: string };
  /** A scheduler job run that ended with some targets failed; its activity status is failed. */
  partial?: boolean;
  baselineCode?: string;
  lifecycleCode?: string;
  effectVerified?: boolean;
  id: string;
  kind: ActionKind;
  title: string;
  target: string;
  /** Resolve the display target from the current host list, never a raw environment ID. */
  hostScoped?: boolean;
  /** The target only names the operation (a scheduler job), so it is not repeated next to the title. */
  operationTarget?: boolean;
  hostId?: string;
  stackId?: string;
  containerId?: string;
  services: string[];
  steps: ActionStep[];
  status: ActionStatus;
  /** Runtime receipt knowledge only; historical and unrelated runs may omit it. */
  outcomeState?: RuntimeOutcomeState;
  /** Persisted intent, independent of settled cancellation or rollback. */
  cancelRequested?: boolean;
  progress: number;
  /** Live vulnerability run counters; absent when the run read is unavailable. */
  scanProgress?: number;
  scan?: { targets: number; done: number; failed: number; summary?: import("./security").ScanRunSummary };
  candidateScan?: { targets: number; scanned: number; cached: number; deferred: number; failed: number };
  startedAt: string;
  finishedAt?: string;
  error?: string;
  /** Terminal code of an agent restart run; selects the restart-anyway offer. */
  agentRestartCode?: string;
  log: string[];
  /** Peer stacks this run was confirmed to run despite (#531 audit). */
  peerAudit?: string;
  /** Raw, chronological operation output. */
  output: RunOutputLine[];
  outputTruncated?: boolean;
  /** Restore point created before this run; offered manually after failures. */
  restorePointId?: string;
  pointCode?: string;
  sourceOperation?: string;
  /** Validated result of a successful backup repository check. */
  repositoryCheck?: { snapshotCount: number };
}

export type RuntimeActionRun = ActionRun & RuntimeKnowledge;

export interface RestorePoint {
  id: string;
  stackId: string;
  createdAt: string;
  reason: string;
  images: { service: string; image: ImageVersion }[];
  composeSnapshot: string;
}

export interface StackDetail extends Stack {
  composeProjectHint?: { observed: string; stored: string };
  compose: string;
  env: string;
  /** compose.yaml and .env could not be read; the empty draft must not be written. */
  filesUnavailable?: boolean;
  deployments: ActionRun[];
  restorePoints: RestorePoint[];
}

export type ContainerOrigin = "compose" | "standalone" | "unraid" | "unknown";

export interface ContainerInfo {
  /** Executor projection for the protected self container. */
  redeployDisabled?: boolean;
  /** Hub condition of this container, merged from runtime conditions. */
  condition?: RuntimeCondition;
  imageId?: string;
  /** Manifest platform the daemon reports for this container's image; "unknown" when it reports none. */
  imagePlatform?: string;
  inventory?: InventoryObservation;
  restrictions?: { recreate: boolean; reason: string };
  id: string;
  name: string;
  hostId: string;
  stackId?: string;
  stackName?: string;
  serviceName?: string;
  origin: ContainerOrigin;
  originSource?: "detected" | "manual" | "unconfirmed";
  /** Why origin is unclear or how it was detected; shown in explanations. */
  originNote?: string;
  image: ImageVersion;
  state: ContainerState;
  health: Health;
  ports: PortMapping[];
  networks: string[];
  mounts: string[];
  /** Daemon-reported mounts with their structured target, aligned with `mounts`; display strings are never re-parsed for identity. */
  mountPoints?: { spec: string; target: string }[];
  env: Record<string, string>;
  restartPolicy: string;
  memLimitMb: number;
  startedAt?: string;
  update: UpdateInfo;
  /** Compose container without its own observation: its stack service's observation (calm-ui.md S5); list display only. */
  serviceUpdate?: UpdateInfo;
  /** Standalone containers only; stack services follow their stack's policy. */
  autoUpdate?: AutoUpdatePolicy;
  /** Docker labels; the system label marks Docklet's own agent. */
  dockerLabels?: Record<string, string>;
}

export type LogLevel = "info" | "warn" | "error" | "debug";

export interface LogLine {
  seq?: number;
  stream?: "stdout" | "stderr" | "combined" | "unknown";
  truncated?: boolean;
  id: string;
  ts: string;
  service: string;
  level: LogLevel;
  message: string;
}

export type EventKind = "activity" | "deploy" | "update" | "restart" | "health" | "host" | "backup" | "scan" | "config";
export type EventLevel = "info" | "ok" | "warn" | "error";

export interface OpsEvent {
  id: string;
  at: string;
  kind: EventKind;
  level: EventLevel;
  title: string;
  hostId?: string;
  stackId?: string;
  actionId?: string;
  /** A container runtime condition change from the hub's history (fleet ring feed). */
  condition?: boolean;
}

export type JobKind = "backup" | "scan" | "update-check" | "auto-update";

export interface ScheduledJob {
  id: string;
  kind: JobKind;
  title: string;
  hostId?: string;
  stackId?: string;
  /** Volume of a backup job; its link opens that volume's backups. */
  volumeId?: string;
  nextRunAt?: string;
  enabled?: boolean;
  unavailable?: boolean;
  code?: string;
  cadence: string;
}

/** Samples kept per host metric history; the dashboard chart always shows this many bars. */
export const METRICS_HISTORY_SAMPLES = 60;

export interface HostMetrics {
  diskUnavailable?: boolean;
  inventory?: InventoryObservation;
  cpuCores?: number;
  memTotalGb?: number;
  diskTotalGb?: number;
  hostId: string;
  cpu: number;
  mem: number;
  disk: number;
  cpuHistory: number[];
  memHistory: number[];
}

export interface ContainerMetrics {
  cpu: number;
  memMb: number;
}

export interface MetricsSnapshot {
  at: string;
  simulated: boolean;
  hosts: Record<string, HostMetrics>;
  /** Keyed by container id. */
  containers: Record<string, ContainerMetrics>;
  /** Online hosts whose stats socket failed, or sent nothing in time, before their first sample. */
  unavailable?: readonly string[];
}

export type Severity = "critical" | "high" | "medium" | "low" | "unknown";
export type SecurityCounts = Record<Exclude<Severity, "unknown">, number> & { unknown?: number };

export interface ScannedImage {
  id?: string;
  status?: "pending" | "scanning" | "completed" | "failed";
  /** Failed host/inventory read; an empty scannedAt instead means never scanned. */
  unavailable?: boolean;
  code?: string;
  platform?: string;
  ref: string;
  hostId: string;
  stackId?: string;
  /** Stacks and containers using the image (security cross-links); absent in producers without inventory. */
  workloads?: SecurityWorkload[];
  usage: "running" | "stopped" | "unused";
  counts: SecurityCounts;
  scannedAt: string;
}

export interface Finding {
  id: string;
  severity: Severity;
  pkg: string;
  installed: string;
  fixedIn?: string;
  image: string;
  hostId: string;
  cvss: number;
  title: string;
  imageId?: string;
  knownExploited?: boolean;
  epss?: number;
  risk?: number;
  riskBand?: "none" | "low" | "medium" | "high" | "critical";
}

export interface ScanRun {
  id?: string;
  hostId?: string;
  status?: "completed" | "partial" | "cancelled" | "failed" | "interrupted";
  sampled?: boolean;
  at: string;
  trigger: "scheduled" | "manual";
  counts: SecurityCounts;
}

export interface SecurityOverview {
  unavailable?: { hostId: string; code: string }[];
  nextRun?: string;
  timeZone?: string;
  enabled: boolean;
  schedule: ScanSchedule;
  images: ScannedImage[];
  findings: Finding[];
  history: ScanRun[];
}

/** Active finding counts of one scanned local image (Dashboard); names and usage come from the container inventory. */
export interface ActiveScannedImage {
  /** Docker image id on its host. */
  id: string;
  hostId: string;
  /** Known only where the source names the image (demo); otherwise taken from containers using it. */
  ref?: string;
  inUse: boolean;
  counts: SecurityCounts;
  /** Last completed scan; empty when the image has no completed scan yet. */
  scannedAt: string;
  /** The host could not be read; the counts are the last ones shown. */
  unavailable?: boolean;
}

export interface ActiveSecurity {
  enabled: boolean;
  images: ActiveScannedImage[];
  unavailable: { hostId: string; code: string }[];
}

/** Built-in Docker drivers; plugins remain displayable as arbitrary strings. */
export type NetworkDriver = "bridge" | "host" | "none" | "null" | "macvlan" | "ipvlan" | "overlay";

/** Named IPAM reservation, scoped to one address family. */
export interface NetworkAuxAddress {
  name: string;
  ip: string;
}

export interface TopologyNetwork {
  /** The list identifies this network, but its detail or membership read failed. */
  detailUnavailable?: boolean;
  labels?: Record<string, string>;
  options?: Record<string, string>;
  auxAddresses?: NetworkAuxAddress[];
  auxAddresses6?: NetworkAuxAddress[];
  inventory?: InventoryObservation;
  id: string;
  name: string;
  hostId: string;
  driver: string;
  /** CIDR; absent for host and none. */
  subnet?: string;
  gateway?: string;
  /** Slice of the subnet Docker assigns automatic addresses from (typical for LAN networks). */
  ipRange?: string;
  /** Host interface of macvlan and ipvlan networks, e.g. br0 or eth0. */
  parent?: string;
  /** Subnet set in the IPAM config; Docker accepts static container addresses only then. */
  subnetConfigured?: boolean;
  /** false: IPv6-only network (Docker EnableIPv4 off); absent means IPv4 on, as Docker reports for older engines. */
  ipv4?: boolean;
  /** Docker EnableIPv6; the IPv6 fields below are only set then. */
  ipv6?: boolean;
  /** IPv6 prefix in canonical form, e.g. 2001:db8:1::/64. */
  subnet6?: string;
  gateway6?: string;
  ipRange6?: string;
  /** IPv6 prefix set in the IPAM config; static IPv6 addresses need it. */
  subnet6Configured?: boolean;
  internal: boolean;
  /** Docker's own bridge, host and none networks; never created, removed or reconfigured. */
  builtIn?: boolean;
  /** Compose project that owns the network; Compose recreates or removes it. */
  stackId?: string;
  stackName?: string;
}

export interface NetworkAttachment {
  aliases?: string[];
  containerId: string;
  networkId: string;
  /** Absent on host and none networks, which have no own container address. */
  ip?: string;
  /** Address fixed at connect time instead of taken from the IPAM pool. */
  staticIp?: boolean;
  /** IPv6 address in networks with IPv6; absent when unknown, never derived. */
  ip6?: string;
  staticIp6?: boolean;
}

/** Configured start order between containers (Compose depends_on); not observed traffic. */
export interface TopologyDependency {
  /** Container that waits for `to`. */
  from: string;
  to: string;
}

export interface Topology {
  /** Host-local partial reads, including hosts with no available network rows. */
  inventory?: Record<string, InventoryObservation>;
  networks: TopologyNetwork[];
  attachments: NetworkAttachment[];
  dependencies: TopologyDependency[];
}
