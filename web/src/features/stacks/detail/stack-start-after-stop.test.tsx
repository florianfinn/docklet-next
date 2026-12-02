// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original real HTTP Stop → Start regression for the stack page actions.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { AppShell } from "@/app/shell/AppShell";
import { queryKeys } from "@/data/query-keys";
import { deferred } from "@/data/http/activity-reader.test-support";
import { hardeningFixture } from "@/data/http/web-hardening.test-support";
import type { StackDetail } from "@/domain/model";
import { renderRoutes } from "@/test/render";
import StackPage from "./StackPage";

const RUN = "6f1b7e2a-0c3d-4e5f-8a9b-1c2d3e4f5a6b";
const posts = (f: ReturnType<typeof hardeningFixture>, op: string) => f.calls.filter((call) => call === `POST /api/environments/0/projects/project/${op}`).length;
const actions = () => within(document.querySelector<HTMLElement>("[data-page-actions]")!);
const enabled = (name: string) => actions().queryAllByRole("button", { name }).some((button) => !(button as HTMLButtonElement).disabled);
const anyEnabled = () => enabled("Shut down") || enabled("Start") || enabled("Restart");

/** Reports each published stack detail synchronously, before the fetch's promise resolves. */
function Publications({ onPublish, onClient }: { onPublish: (stack: StackDetail) => void; onClient: (client: QueryClient) => void }) {
  const client = useQueryClient();
  onClient(client);
  useEffect(() => client.getQueryCache().subscribe((event) => {
    if (event.type === "updated" && event.action.type === "success" && JSON.stringify(event.query.queryKey) === JSON.stringify(queryKeys.stack("0~project"))) onPublish(event.query.state.data as StackDetail);
  }), [client, onPublish]);
  return null;
}

