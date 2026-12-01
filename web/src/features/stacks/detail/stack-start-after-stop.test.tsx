// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original real HTTP Stop → Start regression for the stack page actions.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient } from "@tanstack/react-query";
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
const anyEnabled = () => enabled("Stop") || enabled("Start") || enabled("Restart");

/** Reports each published stack detail synchronously, before the fetch's promise resolves. */
function Publications({ onPublish }: { onPublish: (stack: StackDetail) => void }) {
  const client = useQueryClient();
  useEffect(() => client.getQueryCache().subscribe((event) => {
    if (event.type === "updated" && event.action.type === "success" && JSON.stringify(event.query.queryKey) === JSON.stringify(queryKeys.stack("0~project"))) onPublish(event.query.state.data as StackDetail);
  }), [client, onPublish]);
  return null;
}

// #743: a stack read taken while `down` removes containers can be published
// after the run settled and show a running member again. Start, Stop and
// Restart stay locked until a read that started after the settlement has
// published, also when the admission receipt is already terminal; the next
// click then sends `up`, never a second `down`.
it.each(["stream", "receipt"] as const)("Stop then Start sends up after a settled Stop, never a second down (%s terminal)", async (terminal) => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  // An earlier run is history; Stop admits a new one.
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let mode: "running" | "removing" | "stopped" = "running";
  let gate: ReturnType<typeof deferred<void>> | undefined;
  const later = deferred<void>();
  let stalePublished = false;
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
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks/:stackId", element: <><StackPage /><Publications onPublish={onPublish} /></> }] }], ["/stacks/0~project"], f.adapter);
  try {
    await screen.findByRole("heading", { name: "app", level: 1 });
    await waitFor(() => expect(enabled("Stop")).toBe(true));
    const ended = new Promise<void>((resolve) => { const off = f.adapter.subscribeStackTerminals!(() => { off(); resolve(); }); });
    // Reads requested from now on wait until the settlement has been observed.
    const first = deferred<void>(); gate = first;
    await userEvent.click(actions().getByRole("button", { name: "Stop" }));
    await waitFor(() => expect(posts(f, "down")).toBe(1));
    if (terminal === "stream") {
      f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:01Z" };
      act(() => { f.source.onmessage?.({ data: JSON.stringify({ channel: "activities", timestamp: f.state.run.endedAt, activity: { type: "activity", activityId: RUN, activity: { ...f.state.run, resourceType: "stack" } } }), lastEventId: "" } as MessageEvent); });
    }
    await ended;
    await waitFor(() => expect(anyEnabled()).toBe(false));

    // The reads joined at the settlement answer while containers are still being removed, and publish.
    mode = "removing"; gate = undefined; first.resolve();
    await waitFor(() => expect(stalePublished).toBe(true));
    await waitFor(() => expect(screen.getAllByText("Unknown").length > 0).toBe(true));
    expect(anyEnabled()).toBe(false);

    // A read started after that publication answers with the removed containers.
    gate = undefined; later.resolve();
    await waitFor(() => expect(enabled("Start")).toBe(true));
    expect(enabled("Stop")).toBe(false);
    await userEvent.click(actions().getByRole("button", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { gate?.resolve(); later.resolve(); view.unmount(); setAppLocale("de"); }
});
