// Source: docklet-next/issues/754
// Revision: 860196a1091557dcc5ee529833c8707a61991f4c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original real HTTP Stop → Start regression for the stack overview menu.

import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { afterEach, beforeEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { AppShell } from "@/app/shell/AppShell";
import { queryKeys } from "@/data/query-keys";
import { deferred } from "@/data/http/activity-reader.test-support";
import { hardeningFixture } from "@/data/http/web-hardening.test-support";
import type { Stack } from "@/domain/model";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderRoutes } from "@/test/render";
import StacksPage from "./StacksPage";

const RUN = "6f1b7e2a-0c3d-4e5f-8a9b-1c2d3e4f5a6b";
const more = catalogs["en-US"].common.actions.more;
const posts = (f: ReturnType<typeof hardeningFixture>, op: string) => f.calls.filter((call) => call === `POST /api/environments/0/projects/project/${op}`).length;
const enabled = (name: string) => screen.queryAllByRole("menuitem", { name }).some((item) => item.getAttribute("aria-disabled") !== "true");
const anyEnabled = () => enabled("Stop") || enabled("Start") || enabled("Restart");
const rowText = () => screen.getByRole("button", { name: `${more}: app`, hidden: true }).closest("tr")?.textContent ?? "";
const openMenu = async () => {
  if (screen.queryByRole("menu") === null) await userEvent.click(screen.getByRole("button", { name: `${more}: app` }));
  await screen.findByRole("menu");
};

beforeEach(() => { preferencesStore.set((p) => ({ ...p, stacksLayout: "table" })); });
afterEach(() => { preferencesStore.reset(); localStorage.clear(); });

/** Reports each published stack list synchronously, before the fetch's promise resolves. */
function Publications({ onPublish, onClient }: { onPublish: (stacks: Stack[]) => void; onClient: (client: QueryClient) => void }) {
  const client = useQueryClient();
  onClient(client);
  useEffect(() => client.getQueryCache().subscribe((event) => {
    if (event.type === "updated" && event.action.type === "success" && JSON.stringify(event.query.queryKey) === JSON.stringify(queryKeys.stacks)) onPublish(event.query.state.data as Stack[]);
  }), [client, onPublish]);
  return null;
}

// #754 item 1: the overview menu derives Start/Stop from the stack list. A list
// read that started before the run settled can be published after the
// settlement and show a running member again. Start, Stop and Restart stay
// locked until a list read that started after the settlement has published;
// the next click then sends `up`, never a second `down`.
it.each(["stream", "receipt"] as const)("menu Stop then Start sends up after a settled Stop, never a second down (%s terminal)", async (terminal) => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let mode: "running" | "removing" | "stopped" = "running";
  let gate: ReturnType<typeof deferred<void>> | undefined;
  const later = deferred<void>();
  let stalePublished = false;
  let client: QueryClient | undefined;
  // The first publication of the removing state holds every read that starts after it.
  const onPublish = (stacks: Stack[]) => {
    const app = stacks.find((stack) => stack.id === "0~project");
    if (mode !== "removing" || stalePublished || !app?.services.some((service) => service.state !== "stopped")) return;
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
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks", element: <><StacksPage /><Publications onPublish={onPublish} onClient={(value) => { client = value; }} /></> }] }], ["/stacks"], f.adapter);
  try {
    await screen.findByRole("button", { name: `${more}: app` });
    await openMenu();
    await waitFor(() => expect(enabled("Stop")).toBe(true));
    const ended = new Promise<void>((resolve) => { const off = f.adapter.subscribeStackTerminals!(() => { off(); resolve(); }); });
    // A list read that starts before the settlement waits; its answer is published after it.
    const first = deferred<void>(); gate = first;
    void client!.refetchQueries({ queryKey: queryKeys.stacks, exact: true });
    await userEvent.click(screen.getByRole("menuitem", { name: "Stop" }));
    await waitFor(() => expect(posts(f, "down")).toBe(1));
    if (terminal === "stream") {
      f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:01Z" };
      act(() => { f.source.onmessage?.({ data: JSON.stringify({ channel: "activities", timestamp: f.state.run.endedAt, activity: { type: "activity", activityId: RUN, activity: { ...f.state.run, resourceType: "stack" } } }), lastEventId: "" } as MessageEvent); });
    }
    await ended;
    await openMenu();
    expect(anyEnabled()).toBe(false);

    // The read that started before the settlement answers while containers are still being removed, and publishes.
    mode = "removing"; gate = undefined; first.resolve();
    await waitFor(() => expect(stalePublished).toBe(true));
    // Later reads are held, so only the stale publication can commit the removed counts to the row; the menu still
    // offers Stop for the member being removed.
    await waitFor(() => expect(rowText().includes("Stopped")).toBe(true));
    await openMenu();
    expect(screen.queryAllByRole("menuitem", { name: "Stop" }).length).toBe(1);
    expect(anyEnabled()).toBe(false);
    // A click in that state dispatches nothing.
    for (const item of screen.queryAllByRole("menuitem").filter((node) => ["Stop", "Start", "Restart"].includes(node.textContent?.trim() ?? ""))) await userEvent.click(item, { pointerEventsCheck: 0 });
    await openMenu();

    // A read started after that publication answers with the removed containers.
    gate = undefined; later.resolve();
    await waitFor(() => expect(enabled("Start")).toBe(true));
    expect(enabled("Stop")).toBe(false);
    await userEvent.click(screen.getByRole("menuitem", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { gate?.resolve(); later.resolve(); view.unmount(); setAppLocale("de"); }
});

// Review R1-01: a Stop that settles before any stack menu was opened (bulk
// action, another session) still fences the first menu opened afterwards; the
// app shell owns the fences from its first render.
it("the first menu opened after a settled Stop stays locked until a fresh list read", async () => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let gate: ReturnType<typeof deferred<void>> | undefined;
  let stopped = false;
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
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks", element: <StacksPage /> }] }], ["/stacks"], f.adapter);
  try {
    await screen.findByRole("button", { name: `${more}: app` });
    // Stack reads are held from before the Stop until the end of the check.
    gate = deferred<void>();
    const held = gate;
    const ended = new Promise<void>((resolve) => { const off = f.adapter.subscribeStackTerminals!(() => { off(); resolve(); }); });
    await act(async () => { await f.adapter.runStackCommand("0~project", "stop"); });
    await ended;
    expect(posts(f, "down")).toBe(1);
    await openMenu();
    expect(anyEnabled()).toBe(false);
    gate = undefined; held.resolve();
    await waitFor(() => expect(enabled("Start")).toBe(true));
    expect(enabled("Stop")).toBe(false);
    await userEvent.click(screen.getByRole("menuitem", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { gate?.resolve(); view.unmount(); setAppLocale("de"); }
});
