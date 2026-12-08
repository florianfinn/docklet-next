// Source: docklet-next/issues/806
// Revision: 5503182fade1cbc4891bf62c30a595e1e157d2d5
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original fix-first actions through the live HTTP adapter and shared lifetime owner.

import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";
import { toast } from "sonner";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { observation } from "@/data/http/update-observation.test-support";
import { envelope } from "@/data/http/runtime-commands.test-support";
import { deferred } from "@/data/http/activity-reader.test-support";
import { registerIdentityLifetime } from "@/data/identity-lifetime";
import type { ContainerInfo, Stack } from "@/domain/model";
import type { SecurityWorkload } from "@/domain/security-workloads";
import { renderWithApp } from "@/test/render";
import { FixFirst, FixFirstActions, WorkloadStatusCard } from "./FixFirst";
import type { WorkloadStatus } from "./workload-status";

const workload = (kind: "stack" | "container", host = "direct"): SecurityWorkload => ({ kind, id: `${host}~project`, hostId: host, name: "Project", running: true });
async function inventory(w: SecurityWorkload) {
  const demo = createDemoAdapter();
  const stack: Stack = { ...(await demo.listStacks())[0]!, id: w.id, hostId: w.hostId };
  stack.services = stack.services.map((s) => ({ ...s, update: { state: "unchecked" as const, current: { repository: "example/app", tag: "1" } } }));
  const container: ContainerInfo = { ...(await demo.listContainers())[0]!, id: w.id, hostId: w.hostId, update: { state: "unchecked" as const, current: { repository: "example/app", tag: "1" } } };
  return { stacks: [stack], containers: [container] };
}
afterEach(() => { setAppLocale("de"); vi.restoreAllMocks(); });

it.each(["0", "direct", "edge"])("dispatches the exact check path and capability for H/D/E host %s", async (host) => {
  for (const kind of ["stack", "container"] as const) {
    const f = updateFixture(); f.state.isEdge = host === "edge";
    const original = f.fetcher.getMockImplementation()!;
    f.fetcher.mockImplementation((input, init) => String(input).includes("/containers/") && String(input).endsWith("/check") ? (f.calls.push({ path: new URL(String(input), "https://hub.example.com").pathname, init: init ?? {} }), Promise.resolve(envelope(observation("current")))) : original(input, init));
    const w = workload(kind, host), data = await inventory(w);
    const cap = vi.spyOn(f.adapter, "getCapability");
    setAppLocale("en-US");
    const view = renderWithApp(<FixFirstActions workload={w} {...data} />, f.adapter);
    const button = screen.getByRole("button", { name: "Check for updates" });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(button);
    await waitFor(() => expect(f.writes().filter((c) => c.path.endsWith("/check"))).toHaveLength(1));
    await waitFor(() => expect(button.getAttribute("aria-busy")).toBe("false"));
    expect(f.writes()[0]?.path).toBe(`/api/environments/${host}/updater/${kind === "stack" ? "projects" : "containers"}/project/check`);
    expect(cap.mock.calls.find(([, ref]) => ref?.kind === kind && ref.id === w.id)?.[0]).toBe(kind === "stack" ? "checkUpdates" : "installContainerUpdate");
    view.unmount();
  }
});

