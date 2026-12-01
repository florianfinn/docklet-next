// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original real HTTP Stop → Start regression for the stack page actions.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { AppShell } from "@/app/shell/AppShell";
import { deferred } from "@/data/http/activity-reader.test-support";
import { hardeningFixture } from "@/data/http/web-hardening.test-support";
import { renderRoutes } from "@/test/render";
import StackPage from "./StackPage";

const posts = (f: ReturnType<typeof hardeningFixture>, op: string) => f.calls.filter((call) => call === `POST /api/environments/0/projects/project/${op}`).length;
const actions = () => within(document.querySelector<HTMLElement>("[data-page-actions]")!);
const enabled = (name: string) => actions().queryAllByRole("button", { name }).some((button) => !(button as HTMLButtonElement).disabled);

// #743: reads taken while `down` removes containers can show the stack as
// running after the run settled. Start, Stop and Restart stay locked until the
// read requested after the settlement answers; the next click then sends `up`.
it("Stop then Start dispatches up after the settled Stop, never a second down", async () => {
  setAppLocale("en-US");
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  // An earlier run is history; Stop admits a new running one.
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:00Z" };
  let removing = false, held: ReturnType<typeof deferred<void>> | undefined;
  const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init = {}) => {
    const path = new URL(String(input), "https://hub.example.com").pathname;
    const read = (init.method ?? "GET") === "GET" && /\/environments\/0\/(projects|containers)(\/project)?$/.test(path);
    if (read && held) await held.promise;
    if (init.method === "POST" && path.endsWith("/projects/project/down")) f.state.run = { ...f.state.run, id: "6f1b7e2a-0c3d-4e5f-8a9b-1c2d3e4f5a6b", status: "running", endedAt: undefined };
    const result = await original(input, init);
    if (!read || !removing || !path.endsWith("/containers") || !result.ok) return result;
    const body = await result.json();
    body.data = body.data.map((row: Record<string, unknown>) => ({ ...row, state: "removing" }));
    return Response.json(body);
  });
  const view = renderRoutes([{ element: <AppShell />, children: [{ path: "/stacks/:stackId", element: <StackPage /> }] }], ["/stacks/0~project"], f.adapter);
  try {
    await screen.findByRole("heading", { name: "app", level: 1 });
    await waitFor(() => expect(enabled("Stop")).toBe(true));
    await userEvent.click(actions().getByRole("button", { name: "Stop" }));
    await waitFor(() => expect(posts(f, "down")).toBe(1));
    // The run is active: no lifecycle action is offered while it removes containers.
    await waitFor(() => expect(enabled("Stop") || enabled("Start") || enabled("Restart")).toBe(false));

    // Settlement: reads requested now wait, and the cached page still shows a running member.
    removing = true; held = deferred<void>();
    f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-01T00:00:01Z" };
    act(() => { f.source.onmessage?.({ data: JSON.stringify({ channel: "activities", timestamp: f.state.run.endedAt, activity: { type: "activity", activityId: f.state.run.id, activity: { ...f.state.run, resourceType: "stack" } } }), lastEventId: "" } as MessageEvent); });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(enabled("Stop") || enabled("Start") || enabled("Restart")).toBe(false);

    // The read after the settlement answers with the removed containers.
    removing = false; f.state.stopped = true;
    const gate = held; held = undefined; gate.resolve();
    await waitFor(() => expect(enabled("Start")).toBe(true));
    expect(enabled("Stop")).toBe(false);
    await userEvent.click(actions().getByRole("button", { name: "Start" }));
    await waitFor(() => expect(posts(f, "up")).toBe(1));
    expect(posts(f, "down")).toBe(1);
  } finally { view.unmount(); setAppLocale("de"); }
});
