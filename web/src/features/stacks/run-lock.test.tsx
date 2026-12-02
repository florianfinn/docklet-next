// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original recovery regression for the stack lifecycle lock; #754 item 1 sub-query isolation.

import { act, screen, waitFor } from "@testing-library/react";
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import type { CodedRuntimeActionRun } from "@/data/adapter";
import type { CodedActionRun } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { deferred } from "@/data/http/activity-reader.test-support";
import { queryKeys } from "@/data/query-keys";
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

// A sub-query under the stack's key (policy, baseline, eligibility) is no read
// of the stack itself: its publication cannot release the fence while the
// post-settlement stack read is still pending.
it("a stack sub-query publication does not release the fence", async () => {
  const base = createDemoAdapter();
  const terminals = new Set<(target: { stackId: string; hostId: string }) => void>();
  let gate = deferred<void>(); gate.resolve();
  let client: QueryClient | undefined;
  const adapter = { ...base, subscribeStackTerminals: (listener: (target: { stackId: string; hostId: string }) => void) => { terminals.add(listener); return () => { terminals.delete(listener); }; } };
  function Reads({ onClient }: { onClient: (value: QueryClient) => void }) {
    onClient(useQueryClient());
    useQuery({ queryKey: queryKeys.stack("0~project"), queryFn: async () => { await gate.promise; return { id: "0~project" }; } });
    useQuery({ queryKey: ["stack", "0~project", "update-policy"], queryFn: async () => ({ mode: "off" }) });
    return <Probe />;
  }
  renderWithApp(<Reads onClient={(value) => { client = value; }} />, adapter);
  expect((await screen.findByText("open")) !== null).toBe(true);
  await waitFor(() => expect(client!.getQueryState(queryKeys.stack("0~project"))?.status).toBe("success"));
  gate = deferred<void>();
  act(() => terminals.forEach((listener) => listener({ stackId: "0~project", hostId: "0" })));
  expect((await screen.findByText("locked")) !== null).toBe(true);
  await act(async () => { await client!.refetchQueries({ queryKey: ["stack", "0~project", "update-policy"], exact: true }); });
  expect(screen.queryByText("locked") !== null).toBe(true);
  await act(async () => { gate.resolve(); });
  expect((await screen.findByText("open")) !== null).toBe(true);
});