it("disables refused, stale and missing inventory checks, and gives foreign Compose no check", async () => {
  const f = updateFixture(); f.state.denied.add("installContainerUpdate");
  const w = workload("container"), data = await inventory(w);
  setAppLocale("en-US");
  const view = renderWithApp(<FixFirstActions workload={w} {...data} />, f.adapter);
  await waitFor(() => expect((screen.getByRole("button", { name: "Check for updates" }) as HTMLButtonElement).disabled).toBe(true));
  expect(screen.getByRole("button", { name: "Check for updates" }).getAttribute("title")).toBeTruthy();
  view.unmount();
  for (const missing of [false, true]) {
    const d = await inventory(w);
    d.containers[0]!.inventory = { stale: true };
    const v = renderWithApp(<FixFirstActions workload={w} stacks={[]} containers={missing ? [] : d.containers} />, createDemoAdapter());
    expect((screen.getByRole("button", { name: "Check for updates" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("Update status unknown") !== null).toBe(true);
    v.unmount();
  }
  renderWithApp(<FixFirstActions workload={{ ...w, project: "foreign" }} {...data} />, f.adapter);
  expect(screen.queryByRole("button", { name: "Check for updates" }) === null).toBe(true);
  expect(screen.getByRole("link", { name: "Open container" }).getAttribute("href")).toBe("/containers/direct~project");
  expect(f.writes()).toHaveLength(0);
});

it.each(["stack", "container"] as const)("opens inventory-known %s updates and all workload findings", async (kind) => {
  const w = workload(kind), data = await inventory(w);
  data.stacks[0]!.services[0]!.update = { state: "rebuild", current: { repository: "example/app", tag: "1" }, latest: { repository: "example/app", tag: "1" }, checkedAt: "2026-12-08T00:00:00Z", registry: "example.com" };
  data.containers[0]!.update = { state: "rebuild", current: { repository: "example/app", tag: "1" }, latest: { repository: "example/app", tag: "1" }, checkedAt: "2026-12-08T00:00:00Z", registry: "example.com" };
  setAppLocale("en-US");
  renderWithApp(<FixFirstActions workload={w} {...data} />);
  expect(screen.getByRole("link", { name: "Open update" }).getAttribute("href")).toBe(`/${kind === "stack" ? "stacks" : "containers"}/direct~project${kind === "stack" ? "?tab=overview" : ""}`);
  expect(new URL(screen.getByRole("link", { name: "Findings" }).getAttribute("href")!, "https://hub.example.com").searchParams.get("scope")).toBe(`${kind}:direct~project`);
  expect(screen.queryByRole("button", { name: "Check for updates" }) === null).toBe(true);
});

it("keeps pending checks single, settles errors and suppresses late identity feedback", async () => {
  const adapter = createDemoAdapter(), pending = deferred<{ hasUpdate: boolean }>();
  const listeners = new Set<() => void>(); let generation = 0;
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ operationId, resourceRef: resourceRef!, available: true }));
  registerIdentityLifetime(adapter.subscribeChanges, { active: () => true, version: () => generation, listen: (fn) => { listeners.add(fn); return () => { listeners.delete(fn); }; } });
  const check = vi.fn(() => pending.promise); adapter.checkContainerUpdate = check;
  const success = vi.spyOn(toast, "success"), w = workload("container"), data = await inventory(w);
  setAppLocale("en-US");
  renderWithApp(<FixFirstActions workload={w} {...data} />, adapter);
  await userEvent.click(screen.getByRole("button", { name: "Check for updates" }));
  const busy = screen.getByRole("button", { name: "Checking for updates…" });
  await userEvent.click(busy);
  expect(check).toHaveBeenCalledTimes(1);
  await act(async () => { generation++; for (const fn of listeners) fn(); pending.resolve({ hasUpdate: true }); await pending.promise; });
  expect(success).toHaveBeenCalledTimes(0);
  const button = screen.getByRole("button", { name: "Check for updates" });
  expect((button as HTMLButtonElement).disabled).toBe(false);
  check.mockRejectedValueOnce(new Error("check failed"));
  await userEvent.click(button);
  expect(await screen.findByRole("alert") !== null).toBe(true);
  expect((button as HTMLButtonElement).disabled).toBe(false);
  check.mockResolvedValueOnce({ hasUpdate: false });
  await userEvent.click(button);
  await waitFor(() => expect(success).toHaveBeenCalledTimes(1));
  expect(screen.queryByRole("alert") === null).toBe(true);
});

it("shows five ranked entries, expands inline and explains partial coverage", async () => {
  setAppLocale("en-US");
  const ranked: WorkloadStatus[] = Array.from({ length: 7 }, (_, i) => ({ workload: { ...workload("stack"), id: `direct~app${i}`, name: `App ${i}` }, tier: "urgent", counts: { urgent: 1, high: 0, medium: 0 }, exploited: i === 0, partlyScanned: i === 0 }));
  renderWithApp(<><WorkloadStatusCard status={{ total: 8, segments: { urgent: 7, high: 0, medium: 0, none: 1 }, partlyScanned: 1, unscanned: 0, ranked }} /><FixFirst ranked={ranked} stacks={[]} hosts={new Map()} /></>);
  expect(screen.getAllByRole("link", { name: /Open stack/ })).toHaveLength(5);
  expect(screen.getByText(/1 workload is partly scanned/) !== null).toBe(true);
  expect(screen.getByText(/7 of 8 running workloads/) !== null).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: "Show all (7)" }));
  expect(screen.getAllByRole("link", { name: /Open stack/ })).toHaveLength(7);
  await userEvent.click(screen.getByRole("button", { name: "Show less" }));
  expect(screen.getAllByRole("link", { name: /Open stack/ })).toHaveLength(5);
});

it("disables a stack check while a stack action runs (AUTO-1)", async () => {
  const f = updateFixture(), w = workload("stack"), data = await inventory(w);
  setAppLocale("en-US");
  let setBusy!: (busy: boolean) => void;
  function Harness() {
    const [busy, set] = useState(false);
    setBusy = set;
    return <FixFirstActions workload={w} stacks={[{ ...data.stacks[0]!, busyActionId: busy ? "action-1" : undefined }]} containers={data.containers} />;
  }
  renderWithApp(<Harness />, f.adapter);
  const button = () => screen.getByRole("button", { name: "Check for updates" }) as HTMLButtonElement;
  await waitFor(() => expect(button().disabled).toBe(false));
  act(() => setBusy(true));
  await waitFor(() => expect(button().disabled).toBe(true));
});

it("names running workloads without a completed scan and has a plain empty state (AUTO-1)", () => {
  setAppLocale("en-US");
  renderWithApp(<WorkloadStatusCard status={{ total: 0, segments: { urgent: 0, high: 0, medium: 0, none: 0 }, partlyScanned: 0, unscanned: 2, ranked: [] }} />);
  expect(screen.getByText("No running workload has a completed scan yet.") !== null).toBe(true);
  expect(screen.queryByText(/0 of 0/) === null).toBe(true);
  expect(document.querySelector('[data-slot="unscanned-workloads"]')?.textContent).toBe("2 running workloads are not scanned yet; only completed scans are counted.");
});
