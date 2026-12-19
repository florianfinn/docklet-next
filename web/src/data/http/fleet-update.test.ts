// Source: docklet-next/issues/682
// Revision: 99c1b0b8c4dfe56182c72749e092b08202436fa5
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original combined update web control and progress; #799 correlated recovery and #797 preview.

import { afterEach, expect, it, vi } from "vitest";
import { CancelledError } from "@tanstack/react-query";
import { createFleetUpdates } from "./fleet-update";
import { createHubUpdateSession } from "./hub-update-session";
import type { FleetStatus } from "@/domain/fleet-update";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const response = { fleetId: "fleet", runId: "parent", hubPhase: "update", hubOpId: "hub-operation" };
const active: FleetStatus = { active: true, fleetId: "fleet", runId: "parent", phase: "hub", targetVersion: "1.0.1", hub: { environmentId: "0", opId: "hub-operation", state: "reserved" }, agents: [] };
afterEach(() => vi.useRealTimers());
function fixture() {
  let generation = 0;
  const fetcher = vi.fn<typeof fetch>(async (_url, init) => init?.method === "POST" ? json(response, 202) : json(active));
  const session = createHubUpdateSession({ baseUrl: "/api", client: { fetch: fetcher, token: async () => "example" }, publicFetch: fetcher, readRun: vi.fn() });
  const start = vi.spyOn(session, "start").mockResolvedValue("");
  const api = createFleetUpdates({ baseUrl: "/api", client: { fetch: fetcher, token: async () => "example" }, generation: () => generation, capability: async () => ({ available: true }), hubSession: session });
  return { api, fetcher, start, identity: () => { ++generation; session.clear(); } };
}
it("starts the combined hub session with the admitted operation, no parent run as hub child", async () => {
  const f = fixture(); await f.api.updateEverything("1.0.1");
  expect(f.start).toHaveBeenCalledWith("1.0.1", expect.any(Function), { combined: true });
  expect(await f.start.mock.calls[0]![1]()).toEqual({ accepted: true, opId: "hub-operation", phase: "reserved" });
  const body = JSON.parse(String(f.fetcher.mock.calls[0]![1]?.body));
  expect([body.targetVersion, /^[A-Za-z0-9-]{1,64}$/.test(body.requestId)]).toEqual(["1.0.1", true]);
});
it("keeps a current hub out of the full-screen session", async () => {
  const f = fixture(); f.fetcher.mockResolvedValue(json({ ...response, hubPhase: "current", hubOpId: undefined }, 202));
  await f.api.updateEverything("1.0.1"); expect(f.start).not.toHaveBeenCalled();
});
/** The POST stores its request id before the reply is lost; reads fail `failedReads` times, then report `stored`. */
function lost(f: ReturnType<typeof fixture>, failure: number | string, failedReads: number, stored: (requestId: string) => FleetStatus) {
  let requestId = "", reads = 0;
  f.fetcher.mockImplementation(async (_url, init) => {
    if (init?.method !== "POST") { if (++reads <= failedReads) throw new TypeError("hub restarting"); return json(stored(requestId)); }
    requestId = JSON.parse(String(init.body)).requestId;
    if (failure === "network") throw new TypeError("offline");
    if (failure === "timeout") return new Promise(resolve => setTimeout(() => resolve(json(response, 202)), 30_000));
    return new Response("gateway", { status: failure as number });
  });
}
const posts = (f: ReturnType<typeof fixture>) => f.fetcher.mock.calls.filter(([, init]) => init?.method === "POST").length;
it.each([502, 503, 504, "network", "timeout"])("follows its own plan after a lost %s reply and failing first reads, with exactly one POST", async failure => {
  vi.useFakeTimers(); const f = fixture(); lost(f, failure, 3, requestId => ({ ...active, requestId }));
  const task = f.api.updateEverything("1.0.1");
  const duplicate = f.api.updateEverything("1.0.1"); expect(duplicate === task).toBe(true);
  await vi.advanceTimersByTimeAsync(60_000);
  await expect(task).resolves.toEqual({ fleetId: "fleet", runId: "parent", hubPhase: "update", hubOpId: "hub-operation" });
  expect([posts(f), f.fetcher.mock.calls.length]).toEqual([1, 5]);
  expect(f.start).toHaveBeenCalledTimes(1);
});
it("follows its own settled plan first read after 30 seconds, with one POST", async () => {
  vi.useFakeTimers(); const f = fixture();
  lost(f, 503, 11, requestId => ({ ...active, requestId, active: false, phase: "settled", outcome: "success", hub: { ...active.hub!, state: "settled", outcome: "healthy" } }));
  const task = f.api.updateEverything("1.0.1").then(row => ({ row }), error => ({ error }));
  await vi.advanceTimersByTimeAsync(33_000);
  expect(await task).toMatchObject({ row: { fleetId: "fleet", hubPhase: "current" } });
  expect(posts(f)).toBe(1);
  expect(f.start).not.toHaveBeenCalled();
});
it.each([["another tab's plan with the same target", { ...active, requestId: "other-tab" }], ["a plan without a request id", active]] as const)("does not adopt %s after a lost reply", async (_, status) => {
  vi.useFakeTimers(); const f = fixture(); lost(f, 503, 0, () => status);
  const task = f.api.updateEverything("1.0.1"); const settled = expect(task).rejects.toMatchObject({ outcome: { status: 503 } });
  await vi.advanceTimersByTimeAsync(60_000); await settled;
  expect([posts(f), f.fetcher.mock.calls.length]).toEqual([1, 21]); expect(f.start).not.toHaveBeenCalled();
});
it("an incomplete or other-target plan with its request id does not end recovery; the next complete read does", async () => {
  vi.useFakeTimers(); const f = fixture(); let reads = 0;
  lost(f, 503, 0, requestId => ++reads === 1 ? { active: false, agents: [], requestId } as FleetStatus : reads === 2 ? { ...active, requestId, targetVersion: "1.0.2" } : { ...active, requestId });
  const task = f.api.updateEverything("1.0.1"); await vi.advanceTimersByTimeAsync(10_000);
  await expect(task).resolves.toMatchObject({ fleetId: "fleet", hubPhase: "update" }); expect(reads).toBe(3);
});
it("keeps the original error when its request id only ever reports an incomplete plan", async () => {
  vi.useFakeTimers(); const f = fixture(); lost(f, 503, 0, requestId => ({ active: false, agents: [], requestId }) as FleetStatus);
  const task = f.api.updateEverything("1.0.1"); const settled = expect(task).rejects.toMatchObject({ outcome: { code: "http.error", status: 503 } });
  await vi.advanceTimersByTimeAsync(60_000); await settled;
});
it("ends recovery at 60 seconds with the original error even when reads hang", async () => {
  vi.useFakeTimers(); const f = fixture();
  const failure = new TypeError("lost reply");
  const started: number[] = [];
  f.fetcher.mockImplementation((_url, init) => {
    if (init?.method === "POST") return Promise.reject(failure);
    started.push(performance.now());
    return new Promise<Response>(() => {});
  });
  const completed = vi.fn();
  const task = f.api.updateEverything("1.0.1").catch(completed);
  await vi.advanceTimersByTimeAsync(59_999);
  expect(completed).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1);
  expect(completed).toHaveBeenCalledExactlyOnceWith(failure);
  expect(f.fetcher.mock.calls.at(-1)?.[1]?.signal?.aborted).toBe(true);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(started).toEqual([0, 18_000, 36_000, 54_000]);
  expect(posts(f)).toBe(1);
  await task;
});
it("fences an in-flight recovery read after identity replacement", async () => {
  const f = fixture();
  let answer!: (value: Response) => void;
  let requestId = "";
  f.fetcher.mockImplementation((_url, init) => {
    if (init?.method === "POST") { requestId = JSON.parse(String(init.body)).requestId; return Promise.reject(new TypeError("lost reply")); }
    return new Promise(resolve => { answer = resolve; });
  });
  const task = f.api.updateEverything("1.0.1");
  await vi.waitFor(() => expect(answer).toBeTypeOf("function"));
  f.identity();
  answer(json({ ...active, requestId }));
  await expect(task).rejects.toBeInstanceOf(CancelledError);
  expect(f.fetcher).toHaveBeenCalledTimes(2);
  expect(f.start).not.toHaveBeenCalled();
});
it("reads the admission preview and rejects a malformed one", async () => {
  const f = fixture(); f.fetcher.mockResolvedValueOnce(json({ targetVersion: "1.0.1", below: ["alpha"] }));
  expect(await f.api.getFleetPreview()).toEqual({ targetVersion: "1.0.1", below: ["alpha"] });
  expect(String(f.fetcher.mock.calls[0]![0])).toBe("/api/system/upgrade/all/preview");
  f.fetcher.mockResolvedValueOnce(json({ below: [7] }));
  await expect(f.api.getFleetPreview()).rejects.toMatchObject({ outcome: { code: "http.invalid-response" } });
});
it.each(["code", "detail"])("retains refusal %s and does not reconcile or repeat it", async field => {
  const f = fixture(); f.fetcher.mockResolvedValue(json({ [field]: "update.all-busy" }, 409));
  await expect(f.api.updateEverything("1.0.1")).rejects.toMatchObject({ outcome: { code: "update.all-busy", status: 409 } });
  expect(f.fetcher).toHaveBeenCalledTimes(1);
});
it.each([
  { ...active, agents: [{}] }, { ...active, agents: [{ environmentId: "example", opId: "op", state: "future" }] },
  { ...active, hub: { ...active.hub, outcome: "future" } }, { ...active, hub: { ...active.hub, code: "future" } },
  { ...active, agents: [{ ...active.hub }] }, { ...active, phase: "future" }, { ...active, runId: "" },
])("rejects malformed status %#", async value => {
  const f = fixture(); f.fetcher.mockResolvedValue(json(value));
  await expect(f.api.getFleetUpdate()).rejects.toMatchObject({ outcome: { code: "http.invalid-response" } });
});
it("fences a delayed POST after identity replacement", async () => {
  const f = fixture(); let answer!: (value: Response) => void;
  f.fetcher.mockImplementation(() => new Promise(resolve => { answer = resolve; }));
  const task = f.api.updateEverything("1.0.1"); await Promise.resolve(); f.identity(); answer(json(response, 202));
  await expect(task).rejects.toBeInstanceOf(CancelledError); expect(f.start).not.toHaveBeenCalled();
});
it("ends the combined view with the plan's reason when the hub is skipped before any operation", async () => {
  const skipped: FleetStatus = { ...active, phase: "settled", outcome: "failed", active: false, hub: { environmentId: "0", opId: "hub-operation", state: "skipped", outcome: "skipped", code: "update.permission-denied", runId: "hub-skip" } };
  const fetcher = vi.fn<typeof fetch>(async (url, init) => {
    if (init?.method === "POST") return json(response, 202);
    if (String(url).endsWith("/system/upgrade/all")) return json(skipped);
    if (String(url).includes("/system/upgrade/check")) return json({ version: "1.0.0", eligibility: { state: "available", candidate: { version: "1.0.1" }, manual: [] } });
    return json({ currentVersion: "1.0.0" });
  });
  const session = createHubUpdateSession({ baseUrl: "/api", client: { fetch: fetcher, token: async () => "example" }, publicFetch: fetcher, readRun: vi.fn() });
  session.establish("operator");
  const api = createFleetUpdates({ baseUrl: "/api", client: { fetch: fetcher, token: async () => "example" }, generation: () => 0, capability: async () => ({ available: true }), hubSession: session });
  await api.updateEverything("1.0.1");
  await vi.waitFor(() => expect(session.get().state).toMatchObject({ phase: "failed", code: "update.permission-denied", runId: "hub-skip" }), { timeout: 8000 });
  session.clear();
});
it("keeps the hub's own refusal reason on a 503", async () => {
  const f = fixture(); f.fetcher.mockImplementation(async (_url, init) => init?.method === "POST" ? json({ code: "update.check-unavailable" }, 503) : json({ ...active, active: false }));
  await expect(f.api.updateEverything("1.0.1")).rejects.toMatchObject({ outcome: { code: "update.check-unavailable", status: 503 } });
  expect(f.fetcher.mock.calls.filter(([, init]) => init?.method === "POST")).toHaveLength(1);
});
it("reads the Huma detail of a hub refusal on 503 and does not reconcile it", async () => {
  const f = fixture(); f.fetcher.mockImplementation(async (_url, init) => init?.method === "POST" ? json({ title: "Service Unavailable", status: 503, detail: "update.check-unavailable" }, 503) : json(active));
  await expect(f.api.updateEverything("1.0.1")).rejects.toMatchObject({ outcome: { code: "update.check-unavailable", status: 503 } });
  expect(f.fetcher.mock.calls.filter(([, init]) => init?.method !== "POST")).toHaveLength(0);
  expect(f.start).not.toHaveBeenCalled();
});
