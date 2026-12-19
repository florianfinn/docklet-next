// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Original guarded command and notification consumer for issues #126 and #110. M19 web consumer integration. M21 #438: candidate checks and verified updates. M24 S6: observed recovery and update UI follow-ups.; M36 #568: record baseline without pulling images. M63 #871: the actual attempt key of a stack update and its preparation progress read. M64 #533: one confirmed retry for unparented container actions; the unreadable .env reason of a refused stack action. M64 #533: drift-unavailable and full-set drift digest consent keys.

import { readStackStopMode } from "./settings-core";
import type { components } from "@/api/generated/schema";
import { commandUUID } from "../intent-key";
import type { LifecycleInput } from "@/domain/stack-updates";
import { CancelledError, isCancelledError } from "@tanstack/react-query";
import type { RuntimeAdmission, RuntimeCommandRequest, StackDeployOptions, ContainerCommand, RecreateInput, RuntimeReleaseInput, StackCommand } from "../adapter";
import { AdapterOutcomeError, unavailable } from "../capability";
import type { CapabilityDescriptor, ResourceRef } from "../capability";
import type { CodedActionRun } from "../message-code";
import type { CsrfClient } from "./csrf-client";
import { splitInventoryId } from "./inventory-mapping";
import { isRuntimeTokenReadError } from "./runtime-token-read";
import { mapRuntime, object, runtimeError, runtimeResponseError, type RuntimeDetail, type RuntimeRun } from "./runtime-mapping";
import { pausableTimeout } from "./deadline-pause";
import { confirmRuntimePeers, runtimeParent, type RuntimeParentWarning } from "../runtime-peer-confirmation";
import { projectEnvUnreadable } from "../project-env-problem";
import { MAINTENANCE_CODE } from "./problem-code";
import { readUpdatePreparation, type UpdatePreparationRead } from "./update-preparation";

export const COMMAND_RETRY_MS = 10 * 60_000;
/** Confirmable parent warnings of refused container actions, keyed by their refusal. */
const parentWarnings = new WeakMap<AdapterOutcomeError, RuntimeParentWarning>();
export const RIGHTS_MAX_AGE_MS = 30_000;
const LIMIT = 256;
const stackRoutes: Record<StackCommand, string> = { start: "up", stop: "down", restart: "restart", redeploy: "redeploy", down: "down", "stop-containers": "stop" };
const active = (run: Pick<CodedActionRun, "status">) => run.status === "running" || run.status === "queued";




interface Options {
  baseUrl: string;
  client: CsrfClient;
  capability: (operation: string, ref: ResourceRef) => Promise<CapabilityDescriptor>;
  publish: (run: RuntimeRun, detailed?: boolean) => void;
  unauthorized?: () => void;
  now?: () => number;
  uuid?: () => string;
}

