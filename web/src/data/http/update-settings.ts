// Source: docklet-next/issues/341
// Revision: 89f69980c01d08714ce96c49365fb19065e3d6ba
// Retrieved: 2026-11-05
// License: Apache-2.0
// Deviations: Original v14 update settings and previous-image reads. M24 S6: observed recovery and update UI follow-ups.

import { CancelledError } from "@tanstack/react-query";
import type { UpdatesApi } from "@/domain/stack-updates";
import { AdapterOutcomeError, unavailable, type CapabilityDescriptor, type ResourceRef } from "../capability";
import type { CsrfClient } from "./csrf-client";
import { splitInventoryId } from "./inventory-mapping";
import { runtimeResponseError } from "./runtime-mapping";
import { record, id, date, choice, bool, optionalDate, list, reason } from "./update-validation";

/** `updateCheckJob` lets a caller share one hub jobs read between the settings projection and its own rows. */
export function createUpdateSettings(o: { baseUrl: string; client: CsrfClient; generation: () => number; accepted?: (host: string) => void; capability: (op: string, ref: ResourceRef) => Promise<CapabilityDescriptor>; updateCheckJob?: () => Promise<{ enabled: boolean; schedule: string; nextRun?: string }> }): Required<Pick<UpdatesApi, "checkHostUpdates" | "getUpdateSettings" | "checkAllUpdates" | "getContainerPreviousImage" | "getUpdateCheckJob" | "getUpdateJobTargets">> {
  async function request(path: string, method = "GET", operation?: string, ref: ResourceRef = { kind: "hub", id: "0" }) {
    const version = o.generation(), current = () => { if (version !== o.generation()) throw new CancelledError(); };
    if (operation) { const cap = await o.capability(operation, ref); current(); if (!cap.available) throw unavailable(operation, ref, cap.disabledReasonCode); }
    let response: Response;
    try { response = await o.client.fetch(`${o.baseUrl}${path}`, { method, headers: { Accept: "application/json" } }); } catch { current(); throw new AdapterOutcomeError({ kind: "error", code: method === "GET" ? "http.error" : "runtime.admission-unknown" }); }
    current();
    let raw: unknown;
    try { raw = await response.json(); } catch { current(); throw new AdapterOutcomeError({ kind: "error", code: method === "GET" ? "http.error" : "runtime.admission-unknown" }); }
    current();
    if (!response.ok) throw runtimeResponseError(raw, response.status);
    return raw;
  }
  async function checkJob(host: string) {
    const jobs = record(await request(`/environments/${encodeURIComponent(host)}/jobs`));
    const job = list(jobs.jobs).map(record).find((j) => j.id === "update-check");
    if (!job) throw new AdapterOutcomeError({ kind: "error", code: "http.error" });
    return { enabled: bool(job.enabled), schedule: id(job.schedule), nextRun: optionalDate(job.nextRun ?? undefined) };
  }
  return {
    getUpdateCheckJob: checkJob,
    async getUpdateJobTargets(host, jobId, runId) {
      const run = record(await request(`/environments/${encodeURIComponent(host)}/jobs/${encodeURIComponent(jobId)}/runs/${encodeURIComponent(runId)}`));
      if (id(run.id) !== runId || id(run.jobId) !== jobId || id(run.environmentId) !== host) throw new AdapterOutcomeError({ kind: "error", code: "http.error" });
      const outcome = record(run.outcome);
      const planned = outcome.plannedIds !== undefined || outcome.plannedKnown === true ? new Set(list(outcome.plannedIds ?? null).map(id)) : undefined;
      return list(outcome.targets ?? null).map((raw) => {
        const t = record(raw);
        return {
          id: id(t.id),
          inCurrentPlan: planned?.has(id(t.id)),
          name: t.name === undefined ? undefined : id(t.name),
          updateAvailable: t.updateAvailable === undefined ? undefined : bool(t.updateAvailable),
          status: choice(t.status, ["queued", "waiting", "running", "retrying", "succeeded", "partial", "skipped", "failed", "needs_attention", "canceled"]),
          code: reason(t.code),
          activityId: t.activityId === undefined ? undefined : id(t.activityId),
          environmentId: t.environmentId === undefined ? undefined : id(t.environmentId),
          targetKind: t.targetKind === undefined ? undefined : choice(t.targetKind, ["stack", "container"]),
          targetId: t.targetId === undefined ? undefined : id(t.targetId),
        };
      });
    },
    async getUpdateSettings() {
      const raw = await request("/environments/0/settings", "GET", "saveSettings");
      if (!Array.isArray(raw)) throw new AdapterOutcomeError({ kind: "error", code: "http.error" });
      const values = Object.fromEntries(raw.map((v) => { const r = record(v); return [id(r.key), typeof r.value === "string" ? r.value : id(r.value)]; }));
      const timeZone = id(values.effectiveTimeZone); new Intl.DateTimeFormat("en", { timeZone });
      const interval = choice(values.updateCheckInterval, ["6h", "12h", "24h"]), notify = choice(values.updateNotify, ["true", "false"]) === "true";
      // Match the hub's empty-value default and signed decimal parser. NaN keeps
      // a bad saved value distinct from the 90-day policy fallback.
      const savedAge = values.updateMinimumAgeDays || "0";
      const parsedAge = /^[+-]?[0-9]+$/.test(savedAge) ? Number(savedAge) : NaN;
      const minimumAgeDays = parsedAge >= 0 && parsedAge <= 90 ? Math.max(0, parsedAge) : NaN;
      let nextRun: string | undefined, projectionUnavailable = false;
      try {
        nextRun = (await (o.updateCheckJob ?? (() => checkJob("0")))()).nextRun;
      } catch (error) { if (error instanceof CancelledError) throw error; projectionUnavailable = true; }
      return { interval, notify, minimumAgeDays, timeZone, nextRun, projectionUnavailable };
    },
    async checkHostUpdates(host) {
      const target = host ?? "0", job = host === undefined ? "update-check" : "update-check-host";
      id(target);
      const path = `/environments/${encodeURIComponent(target)}/jobs/${job}`;
      const envelope = record(await request(host === undefined ? "/updater/check-all" : `${path}/run`, "POST", "checkAllUpdates"));
      if (envelope.success !== true) throw new AdapterOutcomeError({ kind: "error", code: "runtime.admission-unknown" });
      const runId = id(envelope.runId);
      // The action store follows activity IDs; scheduler IDs remain in jobRef.
      const run = record(await request(`${path}/runs/${encodeURIComponent(runId)}`));
      if (id(run.id) !== runId || run.jobId !== job || run.environmentId !== target) throw new AdapterOutcomeError({ kind: "error", code: "runtime.admission-unknown" });
      const activityId = id(run.activityId);
      o.accepted?.(target);
      return activityId;
    },
    async checkAllUpdates() {
      const envelope = record(await request("/updater/check-all", "POST", "checkAllUpdates"));
      if (envelope.success !== true) throw new AdapterOutcomeError({ kind: "error", code: "runtime.admission-unknown" });
      return id(envelope.runId);
    },
    async getContainerPreviousImage(containerId) {
      const [host, raw] = splitInventoryId(containerId);
      const envelope = record(await request(`/environments/${encodeURIComponent(host)}/containers/${encodeURIComponent(raw)}`, "GET", "recreateContainer", { kind: "container", id: containerId }));
      if (envelope.success !== true) throw new AdapterOutcomeError({ kind: "error", code: "http.error" });
      const details = record(envelope.data);
      if (details.id !== raw) throw new AdapterOutcomeError({ kind: "error", code: "update.target-changed" });
      if (details.previousImage === undefined) return undefined;
      const image = record(details.previousImage);
      return { imageId: id(image.imageId), reference: id(image.imageRef), createdAt: date(image.createdAt) };
    },
  };
}
