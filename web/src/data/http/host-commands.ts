// Source: docklet-next/docs/design/host-onboarding.md
// Revision: 81439fab6a8ec5232161dc933fbd41bec41885fa
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Original live host credential lifecycle and discovery mapping. M14 host maintenance and availability; accept hub-validated operator image overrides. M64 typed removal refusal and run release.

import { discardResponse } from "./identity-reads";
import { runtimeResponseError } from "./runtime-mapping";
import { CancelledError } from "@tanstack/react-query";
import type { CapabilityDescriptor, ResourceRef } from "../capability";
import type { components } from "@/api/generated/schema";
import type { HubDiscovery } from "@/domain/hub-discovery";
import type { HostsApi, HubApi } from "@/data/api";
import { AdapterOutcomeError } from "@/data/capability";
import type { CsrfClient } from "./csrf-client";
import { mapHost } from "./hosts";

type Environment = components["schemas"]["EnvironmentEnvironment"];
type Discovery = components["schemas"]["EnvironmentHubDiscovery"];
// The hub validates reference syntax and pins its own default. Keep overrides
// inert in generated Compose/shell text without imposing a release-version tag.
const IMAGE_REFERENCE = /^(?:\[[0-9A-Fa-f:.]+\](?::\d{1,5})?\/)?[A-Za-z0-9][A-Za-z0-9._/:-]*(?:@sha256:[a-f0-9]{64})?$/;

export function createHostCommands(baseUrl: string, client: CsrfClient, requireCapability: (operation: string) => Promise<void>, changed: () => void, capability?: (operation: string, ref: ResourceRef) => Promise<CapabilityDescriptor>, generation: () => number = () => 0): Pick<HostsApi, "registerHost" | "issueAgentToken" | "removeHost" | "updateHost"> & HubApi {
  async function request<T>(path: string, method = "GET", body?: object, problem?: (payload: unknown, status: number) => Error | undefined): Promise<T> {
    const owner = generation();
    const response = await client.fetch(`${baseUrl}${path}`, {
      method, credentials: "same-origin", cache: "no-store",
      headers: { Accept: "application/json", ...(body ? { "Content-Type": "application/json" } : {}) },
      ...(body ? { body: JSON.stringify(body) } : {}),
    });
    if (owner !== generation()) throw new CancelledError();
    if (!response.ok && !/\bjson\b/i.test(response.headers.get("Content-Type") ?? "")) {
      discardResponse(response);
      throw runtimeResponseError(undefined, response.status);
    }
    const payload = await response.json();
    if (owner !== generation()) throw new CancelledError();
    if (!response.ok) throw problem?.(payload, response.status) ?? runtimeResponseError(payload, response.status);
    if (payload.success !== true || !payload.data) throw new Error("hosts.invalid-response");
    return payload.data;
  }
  async function access(operation: string) {
    const owner = generation();
    await requireCapability(operation);
    if (owner !== generation()) throw new CancelledError();
  }
  function token(value: unknown): string {
    if (typeof value !== "string" || !value) throw new Error("hosts.missing-token");
    return value;
  }
  return {
    async updateHost(hostId, input) {
      const owner = generation();
      const ref: ResourceRef = { kind: "host", id: hostId };
      const cap = await capability?.("updateHost", ref);
      if (owner !== generation()) throw new CancelledError();
      if (!cap?.available) throw new AdapterOutcomeError({ kind: "not-available", operationId: "updateHost", resourceRef: ref, reasonCode: cap?.disabledReasonCode ?? "capability.unavailable" });
      const row = await request<Environment>(`/environments/${encodeURIComponent(hostId)}`, "PUT", { name: input.name.trim(), color: input.color?.toLowerCase() ?? null });
      changed();
      return mapHost(row);
    },
    async registerHost(input) {
      const owner = generation();
      await access("registerHost");
      const isEdge = input.connection === "edge";
      const apiUrl = isEdge ? "edge://pending" : new URL(input.address.includes("://") ? input.address : `http://${input.address}`).toString().replace(/\/$/, "");
      const row = await request<Environment & Pick<components["schemas"]["EnvironmentWithApiKey"], "tailnetAuthKey" | "tailnetManagerUrl">>("/environments", "POST", { name: input.name, apiUrl, isEdge, useApiKey: true, ...(isEdge && input.route ? { route: input.route, ...(input.route === "tailnet" && input.tailnetAuthKey ? { tailnetAuthKey: input.tailnetAuthKey } : {}) } : {}) });
      let host = mapHost(row);
      // The create contract has no colour; a failed follow-up edit leaves the palette default.
      // Identity loss is never absorbed: the token must not cross an identity change.
      if (input.color) host = await request<Environment>(`/environments/${encodeURIComponent(row.id)}`, "PUT", { name: row.name, color: input.color.toLowerCase() })
        .then(mapHost, (error: unknown) => { if (error instanceof CancelledError || owner !== generation()) throw error; return host; });
      if (owner !== generation()) throw new CancelledError();
      const result = { host, token: token(row.apiKey), ...(input.route === "tailnet" ? { tailnetAuthKey: row.tailnetAuthKey, tailnetManagerUrl: row.tailnetManagerUrl } : {}) };
      changed();
      return result;
    },
    async issueAgentToken(hostId) {
      await access("issueAgentToken");
      if (hostId === "0" || !hostId) throw new Error("hosts.invalid-host");
      const row = await request<Environment>(`/environments/${encodeURIComponent(hostId)}`, "PUT", { regenerateApiKey: true });
      const issued = token(row.apiKey);
      changed();
      return issued;
    },
    async removeHost(hostId, releaseRuns) {
      await access("removeHost");
      if (hostId === "0" || !hostId) throw new Error("hosts.invalid-host");
      await request(`/environments/${encodeURIComponent(hostId)}`, "DELETE", releaseRuns?.length ? { releaseRuns: { runIds: [...releaseRuns], acknowledged: true } } : undefined, removalBlocked);
      changed();
    },
    async discoverHub() {
      await access("discoverHub");
      const discovery = await request<Discovery>("/hub/discovery");
      if (!Number.isFinite(Date.parse(discovery.detectedAt)) || (typeof discovery.agentImage !== "string" || discovery.agentImage.length > 512 || !IMAGE_REFERENCE.test(discovery.agentImage)) || !Array.isArray(discovery.candidates)) throw new Error("hosts.invalid-discovery");
      for (const candidate of discovery.candidates) {
        const url = new URL(candidate.url);
        if (!["http:", "https:"].includes(url.protocol) || url.username || url.password || url.search || url.hash || !["", "/"].includes(url.pathname) || !["unknown", "same-host"].includes(candidate.reach) || !["configured", "interface", "published", "request"].includes(candidate.source) || (candidate.kind !== undefined && !["ip", "domain"].includes(candidate.kind))) throw new Error("hosts.invalid-candidate");
      }
      const detection = discovery.containerDetection === "container" || discovery.containerDetection === "unknown" ? discovery.containerDetection : undefined;
      return { detectedAt: discovery.detectedAt, agentImage: discovery.agentImage, candidates: discovery.candidates, containerDetection: detection, container: hubContainerInternal(discovery.container), interfaces: [], hostAddresses: [], simulated: false };
    },
  };
}

