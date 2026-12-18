// Source: docklet-next/issues/871
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 reader of a pending stack update's per-service check states.

import type { components } from "@/api/generated/schema";
import type { CsrfClient } from "./csrf-client";
import { discardResponse } from "./identity-reads";
import { splitInventoryId } from "./inventory-mapping";
import { object, runtimeError } from "./runtime-mapping";

type WireRow = NonNullable<components["schemas"]["UpdaterUpdatePreparation"]["services"]>[number];
export type PreparationState = WireRow["state"];
export interface PreparationRow { name: string; state: PreparationState }
/** The parsed answer; `services` is always a list. */
export interface UpdatePreparation { available: boolean; services: PreparationRow[] }
/** The progress read of one start attempt; `key` is the attempt's idempotency key. */
export interface UpdatePreparationRead { key: string; preparation: UpdatePreparation }

const STATES: readonly PreparationState[] = ["waiting", "checking", "update", "current", "failed"];
const MAX_SERVICES = 200;

/** Accepts only the bounded wire shape; anything else is a failed read. */
export function parseUpdatePreparation(value: unknown): UpdatePreparation {
  const data = object(value);
  const services = data.services;
  if (typeof data.available !== "boolean" || !Array.isArray(services) || services.length > MAX_SERVICES || (!data.available && services.length > 0)) throw runtimeError("runtime.invalid-response");
  return {
    available: data.available,
    services: services.map((row: unknown) => {
      const { name, state } = object(row);
      if (typeof name !== "string" || !name || name.length > 128 || !STATES.includes(state as PreparationState)) throw runtimeError("runtime.invalid-response");
      return { name, state: state as PreparationState };
    }),
  };
}

/** One GET of the hub's preparation record for a start attempt. */
export async function readUpdatePreparation(baseUrl: string, client: CsrfClient, stackId: string, key: string, signal?: AbortSignal): Promise<UpdatePreparation> {
  const [host, raw] = splitInventoryId(stackId);
  const response = await client.fetch(`${baseUrl}/environments/${encodeURIComponent(host)}/updater/projects/${encodeURIComponent(raw)}/update-preparation/${encodeURIComponent(key)}`, { signal, cache: "no-store", headers: { Accept: "application/json" } });
  if (!response.ok) { discardResponse(response); throw runtimeError("http.error", response.status); }
  const body = object(await response.json());
  if (body.success !== true) throw runtimeError("runtime.invalid-response");
  return parseUpdatePreparation(body.data);
}
