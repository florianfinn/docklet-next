// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original hub clock estimate for run timers.

import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createTransportChain } from "@/data/http/transport-chain";
import { elapsedSeconds, nextClock, useNow } from "@/features/activity/run-phase";

import { observeServerDate, resetServerClock, serverNow, serverOffset } from "./server-clock";

const T0 = Date.parse("2026-12-02T10:00:00Z");
const header = (hubTime: number) => new Date(Math.floor(hubTime / 1000) * 1000).toUTCString();

afterEach(() => {
  vi.useRealTimers();
  resetServerClock();
});

function chain(answer: () => Response) {
  const network = vi.fn(async () => answer());
  const { client } = createTransportChain({ baseUrl: "/api", fetch: network as typeof fetch, admit: async () => undefined, closing: () => false, generation: () => 0, suspend: () => undefined });
  return { client, network };
}

describe("hub clock estimate", () => {
  it("corrects a browser clock that runs two minutes ahead of the hub", () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    observeServerDate(header(T0), T0 + 120_000, T0 + 120_000);
    expect(Math.abs(serverNow() - T0) <= 1000).toBe(true);
  });

  it("ignores slow answers and missing or invalid headers", () => {
    vi.useFakeTimers({ now: T0 + 900 });
    observeServerDate(header(T0 - 600_000), T0 - 5000, T0 + 900);
    observeServerDate(null, T0, T0);
    observeServerDate("not a date", T0, T0);
    expect(serverNow()).toBe(T0 + 900);
  });

  it("keeps a running clock advancing although whole-second headers straddle two seconds", () => {
    // Browser 2.1 s ahead; answers are stamped at varying sub-second phases, with round trips up
    // to 1.8 s stamped early or late, and the timer reads the clock once per second.
    const lead = 2100;
    const readings: number[] = [];
    for (let tick = 0; tick < 12; tick++) {
      const stampedAt = T0 + tick * 1000 + ((tick * 370) % 1000);
      const roundTrip = (tick * 610) % 1800;
      const sentAt = stampedAt + lead - (tick % 2 ? roundTrip : 0);
      vi.useFakeTimers({ now: sentAt + roundTrip });
      observeServerDate(header(stampedAt), sentAt, sentAt + roundTrip);
      vi.setSystemTime(T0 + tick * 1000 + 999 + lead);
      readings.push(serverNow());
    }
    for (let i = 1; i < readings.length; i++) expect(readings[i]! - readings[i - 1]! > 0).toBe(true);
    expect(Math.abs(serverOffset() + lead) <= 500).toBe(true);
  });

  it("a running agent update started on the hub just now shows about zero seconds behind a skewed browser", async () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    const { client, network } = chain(() => new Response("{}", { status: 200, headers: { "content-type": "application/json", date: header(T0) } }));
    await client.fetch("/api/app-version");
    expect(network).toHaveBeenCalled();
    const run = { startedAt: new Date(T0 - 3000).toISOString(), finishedAt: undefined };
    expect(elapsedSeconds(run, serverNow()) <= 4).toBe(true);
    expect(elapsedSeconds(run, Date.now()) >= 120).toBe(true);
  });

  it("keeps the estimate when a gateway error carries the proxy's own clock", async () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    let reply = () => new Response("{}", { status: 200, headers: { "content-type": "application/json", date: header(T0) } });
    const { client } = chain(() => reply());
    await client.fetch("/api/app-version");
    const corrected = serverOffset();
    expect(Math.abs(corrected + 120_000) <= 1000).toBe(true);
    // A proxy whose clock matches the browser answers a fast 502.
    reply = () => new Response("bad gateway", { status: 502, headers: { date: header(T0 + 120_000) } });
    await client.fetch("/api/app-version").catch(() => undefined);
    expect(serverOffset()).toBe(corrected);
  });
});

describe("running timer clock", () => {
  it("starts on the hub clock and advances with it", () => {
    vi.useFakeTimers({ now: T0 + 120_000 });
    observeServerDate(header(T0), T0 + 119_600, T0 + 120_000);
    const { result } = renderHook(() => useNow(true));
    const first = result.current;
    expect(Math.abs(first - T0) <= 1000).toBe(true);
    act(() => { vi.advanceTimersByTime(1000); });
    expect(result.current - first >= 500).toBe(true);
  });

  it("holds a running timer when a narrower answer moves the estimate back", () => {
    // Synchronised clocks: a slow first answer, then a fast one with the same whole-second header.
    vi.useFakeTimers({ now: T0 });
    observeServerDate(header(T0), T0 - 2000, T0);
    const { result } = renderHook(() => useNow(true));
    const readings = [result.current];
    act(() => { vi.advanceTimersByTime(998); });
    observeServerDate(header(T0), T0 + 998, T0 + 999);
    for (let tick = 0; tick < 3; tick++) {
      act(() => { vi.advanceTimersByTime(1000); });
      readings.push(result.current);
    }
    for (let i = 1; i < readings.length; i++) expect(readings[i]! >= readings[i - 1]!).toBe(true);
    expect(Math.abs(readings.at(-1)! - Date.now()) <= 1000).toBe(true);
  });

  it("decides holds by the estimate's own change, not by the shown value", () => {
    // Shown 1.5 s after a held refinement; the browser clock then steps back so the estimate drops
    // 1.2 s between ticks: not a correction, the shown time holds.
    expect(nextClock({ estimate: T0 + 1001, shown: T0 + 1500 }, T0 - 198)).toEqual({ estimate: T0 - 198, shown: T0 + 1500 });
    // A drop of more than 1.5 s is a skew correction and applies at once.
    expect(nextClock({ estimate: T0 + 1001, shown: T0 + 1500 }, T0 - 600)).toEqual({ estimate: T0 - 600, shown: T0 - 600 });
    expect(nextClock({ estimate: T0, shown: T0 }, T0 + 1000)).toEqual({ estimate: T0 + 1000, shown: T0 + 1000 });
  });

  it("applies a skew correction larger than a refinement at once", () => {
    vi.useFakeTimers({ now: T0 });
    const { result } = renderHook(() => useNow(true));
    observeServerDate(header(T0 - 120_000), T0, T0 + 100);
    act(() => { vi.advanceTimersByTime(1000); });
    expect(Math.abs(result.current - (T0 - 119_000)) <= 1000).toBe(true);
  });

  it("ignores an answer whose round trip spans a backward browser clock step", () => {
    vi.useFakeTimers({ now: T0 });
    observeServerDate(header(T0 + 120_000), T0, T0 + 100);
    const established = serverOffset();
    observeServerDate(header(T0 + 500_000), T0 + 2000, T0);
    expect(serverOffset()).toBe(established);
  });
});
