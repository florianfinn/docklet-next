// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 revision-checked env-write label transport.

import { CancelledError } from "@tanstack/react-query";
import { AdapterOutcomeError, unavailable, type CapabilityDescriptor, type ResourceRef } from "../capability";
import type { CsrfClient } from "./csrf-client";
import { splitInventoryId } from "./inventory-mapping";
import { runtimeResponseError } from "./runtime-mapping";

interface Options { baseUrl: string; client: CsrfClient; capability: (operation: string, ref: ResourceRef) => Promise<CapabilityDescriptor>; generation: () => number; changed: () => void }

/** 204 resolves; 409 compose.revision-conflict and 422 compose.label-edit-unsupported reject with their codes. */
export function createEnvWrite({ baseUrl, client, capability, generation, changed }: Options) {
  return {
    async setEnvWrite(stackId: string, services: readonly string[], enabled: boolean, expectedRevision: string): Promise<void> {
      const owner = generation(), current = () => { if (owner !== generation()) throw new CancelledError(); };
      const ref: ResourceRef = { kind: "stack", id: stackId };
      const cap = await capability("setEnvWrite", ref);
      current();
      if (!cap.available) throw unavailable("setEnvWrite", cap.resourceRef, cap.disabledReasonCode);
      const [host, raw] = splitInventoryId(stackId);
      let response: Response;
      try {
        response = await client.fetch(`${baseUrl}/environments/${encodeURIComponent(host)}/projects/${encodeURIComponent(raw)}/env-write`, {
          method: "PUT", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" },
          body: JSON.stringify({ services, enabled, expectedRevision }),
        });
      } catch (error) {
        current();
        if (error instanceof AdapterOutcomeError) throw error;
        // The write may have happened; only a fresh read tells.
        throw new AdapterOutcomeError({ kind: "error", code: "stack.save-unknown" });
      } finally { changed(); }
      current();
      if (response.status === 204) return;
      let body: unknown;
      try { body = await response.json(); } catch { body = undefined; }
      current();
      throw runtimeResponseError(body, response.status);
    },
  };
}
