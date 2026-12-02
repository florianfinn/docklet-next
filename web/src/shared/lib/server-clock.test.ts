// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original hub clock estimate for run timers.

import { afterEach, describe, expect, it, vi } from "vitest";

import { createTransportChain } from "@/data/http/transport-chain";
import { elapsedSeconds } from "@/features/activity/run-phase";

import { observeServerDate, resetServerClock, serverNow } from "./server-clock";

const T0 = Date.parse("2026-12-02T10:00:00Z");

afterEach(() => {
  vi.useRealTimers();
  resetServerClock();
});

describe("hub clock estimate", () => {
  it("corrects a browser clock that runs two minutes ahead of the hub", () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    observeServerDate(new Date(T0).toUTCString(), T0 + 120_000, T0 + 120_000);
    expect(Math.abs(serverNow() - T0) <= 500).toBe(true);
  });

  it("ignores sub-second header truncation, slow answers and missing headers", () => {
    vi.useFakeTimers({ now: T0 + 900 });
    observeServerDate(new Date(T0).toUTCString(), T0 + 800, T0 + 1000);
    expect(serverNow()).toBe(T0 + 900);
    observeServerDate(new Date(T0 - 600_000).toUTCString(), T0 - 5000, T0 + 900);
    observeServerDate(null, T0, T0);
    observeServerDate("not a date", T0, T0);
    expect(serverNow()).toBe(T0 + 900);
  });

  it("a running agent update started on the hub just now shows about zero seconds behind a skewed browser", async () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    const network = vi.fn(async () => new Response("{}", { status: 200, headers: { "content-type": "application/json", date: new Date(T0).toUTCString() } }));
    const { client } = createTransportChain({ baseUrl: "/api", fetch: network as typeof fetch, admit: async () => undefined, closing: () => false, generation: () => 0, suspend: () => undefined });
    await client.fetch("/api/app-version");
    expect(network).toHaveBeenCalled();
    const run = { startedAt: new Date(T0 - 3000).toISOString(), finishedAt: undefined };
    expect(elapsedSeconds(run, serverNow()) <= 4).toBe(true);
    expect(elapsedSeconds(run, Date.now()) >= 120).toBe(true);
  });
});
