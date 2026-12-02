// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: running timers sample the hub clock at the tick, not when React applies the update.

import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { resetServerClock } from "@/shared/lib/server-clock";

// React may apply a state update later than the tick that queued it. This harness holds updater
// functions while `deferring` is set and applies them on demand.
const held: Array<() => void> = [];
let deferring = false;
vi.mock("react", async (original) => {
  const React = await original<typeof import("react")>();
  return {
    ...React,
    useState: <S,>(initial: S | (() => S)) => {
      const [state, setState] = React.useState(initial);
      const set = (update: S | ((previous: S) => S)) => (deferring ? held.push(() => setState(update)) : setState(update));
      return [state, set] as const;
    },
  };
});

const { useNow } = await import("./run-phase");
const T0 = Date.parse("2026-12-02T10:00:00Z");

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  resetServerClock();
});

it("samples the hub clock at the tick, not when React applies the update", () => {
  vi.useFakeTimers({ now: T0 });
  let browser = T0;
  vi.spyOn(Date, "now").mockImplementation(() => browser);
  const { result } = renderHook(() => useNow(true));
  const readings: number[] = [];
  browser = T0 + 1000;
  act(() => { vi.advanceTimersByTime(1000); });
  readings.push(result.current);
  // The second tick fires at 2.0 s, but its update is applied only once the clock reads 2.6 s.
  browser = T0 + 2000;
  deferring = true;
  act(() => { vi.advanceTimersByTime(1000); });
  deferring = false;
  browser = T0 + 2600;
  act(() => { held.splice(0).forEach((apply) => apply()); });
  readings.push(result.current);
  // The estimate falls 1.2 s between the ticks: a hold, not a correction.
  browser = T0 + 800;
  act(() => { vi.advanceTimersByTime(1000); });
  readings.push(result.current);
  expect(readings.map((r) => r - T0)).toEqual([1000, 2000, 2000]);
});
