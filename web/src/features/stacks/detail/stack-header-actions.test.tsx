// Source: docklet-next/web/src/features/stacks/detail/StackHeader.tsx
// Revision: 1bcfb5332950aa068fd3a9548030468817b1d3b6
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: Stop names the hub stop mode with its alternative beside it, and pending updates lead the actions.

import { QueryClient, useQueryClient } from "@tanstack/react-query";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { queryKeys } from "@/data/query-keys";
import { capabilityQueryKey } from "@/data/use-capability";
import { catalogs } from "@/app/i18n/catalog";
import { ImageDriftController } from "@/shared/components/updates/image-drift";
import type { Service, StackDetail } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { StackHeader } from "./StackHeader";

const current = (s: Service): Service => ({ ...s, update: { state: "current", current: s.image, checkedAt: "2026-01-01T00:00:00Z", registry: "Docker Hub" } });
const pending = (s: Service): Service => ({ ...s, update: { state: "version", current: s.image, latest: { ...s.image, tag: "2.0.0", version: "2.0.0" }, level: "major", checkedAt: "2026-01-01T00:00:00Z", registry: "Docker Hub" } });

async function setup(mode: "down" | "stop", member: (s: Service) => Service) {
  const adapter = createDemoAdapter();
  adapter.getStackStopMode = async () => mode;
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  const run = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  renderWithApp(<StackHeader stack={{ ...stack, services: stack.services.map(member) } as StackDetail} host={undefined} />, adapter);
  return { stack, run };
}

it.each([
  ["down", "Herunterfahren", "Container stoppen", "stop-containers"],
  ["stop", "Stoppen", "Herunterfahren (Container entfernen)", "down"],
] as const)("names the %s stop mode and offers its alternative in the stop menu", async (mode, label, alternate, command) => {
  const { stack, run } = await setup(mode, current);
  expect((await screen.findByRole("button", { name: label })) !== null).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: "Weitere Stopp-Optionen" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: alternate }));
  await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith(stack.id, command));
});

it("leads with installing pending updates and keeps Pull & Redeploy secondary", async () => {
  await setup("down", (s) => (s.name === "jellyfin" ? pending(s) : current(s)));
  const install = await screen.findByRole("button", { name: "Updates installieren (1)" });
  expect(install.getAttribute("data-variant")).toBe("default");
  expect(screen.getByRole("button", { name: /Pull & Redeploy/ }).getAttribute("data-variant")).toBe("outline");
});

it("keeps Pull & Redeploy primary without pending updates", async () => {
  await setup("down", current);
  await screen.findByRole("button", { name: "Herunterfahren" });
  expect(screen.queryByRole("button", { name: /Updates installieren/ }) === null).toBe(true);
  expect(screen.getByRole("button", { name: /Pull & Redeploy/ }).getAttribute("data-variant")).toBe("default");
});

it("keeps the Stop label disabled until the hub stop mode is read", async () => {
  const adapter = createDemoAdapter();
  let resolve!: (mode: "down" | "stop") => void;
  adapter.getStackStopMode = () => new Promise((r) => { resolve = r; });
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  const run = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  renderWithApp(<StackHeader stack={{ ...stack, services: stack.services.map(current) } as StackDetail} host={undefined} />, adapter);
  expect((screen.getByRole("button", { name: "Stoppen" }) as HTMLButtonElement).disabled).toBe(true);
  resolve("stop");
  await waitFor(() => expect((screen.getByRole("button", { name: "Stoppen" }) as HTMLButtonElement).disabled).toBe(false));
  await userEvent.click(screen.getByRole("button", { name: "Stoppen" }));
  // The shown mode is sent explicitly, never re-resolved at dispatch.
  await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith(stack.id, "stop-containers"));
});

it.each([
  ["kept containers", false, true],
  ["removed containers", true, false],
] as const)("a cleanly stopped stack with %s offers shutting down", async (_name, removed, offered) => {
  const { stack, run } = await setup("stop", (s) => ({ ...current(s), state: "stopped", containersRemoved: removed }));
  await screen.findByRole("button", { name: "Starten" });
  const shutDown = screen.queryByRole("button", { name: "Herunterfahren (Container entfernen)" });
  expect(shutDown !== null).toBe(offered);
  if (!shutDown) return;
  await userEvent.click(shutDown);
  await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith(stack.id, "down"));
});