/** Commands own only browser intent and observation. The hub owns admission and effects. */
export function createRuntimeCommands({ baseUrl, client, capability, publish, unauthorized = () => {}, now = () => performance.now(), uuid = commandUUID }: Options) {
  let generation = 0;
  let observed = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let rights: { task: Promise<Record<string, unknown>>; readAt?: number } | undefined;
  const controllers = new Set<AbortController>();
  const pending = new Map<string, Promise<RuntimeAdmission>>();
  const ambiguous = new Set<string>();
  const recreateKeys = new Map<string, string>();
  // Idempotency key of the latest network attempt per stack update input; kept after settling for a final progress read.
  const updateAttempts = new Map<string, string>();
  const attemptScope = (target: string, lifecycle?: LifecycleInput) => `${target}\n${JSON.stringify(lifecycle ?? null)}`;
  const runs = new Map<string, RuntimeRun>();
  const attempts = new Map<string, number>();
  const reads = new Map<string, Promise<RuntimeRun>>();
  const signalKeys = new WeakMap<AbortSignal, number>();
  const detailOwners = new Map<string, number>();
  const explicitFollows = new Set<string>();
  let signalKey = 0;
  const sequences = new Map<string, number>();
  let sequence = 0;
  const check = (version: number) => { if (version !== generation) throw new CancelledError(); };
  const route = (host: string, id: string) => `${baseUrl}/environments/${encodeURIComponent(host)}/runtime-runs/${encodeURIComponent(id)}`;

  function remember(run: RuntimeRun, notify = true, detailed = false) {
    const prior = runs.get(run.id);
    if (prior && prior.hostId !== run.hostId) throw runtimeError("runtime.invalid-response");
    run.runtime = { ...run.runtime, currentIntent: prior?.runtime?.currentIntent || run.runtime?.currentIntent,
      sourceObserved: prior?.runtime?.sourceObserved || run.runtime?.sourceObserved };
    if (!runs.has(run.id) && runs.size >= LIMIT) {
      const finished = [...runs.values()].find((row) => !active(row));
      if (finished) { runs.delete(finished.id); attempts.delete(finished.id); sequences.delete(finished.id); }
      else { sequences.delete(run.id); attempts.delete(run.id); if (notify) publish(run, detailed); return run; }
    }
    runs.set(run.id, run);
    if (notify) publish(run, detailed);
    schedule();
    return run;
  }
  async function request(url: string, init: RequestInit = {}, healthSkip = false): Promise<unknown> {
    const version = generation;
    const controller = new AbortController(); controllers.add(controller);
    const abort = () => controller.abort();
    init.signal?.addEventListener("abort", abort, { once: true });
    if (init.signal?.aborted) abort();
    const stopTimer = pausableTimeout(url.includes("/runtime-runs/") && !init.method ? 40_000 : 15_000, () => controller.abort());
    try {
      const response = await client.fetch(url, { ...init, signal: controller.signal, headers: { Accept: "application/json", ...(init.body ? { "Content-Type": "application/json" } : {}), ...init.headers } });
      check(version);
      let body: unknown;
      try { body = await response.json(); } catch { throw runtimeError("runtime.invalid-response", response.status); }
      check(version);
      if (healthSkip && (response.status === 200 || response.status === 409)) {
        const value = object(object(body).data);
        const reasons = ["not-waiting", "finished", "cancelled", "already-requested", "unsupported-run", "unsupported-agent"];
        if (response.status === 200 && value.result === "accepted" && value.reason === undefined) return value;
        if (response.status === 409 && value.result === "refused" && reasons.includes(value.reason as string)) return value;
        throw runtimeResponseError(body, response.status);
      }
      if (!response.ok) throw runtimeResponseError(body, response.status);
      if (response.status !== 200 || object(body).success !== true || !object(body).data) throw runtimeError("runtime.invalid-response", response.status);
      return object(body).data;
    } catch (error) {
      check(version);
      if (error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.status === 401) { unauthorized(); throw error; }
      throw error instanceof AdapterOutcomeError ? error : runtimeError("http.error");
    }
    finally { stopTimer(); init.signal?.removeEventListener("abort", abort); controllers.delete(controller); }
  }
  async function access(host: string) {
    const version = generation;
    if (!rights || (rights.readAt !== undefined && now() - rights.readAt >= RIGHTS_MAX_AGE_MS)) {
      const entry: NonNullable<typeof rights> = { task: request(`${baseUrl}/auth/me`).then((data) => {
        check(version);
        const user = object(data), permissions = object(user.permissionsByEnv);
        // The hub serializes an empty environment permission slice as null.
        if (typeof user.isGlobalAdmin !== "boolean" || !user.permissionsByEnv || typeof user.permissionsByEnv !== "object" || Array.isArray(user.permissionsByEnv) ||
            Object.values(permissions).some((list) => list !== null && (!Array.isArray(list) || list.some((item) => typeof item !== "string")))) {
          throw runtimeError("runtime.permissions-unavailable");
        }
        if (rights === entry) entry.readAt = now();
        return user;
      }) };
      rights = entry;
      void entry.task.catch(() => { if (rights === entry) rights = undefined; });
    }
    let user: Record<string, unknown>;
    try { user = await rights.task; }
    catch (error) {
      check(version);
      if (error instanceof AdapterOutcomeError && error.outcome.kind === "error" && (error.outcome.status === 401 || error.outcome.code === MAINTENANCE_CODE)) throw error;
      throw runtimeError("runtime.permissions-unavailable");
    }
    check(version);
    const permissions = object(user.permissionsByEnv);
    const allowed = (permission: string) => [permissions.global, permissions[host]].some((list) => Array.isArray(list) && list.includes(permission));
    const canCancel = allowed("activities:read") && allowed("activities:cancel");
    return { canCancel, canRelease: canCancel && user.isGlobalAdmin === true };
  }
  async function detail(host: string, id: string, refresh = false, notify = true, signal?: AbortSignal): Promise<RuntimeRun> {
    if (signal && !signalKeys.has(signal)) signalKeys.set(signal, ++signalKey);
    const key = `${host}~${id}:${refresh}:${notify}:${signal ? signalKeys.get(signal) : "shared"}`;
    const existing = reads.get(key); if (existing) return existing;
    const version = generation, started = ++sequence;
    const task = (async () => {
      const [data, grants] = await Promise.all([request(`${route(host, id)}${refresh ? "?refresh=true" : ""}`, { signal }), access(host).catch((error: unknown) => {
        if (error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.code === "runtime.permissions-unavailable") return { permissionsUnavailable: true };
        throw error;
      })]);
      check(version);
      if (signal?.aborted) throw new CancelledError();
      const dto = data as RuntimeDetail;
      const run = mapRuntime(dto?.activity, host, id, dto, grants);
      if (runs.has(id) && runs.get(id)!.hostId !== host) throw runtimeError("runtime.invalid-response");
      if (started < (sequences.get(id) ?? 0)) return runs.get(id) ?? run;
      sequences.set(id, started);
      return remember(run, notify, true);
    })();
    reads.set(key, task);
    try { return await task; } finally { if (reads.get(key) === task) reads.delete(key); }
  }
  async function project(run: CodedActionRun): Promise<CodedActionRun> {
    if (run.outcomeState === undefined) return run;
    const version = generation, started = ++sequence;
    try { return await detail(run.hostId!, run.id, false, false); }
    catch (error) {
      check(version);
      if (isCancelledError(error) || (error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.status === 401)) throw error;
      const retained = runs.get(run.id);
      if (!retained || retained.hostId !== run.hostId) return run;
      // A settled generic row can supersede only active retained recovery after a failed read.
      if (active(run) || !active(retained) || (sequences.get(run.id) ?? 0) > started ||
          (retained.status === run.status && retained.outcomeState === run.outcomeState)) return retained;
      sequences.set(run.id, started);
      return remember({ ...run, runtime: undefined } as RuntimeRun, false);
    }
  }
  function mergeSummary(run: CodedActionRun): CodedActionRun {
    const prior = runs.get(run.id);
    if (!prior || prior.hostId !== run.hostId) return run;
    if ((!active(prior) && active(run)) || (prior.outcomeState === "known" && run.outcomeState === "unknown")) return prior;
    const incoming = run as RuntimeRun;
    const same = prior.status === run.status && prior.outcomeState === run.outcomeState;
    const merged = { ...prior, ...incoming, cancelRequested: run.cancelRequested || prior.cancelRequested,
      runtime: { ...(same ? prior.runtime : {}), ...incoming.runtime, currentIntent: prior.runtime?.currentIntent } } as RuntimeRun;
    if (same && !incoming.runtime?.unknownReason && prior.runtime?.unknownReason) merged.runtime!.unknownReason = prior.runtime.unknownReason;
    runs.set(run.id, merged);
    return merged;
  }
  function schedule() {
    if (!observed || timer) return;
    const watched = [...runs.values()].filter((run) => active(run) && (run.runtime?.currentIntent || detailOwners.has(run.id) || explicitFollows.has(run.id)) && !run.runtime?.unknownReason && (attempts.get(run.id) ?? 0) < 3);
    if (!watched.length) return;
    const version = generation;
    timer = setTimeout(() => {
      timer = undefined;
      void Promise.all(watched.filter((run) => run.runtime?.currentIntent || detailOwners.has(run.id) || explicitFollows.has(run.id)).map(async (run) => {
        attempts.set(run.id, (attempts.get(run.id) ?? 0) + 1);
        try {
          const next = await detail(run.hostId!, run.id);
          check(version);
          if (next.outcomeState === "known") attempts.set(run.id, 0);
        } catch { /* Bounded read failure retains the last observation. */ }
      })).then(() => { if (version === generation) schedule(); });
    }, 2_000);
  }
  function admit(kind: "stack" | "container", target: string, command: StackCommand | ContainerCommand | "update" | "restore" | "recreate", lifecycle?: LifecycleInput, recreate?: { edit: RecreateInput; key?: string }, service?: Pick<components["schemas"]["ActivityRuntimeOptions"], "restartServices">, verified?: { expectedManifest?: string; autoRestore?: boolean }, acknowledgedUncertainty = "", frozenSuffix?: string, deployOptions?: StackDeployOptions, confirm = true): Promise<RuntimeAdmission> {
    if (deployOptions !== undefined && (kind !== "stack" || !["start", "redeploy"].includes(command) || !validStackDeployOptions(deployOptions))) return Promise.reject(runtimeError("runtime.invalid-command"));
    let host: string, raw: string;
    try { [host, raw] = splitInventoryId(target); } catch { return Promise.reject(runtimeError("runtime.invalid-target")); }
    const imageOperation = kind === "stack" && (command === "update" || command === "restore");
    const suffix = imageOperation || command === "recreate" || (kind === "container" && (command === "update" || command === "restore")) ? command : kind === "stack" ? stackRoutes[command as StackCommand] : ["start", "stop", "restart"].includes(command) ? command : undefined;
    if (!suffix) return Promise.reject(runtimeError("runtime.invalid-command"));
    let refusedSuffix: string | undefined;
 const scope = `${kind}:${target}`, key = `${scope}:${command}:${acknowledgedUncertainty}:${deployOptions ? JSON.stringify(deployOptions) : service ? JSON.stringify(service) : recreate ? JSON.stringify(recreate) : imageOperation ? JSON.stringify(lifecycle) : verified ? JSON.stringify(verified) : ""}`;
    if (ambiguous.has(scope) && (!recreate?.key || recreateKeys.get(scope) !== recreate.key)) return Promise.reject(runtimeError("runtime.admission-unknown"));
    const existing = pending.get(key); if (existing) return existing.then((result) => ({ ...result, outcome: "joined" }));
    // A new attempt forgets the previous attempt's key first, so a refusal never reads older progress.
    const attempt = kind === "stack" && command === "update" ? attemptScope(target, lifecycle) : undefined;
    if (attempt) updateAttempts.delete(attempt);
    if (ambiguous.size + pending.size + [...runs.values()].filter(active).length >= LIMIT) return Promise.reject(runtimeError("runtime.pending-limit"));
    const version = generation;
    const task = (async () => {
      const operation = service ? "restartService" : recreate ? "recreateContainer" : imageOperation ? command === "update" ? "installStackUpdates" : "restoreRestorePoint" : kind === "container" && command === "update" ? "installContainerUpdate" : kind === "container" && command === "restore" ? "restoreContainerImage" : kind === "stack" ? command === "redeploy" ? "redeployStack" : "runStackCommand" : "runContainerCommand";
      if (imageOperation) {
        if (!lifecycle || !/^[a-f0-9]{64}$/.test(lifecycle.expectedRevision) || (command === "restore" && !lifecycle.pointId) || !digest(lifecycle.driftUnavailableAccepted)) throw runtimeError("runtime.invalid-target");
        for (const read of command === "restore" ? ["getUpdateBaseline", "listRestorePoints"] : ["getUpdateBaseline"]) { const cap = await capability(read, { kind: "stack", id: target }); check(version); if (!cap.available) throw unavailable(read, cap.resourceRef, cap.disabledReasonCode); }
      }
      const descriptor = await capability(operation, { kind, id: target }); check(version);
      if (!descriptor.available) throw unavailable(operation, descriptor.resourceRef, descriptor.disabledReasonCode);
      const commandSuffix = frozenSuffix ?? (kind === "container" && command === "restore" ? "previous-image/restore" : kind === "stack" && command === "stop" ? (await readStackStopMode(baseUrl, client) === "stop" ? "stop" : "down") : suffix);
      refusedSuffix = commandSuffix;
      check(version);
      let idempotencyKey: string;
      try { idempotencyKey = recreate?.key ?? uuid();
        if (recreate) recreateKeys.set(scope, idempotencyKey); } catch { throw runtimeError("runtime.key-unavailable"); }
      if (attempt) { updateAttempts.set(attempt, idempotencyKey); if (updateAttempts.size > 32) updateAttempts.delete(updateAttempts.keys().next().value!); }
      const began = now();
      let uncertainSend = false;
      const controller = new AbortController(); controllers.add(controller);
      const timeout = setTimeout(() => controller.abort(), COMMAND_RETRY_MS);
      try {
        // Token bootstrap can throw a raw transport error before any command is sent.
        try { await client.token(); }
        catch (error) {
          check(version);
          if (error instanceof AdapterOutcomeError) {
            if (error.outcome.kind === "error" && error.outcome.status === 401) unauthorized();
            throw error;
          }
          throw runtimeError("runtime.pre-admission");
        }
        check(version);
        if (controller.signal.aborted || now() - began >= COMMAND_RETRY_MS) throw runtimeError("runtime.pre-admission");
        for (let attempt = 0; attempt < 2; attempt++) {
          const started = ++sequence;
          let response: Response;
          try {
            if (now() - began >= COMMAND_RETRY_MS) break;
            const path = imageOperation ? command === "update" ? `updater/projects/${encodeURIComponent(raw)}/update` : `updater/project/${encodeURIComponent(raw)}/restore-points/${encodeURIComponent(lifecycle!.pointId!)}/restore` : `${kind === "stack" ? "projects" : "containers"}/${encodeURIComponent(raw)}/${commandSuffix}${service ? `?${new URLSearchParams(service.restartServices?.map((name) => ["services", name]) ?? [])}` : ""}`;
            response = await client.fetch(`${baseUrl}/environments/${encodeURIComponent(host)}/${path}`, {
              method: "POST", signal: controller.signal,
              headers: { Accept: "application/json", Prefer: "respond-async", "Idempotency-Key": idempotencyKey, ...(deployOptions || imageOperation || recreate || verified || acknowledgedUncertainty ? { "Content-Type": "application/json" } : {}) },
              ...(deployOptions ? { body: JSON.stringify({ ...deployOptions, ...(acknowledgedUncertainty ? { acknowledgedUncertainty } : {}) }) } : recreate ? { body: JSON.stringify({ edit: recreate.edit }) } : imageOperation ? { body: JSON.stringify({ ...lifecycle, ...(acknowledgedUncertainty ? { acknowledgedUncertainty } : {}) }) } : verified ? { body: JSON.stringify(verified) } : acknowledgedUncertainty ? { body: JSON.stringify({ acknowledgedUncertainty }) } : {}),
            });
          } catch (error) {
            check(version);
            // CSRF bootstrap errors prove this attempt never passed request protection.
            if (error instanceof AdapterOutcomeError || isRuntimeTokenReadError(error)) {
              if (error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.status === 401) { unauthorized(); throw error; }
              if (uncertainSend) break;
              throw error instanceof AdapterOutcomeError ? error : runtimeError("runtime.pre-admission");
            }
            uncertainSend = true;
            if (controller.signal.aborted) break;
            continue;
          }
          check(version);
          let body: unknown;
          try { body = await response.json(); } catch { check(version); ambiguous.add(scope); throw runtimeError("runtime.admission-unknown"); }
          check(version);
          if (!response.ok) {
            const error = runtimeResponseError(body, response.status);
 if (error.outcome.kind === "error" && error.outcome.blocker && typeof object(object(body).data).activityId === "string") { ambiguous.add(scope); throw runtimeError("runtime.admission-unknown"); }
            if ((imageOperation || command === "update" || command === "restore") && error.outcome.kind === "error" && error.outcome.code === "runtime.outcome-unknown") { ambiguous.add(scope); const runId = object(object(body).data).activityId; if (typeof runId === "string" && runId.trim()) void detail(host, runId).catch(() => undefined); }
            if ((imageOperation || command === "update" || command === "restore") && (response.status === 502 || response.status === 504) && error.outcome.kind === "error" && error.outcome.code === "agent.unavailable") { ambiguous.add(scope); throw runtimeError("runtime.admission-unknown"); }
            if (response.status === 401) { unauthorized(); throw error; }
            if (uncertainSend) { ambiguous.add(scope); throw runtimeError("runtime.admission-unknown"); }
            if (error.outcome.kind === "conflict" && error.outcome.activeRunId) void detail(host, error.outcome.activeRunId).catch(() => undefined);
            if (error.outcome.kind === "error" && error.outcome.code === "runtime.target-unavailable") throw projectEnvUnreadable(object(object(body).error).envUnreadable, response.status) ?? error;
            const parent = error.outcome.kind === "error" && error.outcome.status === 409 ? runtimeParent(error.outcome.code, object(object(body).error).parent) : undefined;
            if (parent) parentWarnings.set(error, parent);
            throw error;
          }
          const data = object(object(body).data);
          try {
            if (object(body).success !== true || (response.status === 202 ? data.code !== "run.started" : response.status !== 200 || data.code !== "run.joined") || typeof data.activityId !== "string" || !data.activityId.trim()) throw runtimeError("runtime.invalid-response");
            let run = mapRuntime(data.activity, host, data.activityId);
            if (imageOperation && (run.stackId !== target || run.kind !== (command === "restore" ? "restore" : "update"))) throw runtimeError("runtime.invalid-response");
            if (kind === "container" && (command === "update" || command === "restore") && run.containerId !== target) throw runtimeError("runtime.invalid-response");
            const retained = runs.get(run.id);
            // The admission snapshot can arrive after a newer targeted observation.
            if (retained?.hostId === host && started < (sequences.get(run.id) ?? 0)) run = retained;
            run.runtime = { ...run.runtime, currentIntent: true };
            sequences.set(run.id, Math.max(started, sequences.get(run.id) ?? 0));
            remember(run);
            ambiguous.delete(scope);
            // A final admission response ends key retention. Future work is query-only.
            void detail(host, run.id).catch(() => undefined);
            return { outcome: response.status === 202 ? "started" as const : "joined" as const, runId: run.id };
          } catch { ambiguous.add(scope); throw runtimeError("runtime.admission-unknown"); }
        }
        ambiguous.add(scope);
        throw runtimeError("runtime.admission-unknown");
      } finally { clearTimeout(timeout); controllers.delete(controller); if (!ambiguous.has(scope)) recreateKeys.delete(scope); }
    })();
    pending.set(key, task);
    void task.finally(() => { if (pending.get(key) === task) pending.delete(key); }).catch(() => undefined);
    return task.catch(async (error: unknown) => {
      check(version);
      // One confirmation per start, stop or restart; a refused re-admission is final. Bulk runs never ask.
      const parent = error instanceof AdapterOutcomeError ? parentWarnings.get(error) : undefined;
      if (parent) {
        if (!confirm || acknowledgedUncertainty || kind !== "container" || !["start", "stop", "restart"].includes(command)) throw error;
        const controller = new AbortController(); controllers.add(controller);
        let confirmed: boolean;
        try { confirmed = await confirmRuntimePeers({ kind: "parent", parent }, host, controller.signal); check(version); }
        finally { controllers.delete(controller); }
        if (!confirmed) throw new CancelledError();
        return admit(kind, target, command, lifecycle, recreate, service, verified, parent.digest, refusedSuffix, deployOptions, confirm);
      }
      if (!(error instanceof AdapterOutcomeError) || error.outcome.kind !== "error" || error.outcome.code !== "runtime.target-unavailable" || error.outcome.status !== 409 || !error.outcome.blocker) throw error;
      // Recreate and container image update/restore admissions carry no acknowledgement; they stay refused.
      if (kind === "container" && (recreate || command === "update" || command === "restore")) throw error;
      const blocker = error.outcome.blocker;
      const legacy = host !== "0" && !blocker.peerId && ["compose.identity-unreadable", "compose.selection-unsupported"].includes(blocker.reason);
      if (!blocker.confirmable && !legacy) throw error;
      const controller = new AbortController(); controllers.add(controller);
      let confirmed: boolean;
      try { confirmed = await confirmRuntimePeers({ kind: "peers", blocker }, host, controller.signal); check(version); }
      finally { controllers.delete(controller); }
      if (!confirmed || !blocker.confirmable || !blocker.uncertainty) throw new CancelledError();
      return admit(kind, target, command, lifecycle, recreate, service, verified, blocker.uncertainty.digest, refusedSuffix, deployOptions);
    });
  }
  const command = (...args: Parameters<typeof admit>) => admit(...args).then((result) => result.runId);
  async function mutate(host: string, id: string, action: "cancel" | "release", input?: RuntimeReleaseInput) {
    const version = generation;
    if (action === "release" && (input?.acknowledgeRisk !== true || !input.reason.trim() || input.reason.length > 2048)) throw runtimeError("runtime.release-invalid");
    const grants = await access(host); check(version);
    if (!(action === "cancel" ? grants.canCancel : grants.canRelease)) throw runtimeError("http.error", 403);
    const started = ++sequence;
    const data = await request(`${route(host, id)}/${action}`, { method: "POST", ...(input ? { body: JSON.stringify({ reason: input.reason.trim(), acknowledged: true }) } : {}) });
    check(version);
    const run = mapRuntime(data, host, id, undefined, grants);
    if (action === "release") {
      if (run.status !== "failed" || run.outcomeState !== "unknown") throw runtimeError("runtime.invalid-response");
      run.runtime = { ...run.runtime, released: true, releaseReason: input!.reason.trim() };
    }
    if (started >= (sequences.get(id) ?? 0)) { sequences.set(id, started); attempts.delete(id); remember(run); }
    void detail(host, id).catch(() => undefined);
    return runs.get(id) ?? run;
  }
  return {
    admitRuntimeCommand: (request: RuntimeCommandRequest, options?: { quiet?: boolean }) => admit(request.kind, request.id, request.command, request.input, undefined, undefined, undefined, "", undefined, request.deployOptions, !options?.quiet),
    installContainerUpdate: (id: string, input?: { expectedManifest?: string; autoRestore?: boolean }) => command("container", id, "update", undefined, undefined, undefined, input),
    restoreContainerImage: (id: string) => command("container", id, "restore"),
    installStackUpdates: (id: string, input?: LifecycleInput) => command("stack", id, "update", input),
    /** Progress of the attempt a stack update with this input actually sent (joined calls share it). */
    readUpdatePreparation: async (id: string, input: LifecycleInput | undefined, signal?: AbortSignal): Promise<UpdatePreparationRead | undefined> => {
      const key = updateAttempts.get(attemptScope(id, input));
      if (!key) return undefined;
      const version = generation;
      const preparation = await readUpdatePreparation(baseUrl, client, id, key, signal);
      check(version);
      return { key, preparation };
    },
    restoreRestorePoint: (id: string, point: string, input?: LifecycleInput) => command("stack", id, "restore", input ? { ...input, pointId: point } : undefined),
    restartService: (id: string, name: string) => command("stack", id, "restart", undefined, undefined, { restartServices: [name] }),
    runStackCommand: (id: string, action: StackCommand, deployOptions?: StackDeployOptions) => command("stack", id, action, undefined, undefined, undefined, undefined, "", undefined, deployOptions),
    recreateContainer: (id: string, edit: RecreateInput, key?: string) => command("container", id, "recreate", undefined, { edit, key }),
    runContainerCommand: (id: string, action: ContainerCommand) => command("container", id, action),
    getRuntimeRun: (host: string, id: string) => { explicitFollows.add(id); attempts.delete(id); return detail(host, id, true); },
    confirmRun: (host: string, id: string) => detail(host, id, false),
    skipRuntimeHealthWait: async (host: string, id: string): Promise<components["schemas"]["ActivityRuntimeHealthSkip"]> => {
      const version = generation;
      const grants = await access(host); check(version);
      if (!grants.canCancel) throw runtimeError("http.error", 403);
      const result = await request(`${route(host, id)}/skip-health-wait`, { method: "POST" }, true) as components["schemas"]["ActivityRuntimeHealthSkip"];
      check(version);
      if (result.result === "accepted") void detail(host, id).catch(() => undefined);
      return result;
    },
    cancelRuntimeRun: (host: string, id: string) => mutate(host, id, "cancel"),
    releaseRuntimeRun: (host: string, id: string, input: RuntimeReleaseInput) => mutate(host, id, "release", input),
    detail, project, mergeSummary,
    observeDetail(id: string, value: boolean) {
      const count = (detailOwners.get(id) ?? 0) + (value ? 1 : -1);
      if (count > 0) detailOwners.set(id, count); else detailOwners.delete(id);
      if (!value && ![...runs.values()].some((run) => active(run) && (run.runtime?.currentIntent || detailOwners.has(run.id) || explicitFollows.has(run.id)))) {
        if (timer) clearTimeout(timer); timer = undefined;
      }
      schedule();
    },
    retained: () => [...runs.values()],
    observe(value: boolean) { observed = value; if (!value && timer) { clearTimeout(timer); timer = undefined; } if (value) schedule(); },
    reset(retainOwners = false) {
      ++generation; for (const controller of controllers) controller.abort(); controllers.clear();
      if (timer) clearTimeout(timer); timer = undefined; rights = undefined;
      runs.clear(); pending.clear(); ambiguous.clear(); recreateKeys.clear(); updateAttempts.clear(); reads.clear(); attempts.clear(); sequences.clear(); if (!retainOwners) detailOwners.clear(); explicitFollows.clear();
    },
  };
}

const digest = (value: unknown) => value === undefined || typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
export function validStackDeployOptions(value: StackDeployOptions): boolean {
 if (!value || typeof value !== "object" || Array.isArray(value)) return false;
 if (Object.keys(value).some(key => !["pullPolicy","imageDriftAccepted","driftUnavailableAccepted"].includes(key))) return false;
 if (value.pullPolicy !== undefined && !["never","build"].includes(value.pullPolicy)) return false;
 if (!digest(value.driftUnavailableAccepted)) return false;
 const rows=value.imageDriftAccepted;
 return rows === undefined || Array.isArray(rows) && rows.length<=32 && rows.every(row => !!row && typeof row === "object" && !Array.isArray(row) && Object.keys(row).every(key => ["service","runningImageRefs","runningImageRefsDigest"].includes(key)) && typeof row.service === "string" && row.service.length>=1 && row.service.length<=128 && Array.isArray(row.runningImageRefs) && row.runningImageRefs.length>=1 && row.runningImageRefs.length<=4 && row.runningImageRefs.every(ref => typeof ref === "string" && !!ref) && digest(row.runningImageRefsDigest));
}
