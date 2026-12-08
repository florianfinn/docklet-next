// Source: docklet-next/issues/809
// Revision: e153cf3ba6f6c43314e46b4db7f2e134821e6d03
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original advisory route, workload and inventory action regressions.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { decodeAdvisory } from "@/data/http/vulnerability-advisory";
import fixture from "@/data/http/testdata/vulnerability-advisory.json";
import { advisoryKey } from "@/data/vulnerability-advisory";
import { renderRoutes, renderWithApp } from "@/test/render";
import SecurityPage from "./SecurityPage";
import VulnerabilityPage from "./VulnerabilityPage";
import { AdvisoryOccurrence } from "./AdvisoryOccurrence";

vi.mock("@/shared/hooks/use-fit-view", () => ({ useFitView: () => ({ view: "table", ref: () => {} }) }));
afterEach(() => setAppLocale("de"));
const key = advisoryKey("CVE-2099-0001");

it.each(["sheet", "page"])("navigates from the %s to the host-image Findings scope", async (entry) => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter(), detail = decodeAdvisory(fixture, "CVE-2099-0001");
  adapter.getVulnerabilityAdvisory = async () => ({ key, hosts: [{ hostId: "direct", detail }] });
  adapter.listHosts = async () => [];
  adapter.listStacks = async () => []; adapter.listContainers = async () => [];
  adapter.getSecurity = async () => ({ enabled: true, schedule: { mode: "manual" }, images: [], history: [], findings: [] });
  const result = renderRoutes([{ path: "/security", element: <SecurityPage /> }, { path: "/security/vulnerabilities/:key", element: <VulnerabilityPage /> }], [entry === "sheet" ? `/security?tab=findings&finding=${key}` : `/security/vulnerabilities/${key}`], adapter);
  await screen.findByText("Example advisory");
  const occurrence = result.container.ownerDocument.querySelector<HTMLElement>("[data-occurrence]")!;
  const image = within(occurrence).getByRole("link", { name: "example.com/app:1" });
  expect(image.getAttribute("href")).toBe("/security?tab=findings&scope=image%3Adirect%7Eimage");
  await userEvent.click(image);
  await waitFor(() => expect(result.router.state.location.search).toBe("?tab=findings&scope=image%3Adirect%7Eimage"));
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true));
});

it.each(["0", "direct", "edge"])("uses scoped stack/container chips and the inventory action gates on %s", async (host) => {
  setAppLocale("en-US");
  for (const kind of ["stack", "container", "foreign"] as const) {
    const adapter = createDemoAdapter(), o = decodeAdvisory(fixture, "CVE-2099-0001").occurrences[0]!;
    o.containers = [{ id: "consumer", name: "Consumer", state: "running", ...(kind === "stack" ? { projectId: "project", project: "Project", service: "app" } : kind === "foreign" ? { project: "Foreign", service: "app" } : {}) }];
    const stack = { ...(await adapter.listStacks())[0]!, id: `${host}~project`, hostId: host };
    stack.services = stack.services.map((s) => ({ ...s, update: { state: "unchecked", current: { repository: "example/app", tag: "1" } } }));
    const container = { ...(await adapter.listContainers())[0]!, id: `${host}~consumer`, hostId: host, update: { state: "unchecked" as const, current: { repository: "example/app", tag: "1" } } };
    adapter.listStacks = async () => [stack]; adapter.listContainers = async () => [container];
    const cap = vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ operationId, resourceRef: resourceRef!, available: true }));
    adapter.checkStackUpdates = vi.fn(async () => ({ hasUpdate: false }));
    adapter.checkContainerUpdate = vi.fn(async () => ({ hasUpdate: false }));
    const result = renderWithApp(<AdvisoryOccurrence hostId={host} occurrence={o} selected={false} />, adapter);
    expect(result.container.querySelector('[data-workload="container"]')?.getAttribute("href")).toBe(`/containers/${host}~consumer`);
    expect(result.container.querySelector('[data-workload="stack"]')?.getAttribute("href") ?? null).toBe(kind === "stack" ? `/stacks/${host}~project` : null);
    if (kind === "foreign") {
      expect(screen.queryByRole("button", { name: "Check for updates" }) === null).toBe(true);
      expect(screen.getByRole("link", { name: "Open container" }).getAttribute("href")).toBe(`/containers/${host}~consumer`);
      expect(result.container.textContent).toContain("Foreign · app");
      expect(result.container.textContent).toContain("not managed by Docklet");
    } else {
      const button = screen.getByRole("button", { name: "Check for updates" });
      await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
      await userEvent.click(button);
      await waitFor(() => expect(kind === "stack" ? adapter.checkStackUpdates : adapter.checkContainerUpdate).toHaveBeenCalledWith(`${host}~${kind === "stack" ? "project" : "consumer"}`));
      expect(kind === "stack" ? adapter.checkContainerUpdate : adapter.checkStackUpdates).not.toHaveBeenCalled();
      expect(cap.mock.calls.some(([op, ref]) => op === (kind === "stack" ? "checkUpdates" : "installContainerUpdate") && ref?.id === `${host}~${kind === "stack" ? "project" : "consumer"}`)).toBe(true);
    }
    result.unmount();
  }
});