// #743: a stack read that started before the run settled (here: while `down`
// removes containers) can be published after the settlement and show a running
// member again. Start, Stop and Restart stay locked until a read that started
// after the settlement has published, also when the admission receipt is
// already terminal; the next click then sends `up`, never a second `down`.
it.each(["stream", "receipt"] as const)("Stop then Start sends up after a settled Stop, never a second down (%s terminal)", async (terminal) => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  // An earlier run is history; Stop admits a new one.
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let mode: "running" | "removing" | "stopped" = "running";
  let gate: ReturnType<typeof deferred<void>> | undefined;
  const later = deferred<void>();
  let stalePublished = false;
  let client: QueryClient | undefined;
  // The first publication of the removing state holds every read that starts after it.
  const onPublish = (stack: StackDetail) => {
    if (mode !== "removing" || stalePublished || !stack.services.some((service) => service.state === "unknown")) return;
    stalePublished = true; gate = later; mode = "stopped";
  };
  const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init = {}) => {
    const path = new URL(String(input), "https://hub.example.com").pathname;
    const read = (init.method ?? "GET") === "GET" && /\/environments\/0\/(projects|containers)(\/project)?$/.test(path);
    if (read && gate) await gate.promise;
    const removing = mode === "removing";
    if (init.method === "POST" && path.endsWith("/projects/project/down")) {
      f.state.run = terminal === "receipt"
        ? { ...f.state.run, id: RUN, status: "success", endedAt: "2026-12-01T00:00:01Z" }
        : { ...f.state.run, id: RUN, status: "running", endedAt: undefined };
    }
    if (read) f.state.stopped = mode === "stopped";
    const result = await original(input, init);
    if (!read || !removing || !path.endsWith("/containers") || !result.ok) return result;
    const body = await result.json();
    body.data = body.data.map((row: Record<string, unknown>) => ({ ...row, state: "removing" }));
    return Response.json(body);
  });
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks/:stackId", element: <><StackPage /><Publications onPublish={onPublish} onClient={(value) => { client = value; }} /></> }, { path: "/elsewhere", element: <h1>Elsewhere</h1> }] }], ["/stacks/0~project"], f.adapter);
  try {
    await screen.findByRole("heading", { name: "app", level: 1 });
    await waitFor(() => expect(enabled("Shut down")).toBe(true));
    const ended = new Promise<void>((resolve) => { const off = f.adapter.subscribeStackTerminals!(() => { off(); resolve(); }); });
    // A stack read that starts before the settlement waits; its answer is published after it.
    const first = deferred<void>(); gate = first;
    void client!.refetchQueries({ queryKey: queryKeys.stack("0~project"), exact: true });
    await userEvent.click(actions().getByRole("button", { name: "Shut down" }));
    await waitFor(() => expect(posts(f, "down")).toBe(1));
    if (terminal === "stream") {
      // K-6: while the run is observed active, no lifecycle action is offered.
      await waitFor(() => expect(anyEnabled()).toBe(false));
      f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:01Z" };
      act(() => { f.source.onmessage?.({ data: JSON.stringify({ channel: "activities", timestamp: f.state.run.endedAt, activity: { type: "activity", activityId: RUN, activity: { ...f.state.run, resourceType: "stack" } } }), lastEventId: "" } as MessageEvent); });
    }
    await ended;
    await waitFor(() => expect(anyEnabled()).toBe(false));

    // The read that started before the settlement answers while containers are still being removed, and publishes.
    mode = "removing"; gate = undefined; first.resolve();
    await waitFor(() => expect(stalePublished).toBe(true));
    await waitFor(() => expect(screen.getAllByText("Unknown").length > 0).toBe(true));
    expect(anyEnabled()).toBe(false);
    // An optimistic cache write (labels, auto-update) is no stack read and cannot release the fence.
    act(() => { client!.setQueryData(queryKeys.stack("0~project"), (old: unknown) => old && { ...(old as object) }); });
    expect(anyEnabled()).toBe(false);
    // Leaving and returning while the post-settlement read is pending keeps the fence.
    await act(async () => { await view.router.navigate("/elsewhere"); });
    await screen.findByRole("heading", { name: "Elsewhere" });
    await act(async () => { await view.router.navigate("/stacks/0~project"); });
    await screen.findByRole("heading", { name: "app", level: 1 });
    expect(anyEnabled()).toBe(false);
    // An optimistic write cancels the pending stack read; the fence requests a new one instead of waiting forever.
    await act(async () => { await client!.cancelQueries({ queryKey: queryKeys.stack("0~project"), exact: true }); });
    expect(anyEnabled()).toBe(false);

    // A read started after that publication answers with the removed containers.
    gate = undefined; later.resolve();
    await waitFor(() => expect(enabled("Start")).toBe(true));
    expect(enabled("Shut down")).toBe(false);
    await userEvent.click(actions().getByRole("button", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { gate?.resolve(); later.resolve(); view.unmount(); setAppLocale("de"); }
});

// Review V1-01: a read that started before the settlement and publishes while
// the page is left looks fresh, so returning within the stale time starts no
// read by itself. The fence requests one when the query is shown again; the
// actions unlock after it and Start sends `up`.
it("a pre-settlement read published while the page is left does not pin the lock on return", async () => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let gate: ReturnType<typeof deferred<void>> | undefined;
  let stopped = false;
  let client: QueryClient | undefined;
  const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init = {}) => {
    const path = new URL(String(input), "https://hub.example.com").pathname;
    const read = (init.method ?? "GET") === "GET" && /\/environments\/0\/(projects|containers)(\/project)?$/.test(path);
    if (read && gate) await gate.promise;
    if (init.method === "POST" && path.endsWith("/projects/project/down")) {
      stopped = true;
      f.state.run = { ...f.state.run, id: RUN, status: "success", endedAt: "2026-12-01T00:00:01Z" };
    }
    if (read) f.state.stopped = stopped;
    return original(input, init);
  });
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks/:stackId", element: <><StackPage /><Publications onPublish={() => undefined} onClient={(value) => { client = value; }} /></> }, { path: "/elsewhere", element: <h1>Elsewhere</h1> }] }], ["/stacks/0~project"], f.adapter);
  try {
    await screen.findByRole("heading", { name: "app", level: 1 });
    await waitFor(() => expect(enabled("Shut down")).toBe(true));
    const ended = new Promise<void>((resolve) => { const off = f.adapter.subscribeStackTerminals!(() => { off(); resolve(); }); });
    const first = deferred<void>(); gate = first;
    void client!.refetchQueries({ queryKey: queryKeys.stack("0~project"), exact: true });
    await userEvent.click(actions().getByRole("button", { name: "Shut down" }));
    await ended;
    expect(anyEnabled()).toBe(false);
    await act(async () => { await view.router.navigate("/elsewhere"); });
    await screen.findByRole("heading", { name: "Elsewhere" });
    // The pre-settlement read publishes while the page is left.
    const published = client!.getQueryState(queryKeys.stack("0~project"))!.dataUpdatedAt;
    gate = undefined; first.resolve();
    await waitFor(() => expect(client!.getQueryState(queryKeys.stack("0~project"))!.dataUpdatedAt > published).toBe(true));
    await waitFor(() => expect(client!.getQueryState(queryKeys.stack("0~project"))!.fetchStatus).toBe("idle"));
    expect(client!.getQueryState(queryKeys.stack("0~project"))!.isInvalidated).toBe(false);
    // Returning shows the query again: the fence starts a read at once.
    const reads = f.calls.length;
    await act(async () => { await view.router.navigate("/stacks/0~project"); });
    await screen.findByRole("heading", { name: "app", level: 1 });
    expect(f.calls.slice(reads).some((call) => /GET \/api\/environments\/0\/projects\/project$/.test(call))).toBe(true);
    await waitFor(() => expect(enabled("Start")).toBe(true));
    await userEvent.click(actions().getByRole("button", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { gate?.resolve(); view.unmount(); setAppLocale("de"); }
});
