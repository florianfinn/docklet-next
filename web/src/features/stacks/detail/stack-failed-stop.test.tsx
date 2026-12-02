// Source: docklet-next/docs/design/stop-acknowledgement.md
// Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original coverage: a failed stack or container offers Stop next to Start (#703).

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { STANDALONE } from "@/data/demo/fixtures/containers";
import type { ContainerInfo, RuntimeCondition, Service, StackDetail } from "@/domain/model";
import { ActionsMenu } from "@/shared/components/action-menu";
import { renderRoutes, renderWithApp } from "@/test/render";
import type { DockletAdapter } from "@/data/adapter";
import ContainerPage from "@/features/containers/ContainerPage";
import { useContainerMenu } from "@/features/containers/container-menu";
import { useStackMenu } from "../overview/stack-menu";
import { StackHeader } from "./StackHeader";

const down = (containerId: string): RuntimeCondition => ({ containerId, condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-01-01T00:00:00Z" });
const failed = (s: Service): Service => ({ ...s, state: "stopped", condition: down(s.containerId ?? "x") });
const clean = (s: Service): Service => ({ ...s, state: "stopped", condition: undefined });

it.each([
  ["failed", failed, true],
  ["cleanly stopped", clean, false],
])("A8 a %s stack header offers stop next to start", async (_name, member, offered) => {
  const adapter = createDemoAdapter();
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  renderWithApp(<StackHeader stack={{ ...stack, services: stack.services.map(member) }} host={undefined} />, adapter);
  expect(screen.getByRole("button", { name: "Starten" }) !== null).toBe(true);
  // The mode-named Stop and its menu appear for a failed stack once the stop mode is read.
  if (offered) await screen.findByRole("button", { name: "Herunterfahren" });
  expect(screen.queryByRole("button", { name: "Weitere Stopp-Optionen" }) !== null).toBe(offered);
});

function StackMenuFixture({ stack }: { stack: StackDetail }) {
  return <ActionsMenu groups={useStackMenu(stack, false)} label="Actions" />;
}

it.each([
  ["failed", failed, true],
  ["cleanly stopped", clean, false],
])("A8 a %s stack row menu offers stop next to start", async (_name, member, offered) => {
  const adapter = createDemoAdapter();
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  adapter.getStackStopMode = async () => "stop";
  const run = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("stop-run");
  renderWithApp(<StackMenuFixture stack={{ ...stack, services: stack.services.map(member) }} />, adapter);
  await userEvent.click(screen.getByRole("button", { name: "Actions" }));
  expect((await screen.findByRole("menuitem", { name: "Starten" })) !== null).toBe(true);
  const stop = screen.queryByRole("menuitem", { name: "Stoppen" });
  expect(stop !== null).toBe(offered);
  if (!stop) return;
  await userEvent.click(stop);
  await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith(stack.id, "stop"));
});

const standalone: ContainerInfo = { ...STANDALONE.find((item) => item.origin === "standalone")!, id: "0~crashed", hostId: "0", state: "stopped" };

function ContainerMenuFixture({ c }: { c: ContainerInfo }) {
  const groups = useContainerMenu(c, { onOpen: () => {}, onEdit: () => {} }, false);
  return <>{groups.flat().map((action) => <button key={action.id}>{action.label}</button>)}</>;
}

it.each([
  ["failed", { ...standalone, condition: down("0~crashed") }, true],
  ["cleanly stopped", standalone, false],
])("A8 a %s container menu offers stop next to start", (_name, c, offered) => {
  renderWithApp(<ContainerMenuFixture c={c} />);
  expect(screen.getByRole("button", { name: "Starten" }) !== null).toBe(true);
  expect(screen.queryByRole("button", { name: "Stoppen" }) !== null).toBe(offered);
});

it.each([
  ["failed", { ...standalone, condition: down("0~crashed") }, true],
  ["cleanly stopped", standalone, false],
])("A8 a %s container page offers stop next to start", async (_name, c, offered) => {
  const inner = createDemoAdapter();
  const run = vi.fn(async () => "stop-run");
  const adapter: DockletAdapter = {
    ...inner,
    listHosts: async () => [{ ...(await inner.listHosts())[0]!, id: "0", name: "Example" }],
    listContainers: async () => [c],
    getCapability: async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true }),
    runContainerCommand: run,
  };
  renderRoutes([{ path: "/containers/:containerId", element: <ContainerPage /> }], ["/containers/0~crashed"], adapter);
  expect((await screen.findByRole("button", { name: "Starten" })) !== null).toBe(true);
  const stop = screen.queryByRole("button", { name: "Stoppen" });
  expect(stop !== null).toBe(offered);
  if (!stop) return;
  await userEvent.click(stop);
  await waitFor(() => expect(run).toHaveBeenCalledExactlyOnceWith("0~crashed", "stop"));
});