type RemovalBlocked = components["schemas"]["EnvironmentEnvironmentRemovalBlocked"];
export type HostRemovalRun = NonNullable<RemovalBlocked["runs"]>[number];
const REMOVAL_STATES: readonly string[] = ["outcome-unknown", "running", "dispatching"] satisfies HostRemovalRun["state"][];

/** The hub refused a host removal over unsettled runs; `releasable` runs can be released with the removal. */
export class HostRemovalBlockedError extends Error {
  readonly code: RemovalBlocked["code"];
  readonly runs: readonly HostRemovalRun[];
  constructor(code: RemovalBlocked["code"], runs: readonly HostRemovalRun[]) {
    super(code);
    this.name = "HostRemovalBlockedError";
    this.code = code;
    this.runs = runs;
  }
  /** Confirmable only when every listed run is releasable (environment.runs-unsettled). */
  get releasable(): boolean { return this.code === "environment.runs-unsettled"; }
}

/** Only a complete, well-formed removal refusal becomes a typed error; anything else stays a coded outcome. */
function removalBlocked(payload: unknown, status: number): HostRemovalBlockedError | undefined {
  const value = (payload ?? {}) as Partial<RemovalBlocked>;
  if (status !== 409 || (value.code !== "environment.runs-unsettled" && value.code !== "run.busy") || !Array.isArray(value.runs) || value.runs.length > 256) return undefined;
  const runs = value.runs.filter((run) => run && typeof run.runId === "string" && typeof run.type === "string" && typeof run.target === "string" && REMOVAL_STATES.includes(run.state) && typeof run.releasable === "boolean");
  if (runs.length !== value.runs.length || (value.code === "environment.runs-unsettled") !== runs.every((run) => run.releasable)) return undefined;
  return new HostRemovalBlockedError(value.code, runs.map(({ runId, type, target, state, releasable }) => ({ runId, type, target, state, releasable })));
}

const NETWORK_MODES = ["host", "macvlan", "ipvlan"] as const;

/** The hub's own container for the setup container line; networks are summarised to one mode. */
function hubContainerInternal(container: Discovery["container"]): HubDiscovery["container"] {
  if (!container || typeof container.name !== "string" || !Number.isInteger(container.listenPort)) return undefined;
  const drivers = (container.networks ?? []).map((network) => network.driver);
  const networkMode = NETWORK_MODES.find((mode) => drivers.includes(mode)) ?? ([...new Set(drivers)].join(", ") || "bridge");
  const publishedPorts = (container.publishedPorts ?? []).filter((p) => Number.isInteger(p.hostPort))
    .map((p) => ({ hostPort: p.hostPort, containerPort: container.listenPort, ...(p.hostIp ? { hostIp: p.hostIp } : {}) }));
  return { name: container.name, networkMode, listenPort: container.listenPort, publishedPorts };
}