// M61 #863: Pull & Redeploy recreates containers, so the header asks first and rechecks at confirm (B6.1).
describe("Pull & Redeploy confirmation", () => {
  const setStack: { current?: (next: StackDetail) => void; client?: QueryClient } = {};
  function Harness({ initial }: { initial: StackDetail }) {
    const [stack, set] = useState(initial);
    setStack.current = set;
    setStack.client = useQueryClient();
    return <StackHeader stack={stack} host={undefined} />;
  }
  async function open(controller = false) {
    const adapter = createDemoAdapter();
    const raw = renderStackDetail(await adapter.getStack("media"), "de");
    const stack = { ...raw, services: raw.services.map(current) } as StackDetail;
    const run = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
    renderWithApp(<><Harness initial={stack} />{controller && <ImageDriftController />}</>, adapter);
    await userEvent.click(await screen.findByRole("button", { name: /^Pull & Redeploy$/ }));
    const dialog = await screen.findByRole("alertdialog");
    return { adapter, stack, run, dialog };
  }

  it("cancel sends nothing, confirm sends one redeploy", async () => {
    const { stack, run, dialog } = await open();
    expect(dialog.textContent).toContain(stack.name);
    await userEvent.click(within(dialog).getByRole("button", { name: "Abbrechen" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(run).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: /^Pull & Redeploy$/ }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: /^Pull & Redeploy$/ }));
    await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith(stack.id, "redeploy"));
  });

  it("a drifted stack opens only its drift path, not a second confirmation", async () => {
    const adapter = createDemoAdapter();
    const raw = renderStackDetail(await adapter.getStack("media"), "de");
    const drifted = { ...raw, services: raw.services.map((s, i) => (i === 0 ? { ...current(s), update: { ...current(s).update, runningImageRefs: ["example/other:1"] } } : current(s))) } as StackDetail;
    vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
    renderWithApp(<StackHeader stack={drifted} host={undefined} />, adapter);
    await userEvent.click(await screen.findByRole("button", { name: /^Pull & Redeploy$/ }));
    await tick();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("sends nothing when the stack became busy while it is open", async () => {
    const { stack, run, dialog } = await open();
    act(() => setStack.current!({ ...stack, busyActionId: "other-run" }));
    await userEvent.click(within(dialog).getByRole("button", { name: /^Pull & Redeploy$/ }));
    await tick();
    expect(run).not.toHaveBeenCalled();
  });

  it("keyboard Escape and Cancel return focus to Pull & Redeploy, which reopens with Enter (closing review C3)", async () => {
    const { run } = await open();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    const button = screen.getByRole("button", { name: /^Pull & Redeploy$/ });
    await waitFor(() => expect(document.activeElement === button).toBe(true));
    await userEvent.keyboard("{Enter}");
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Abbrechen" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await waitFor(() => expect(document.activeElement === button).toBe(true));
    expect(run).not.toHaveBeenCalled();
  });

  const drifted = (stack: StackDetail) => ({ ...stack, services: stack.services.map((s, i) => (i === 0 ? { ...s, update: { ...s.update, runningImageRefs: ["example/other:1"] } } : s)) });

  it("drift arriving in the stack cache while open opens the real drift dialog with focus and sends nothing (closing review C4, verify V4)", async () => {
    const { stack, run, dialog } = await open(true);
    setStack.client!.setQueryData(queryKeys.stack(stack.id), drifted(stack));
    await userEvent.click(within(dialog).getByRole("button", { name: /^Pull & Redeploy$/ }));
    const drift = () => screen.queryByRole("alertdialog", { name: catalogs.de.stacks.imageDrift.title });
    await waitFor(() => expect(drift() !== null).toBe(true));
    await waitFor(() => expect(drift()!.contains(document.activeElement)).toBe(true));
    await tick();
    expect([screen.getAllByRole("alertdialog").length, run.mock.calls.length]).toEqual([1, 0]);
  });

  it("a redeploy refusal reaching the capability cache before the render sends nothing and opens no drift dialog (closing verify V3)", async () => {
    const { stack, run, dialog } = await open(true);
    setStack.client!.setQueryData(queryKeys.stack(stack.id), drifted(stack));
    // Same tick: the cache holds the refusal while the rendered button still shows the earlier availability.
    setStack.client!.setQueryData(capabilityQueryKey("redeployStack", { kind: "stack", id: stack.id }), { available: false });
    fireEvent.click(within(dialog).getByRole("button", { name: /^Pull & Redeploy$/ }));
    await tick();
    expect([screen.queryAllByRole("alertdialog").length, run.mock.calls.length]).toEqual([0, 0]);
  });

  it("Escape after the opener became disabled keeps focus in the stack header (closing verify V2)", async () => {
    const { stack } = await open();
    act(() => setStack.current!({ ...stack, busyActionId: "other-run" }));
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await waitFor(() => expect(document.activeElement?.tagName).toBe("HEADER"));
  });

  it.each([["busy", { busyActionId: "other-run" }], ["stale", { inventory: { stale: true } }]] as const)("sends nothing when the stack cache turned %s before the render (closing review C4)", async (_, patch) => {
    const { stack, run, dialog } = await open();
    setStack.client!.setQueryData(queryKeys.stack(stack.id), { ...stack, ...patch });
    await userEvent.click(within(dialog).getByRole("button", { name: /^Pull & Redeploy$/ }));
    await tick();
    expect(run).not.toHaveBeenCalled();
  });

  it("sends nothing when another stack is shown while it is open", async () => {
    const { adapter, run, dialog } = await open();
    const raw = renderStackDetail(await adapter.getStack("home"), "de");
    act(() => setStack.current!({ ...raw, services: raw.services.map(current) } as StackDetail));
    await userEvent.click(within(dialog).getByRole("button", { name: /^Pull & Redeploy$/ }));
    await tick();
    expect(run).not.toHaveBeenCalled();
  });
});

const tick = () => new Promise((resolve) => setTimeout(resolve, 20));
