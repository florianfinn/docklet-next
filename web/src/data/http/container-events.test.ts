// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original container state refresh after Docker events and console report of background failures.

import { afterEach, expect, it, vi } from "vitest";
import { activityFixture } from "./activity-reader.test-support";
import { reportAdapterError } from "./adapter-error";
import { AdapterOutcomeError } from "@/data/capability";
import { CONTAINER_EVENT_REFRESH_MS } from "./container-events";

afterEach(() => vi.useRealTimers());
const at = "2026-12-27T00:00:00Z";

it("reads the container state again after Docker container events, at most once per interval", async () => {
  const f = activityFixture(); await f.adapter.getCurrentUser();
  const changes = vi.fn(); const stop = f.adapter.subscribeChanges(changes);
  // The hub's only frame (event.StreamEvent): every change is "changed"; container events carry the mark.
  const event = (containers?: true) => f.sources.at(-1)!.onmessage?.({ data: JSON.stringify({ channel: "events", timestamp: at, eventLog: { type: "changed", ...(containers && { containers }), timestamp: at } }), lastEventId: "" } as MessageEvent);
  const refreshes = () => changes.mock.calls.filter(([topics]) => topics.includes("containers")).map(([topics]) => topics);
  vi.useFakeTimers();
  try {
    event(); await vi.advanceTimersByTimeAsync(CONTAINER_EVENT_REFRESH_MS);
    expect(refreshes()).toEqual([]);
    // A crash loop: an event every 200 ms for two and a half intervals.
    for (let i = 0; i < 25; i++) { event(true); await vi.advanceTimersByTimeAsync(CONTAINER_EVENT_REFRESH_MS / 10); }
    expect(refreshes()).toHaveLength(2);
    expect(refreshes()[0]).toEqual(["containers", "stacks", "topology"]);
    await vi.advanceTimersByTimeAsync(CONTAINER_EVENT_REFRESH_MS);
    expect(refreshes()).toHaveLength(3);
    event(true); await f.adapter.logout(); changes.mockClear();
    await vi.advanceTimersByTimeAsync(CONTAINER_EVENT_REFRESH_MS);
    expect(refreshes()).toEqual([]);
  } finally { stop(); }
});

it("names each kind of background failure once in the console", () => {
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  try {
    const refused = () => new AdapterOutcomeError({ kind: "error", code: "test.refused" });
    reportAdapterError(refused()); reportAdapterError(refused()); reportAdapterError(new Error("stream failed"));
    expect(warn.mock.calls.map((call) => call[1])).toEqual(["test.refused", "Error: stream failed"]);
  } finally { warn.mockRestore(); }
});
