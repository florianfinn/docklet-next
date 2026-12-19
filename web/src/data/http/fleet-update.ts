// Source: docklet-next/issues/682
// Revision: 99c1b0b8c4dfe56182c72749e092b08202436fa5
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original combined update web control and progress. #799: a lost start reply is recovered only by its request id; #797: admission preview.

import { CancelledError } from "@tanstack/react-query";
import { sameProductVersion } from "@/domain/self-update";
import { validFleetPreview, validFleetResponse, validFleetStatus, type FleetPreview, type FleetResponse, type FleetStatus } from "@/domain/fleet-update";
import { FLEET_CODE_KEYS } from "../wire-catalogue-self-update";
import { wireKey } from "../wire-catalogue";
import { AdapterOutcomeError, unavailable } from "../capability";
import type { CsrfClient } from "./csrf-client";
import type { HubUpdateSession } from "./hub-update-session";
import { object, runtimeError } from "./runtime-mapping";

interface Options {
  baseUrl: string; client: CsrfClient; generation: () => number;
  capability: (operation: string, ref: { kind: "hub"; id: string }) => Promise<{ available: boolean; disabledReasonCode?: string }>;
  hubSession: HubUpdateSession;
}
const REQUEST_TIMEOUT = 15_000, RECOVERY_DELAY = 3000, RECOVERY_WINDOW = 60_000;
const newRequestId = () => globalThis.crypto?.randomUUID?.() ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

export function createFleetUpdates({ baseUrl, client, generation, capability, hubSession }: Options) {
  let pending: Promise<FleetResponse> | undefined, pendingOwner: number | undefined;
  const fence = (owner: number) => { if (owner !== generation()) throw new CancelledError(); };
  async function request(path = "", payload?: { targetVersion: string; requestId: string }, timeoutMs = REQUEST_TIMEOUT): Promise<unknown> {
    const owner = generation(), controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const timeout = new Promise<never>((_, reject) => { timer = setTimeout(() => { controller.abort(); reject(new TypeError("timeout")); }, timeoutMs); });
    try {
      return await Promise.race([(async () => {
        const response = await client.fetch(`${baseUrl}/system/upgrade/all${path}`, { method: payload === undefined ? "GET" : "POST", cache: "no-store", credentials: "same-origin", signal: controller.signal,
          headers: { Accept: "application/json", ...(payload === undefined ? {} : { "Content-Type": "application/json" }) },
          ...(payload === undefined ? {} : { body: JSON.stringify(payload) }) });
        fence(owner);
        // A gateway reply is ambiguous; only a hub problem with a known code is a refusal.
        if ([502, 503, 504].includes(response.status)) {
          const problem = object(await response.json().catch(() => undefined)); fence(owner);
          // Huma problems carry the stable code in `detail`.
          const code = [problem.code, problem.detail].map(String).find(value => wireKey(FLEET_CODE_KEYS, value));
          throw runtimeError(code ?? "http.error", response.status);
        }
        const body: unknown = await response.json(); fence(owner);
        if (!response.ok) { const problem = object(body), code = wireKey(FLEET_CODE_KEYS, String(problem.code)) ? problem.code : wireKey(FLEET_CODE_KEYS, String(problem.detail)) ? problem.detail : "http.error"; throw runtimeError(String(code), response.status); }
        return body;
      })(), timeout]);
    } finally { clearTimeout(timer); fence(owner); }
  }
  async function readFleetStatus(timeoutMs?: number): Promise<FleetStatus> {
    const row = await request("", undefined, timeoutMs) as FleetStatus;
    if (!validFleetStatus(row)) throw runtimeError("http.invalid-response");
    return row;
  }
  const getFleetUpdate = () => readFleetStatus();
  hubSession.readFleetHub(async () => (await getFleetUpdate()).hub);
  /** Reads the plan this request stored, retrying for a bounded time; another tab's plan is never adopted. */
  async function recover(requestId: string, targetVersion: string, owner: number): Promise<FleetStatus | undefined> {
    const deadline = performance.now() + RECOVERY_WINDOW;
    for (let remaining = RECOVERY_WINDOW; remaining > 0; remaining = deadline - performance.now()) {
      fence(owner);
      const status = await readFleetStatus(Math.min(remaining, REQUEST_TIMEOUT)).catch(error => { if (error instanceof CancelledError) throw error; return undefined; });
      fence(owner);
      remaining = deadline - performance.now();
      if (remaining <= 0) break;
      // Only a complete plan for the confirmed target ends recovery; anything else is read again.
      if (status?.requestId === requestId && status.fleetId && status.runId && status.phase && sameProductVersion(status.targetVersion, targetVersion)) return status;
      await new Promise(resolve => setTimeout(resolve, Math.min(RECOVERY_DELAY, remaining)));
    }
    fence(owner);
    return undefined;
  }
  return {
    getFleetUpdate,
    async getFleetPreview(): Promise<FleetPreview> {
      const row = await request("/preview") as FleetPreview;
      if (!validFleetPreview(row)) throw runtimeError("http.invalid-response");
      return row;
    },
    updateEverything(targetVersion: string): Promise<FleetResponse> {
      if (pending && pendingOwner === generation()) return pending;
      const owner = generation();
      const task = (async () => {
        const cap = await capability("selfUpdate", { kind: "hub", id: "0" }); fence(owner);
        if (!cap.available) throw unavailable("selfUpdate", { kind: "hub", id: "0" }, cap.disabledReasonCode);
        if (!targetVersion.trim()) throw runtimeError("update.invalid-target");
        const requestId = newRequestId();
        let row: FleetResponse;
        try { row = await request("", { targetVersion, requestId }) as FleetResponse; }
        catch (error) {
          fence(owner);
          const ambiguous = error instanceof TypeError || error instanceof DOMException && error.name === "AbortError" || error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.code === "http.error" && [502, 503, 504].includes(error.outcome.status ?? 0);
          if (!ambiguous) throw error;
          const status = await recover(requestId, targetVersion, owner);
          if (!status) throw error;
          row = { fleetId: status.fleetId!, runId: status.runId!, hubPhase: status.phase === "hub" && status.hub?.state !== "skipped" ? "update" : "current", hubOpId: status.hub?.opId };
        }
        fence(owner);
        if (!validFleetResponse(row)) throw runtimeError("http.invalid-response");
        if (row.hubPhase === "update") await hubSession.start(targetVersion, async () => ({ accepted: true, opId: row.hubOpId!, phase: "reserved" }), { combined: true });
        fence(owner);
        return row;
      })();
      pending = task; pendingOwner = owner;
      void task.finally(() => { if (pending === task) pending = undefined; }).catch(() => {});
      return task;
    },
  };
}
