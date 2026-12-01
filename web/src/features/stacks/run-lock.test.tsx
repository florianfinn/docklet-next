// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original recovery regression for the stack lifecycle lock.

import { act, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { CodedRuntimeActionRun } from "@/data/adapter";
import type { CodedActionRun } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import { useStackRunLock } from "./run-lock";

afterEach(() => vi.useRealTimers());

function Probe() {
  const lock = useStackRunLock("0~project");
  return <p>{lock.locked ? "locked" : "open"}</p>;
}

// #743 review R-3: a run observation retained after its status polls stopped
// must not pin the lock. The lock re-confirms the run through the adapter; the
// confirmation publishes the terminal row, which ends the active-run lock.
it("re-confirms a run that stays observed active and unlocks when the confirmation is terminal", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const base = createDemoAdapter();
  const running = { id: "run-1", kind: "stop", title: { code: "x", params: {}, sourceText: "Stop" }, target: { code: "x", params: {}, sourceText: "app" }, hostId: "0", stackId: "0~project", services: [], steps: [], status: "running", progress: 0, startedAt: "2026-12-01T00:00:00Z", log: [], output: [] } as unknown as CodedActionRun;
  let push: ((runs: CodedActionRun[]) => void) | undefined;
  const confirmRun = vi.fn(async () => {
    const ended = { ...running, status: "succeeded", finishedAt: "2026-12-01T00:00:05Z" } as CodedActionRun;
    push?.([ended]);
    return ended as unknown as CodedRuntimeActionRun;
  });
  const adapter = { ...base, subscribeActions: (listener: (runs: CodedActionRun[]) => void) => { push = listener; listener([running]); return () => { push = undefined; }; }, confirmRun };
  renderWithApp(<Probe />, adapter);
  expect((await screen.findByText("locked")) !== null).toBe(true);
  await act(async () => { vi.advanceTimersByTime(29_000); });
  expect(confirmRun).not.toHaveBeenCalled();
  await act(async () => { vi.advanceTimersByTime(1_000); });
  expect(confirmRun).toHaveBeenCalledWith("0", "run-1");
  expect((await screen.findByText("open")) !== null).toBe(true);
});
