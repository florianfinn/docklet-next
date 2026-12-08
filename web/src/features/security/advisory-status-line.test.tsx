// Source: docklet-next/issues/812
// Revision: 3141b24b01cae3b0ca23ea0a12e9f2d32163f353
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original #812 regressions: one inventory source for the occurrence status line, separator, proof and refusal placement, grouped stack actions.

import { screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { advisoryKey, type AdvisoryRead } from "@/data/vulnerability-advisory";
import { decodeAdvisory } from "@/data/http/vulnerability-advisory";
import { decodeCandidates } from "@/data/http/vulnerability-candidates";
import fixture from "@/data/http/testdata/vulnerability-candidates.json";
import advisoryFixture from "@/data/http/testdata/vulnerability-advisory.json";
import type { CandidateResult } from "@/data/vulnerability-candidates";
import type { ContainerInfo, Stack } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { AdvisoryContent } from "./AdvisoryContent";

afterEach(() => { setAppLocale("de"); localStorage.clear(); });

type Consumer = { id: string; name: string; state: string; projectId?: string; project?: string; service?: string };
async function setup({ inventoryUpdate, consumers = [{ id: "consumer", name: "Example consumer", state: "running" }] }: { inventoryUpdate: boolean; consumers?: Consumer[] }) {
  setAppLocale("en-US");
  const adapter = createDemoAdapter(), data = decodeCandidates(fixture), result = data.results[0]!;
  result.proof!.completedAt = new Date().toISOString();
  // Unverified by default, so the update state shows; a test sets "closes" to verify.
  result.verdicts[0]!.verdict = "unknown";
  const detail = decodeAdvisory(advisoryFixture, "CVE-2099-0001"), o = detail.occurrences[1]!;
  // The advisory's own update data claims an update; the inventory decides what the card shows.
  Object.assign(o, { vulnerabilityId: "CVE-2026-1234", imageId: result.consumer.imageId, pkgName: "example", installedVersion: "1.0", class: "os-pkgs", type: "alpine", containers: consumers, updates: consumers.map((c) => ({ containerId: c.id, state: "available", version: "2.0" })) });
  detail.occurrences = [o]; detail.advisory!.vulnerabilityId = o.vulnerabilityId;
  const read: AdvisoryRead = { key: advisoryKey(o.vulnerabilityId), hosts: [{ hostId: "example", detail }] };
  const update = inventoryUpdate
    ? { state: "rebuild" as const, current: { repository: "example/app", tag: "1" }, latest: { repository: "example/app", tag: "1" }, checkedAt: "2026-12-08T00:00:00Z", registry: "example.com" }
    : { state: "unchecked" as const, current: { repository: "example/app", tag: "1" } };
  const base = (await adapter.listContainers())[0]!;
  const containers: ContainerInfo[] = consumers.map((c) => ({ ...base, id: `example~${c.id}`, name: c.name, hostId: "example", update }));
  const stackBase = (await adapter.listStacks())[0]!;
  const stacks: Stack[] = [{ ...stackBase, id: "example~project", hostId: "example", services: stackBase.services.map((s) => ({ ...s, update })) }];
  adapter.listContainers = async () => containers; adapter.listStacks = async () => stacks;
  adapter.getVulnerabilityCandidates = vi.fn(async () => structuredClone(data));
  adapter.getCapability = vi.fn(async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true }));
  adapter.checkStackUpdates = vi.fn(async () => ({ hasUpdate: false }));
  adapter.checkContainerUpdate = vi.fn(async () => ({ hasUpdate: false }));
  const show = () => renderWithApp(<AdvisoryContent data={read} hosts={new Map()} onRetry={() => {}} />, adapter);
  return { adapter, result, show };
}
const statusLines = () => [...document.querySelectorAll<HTMLElement>("[data-candidate-status]")];

it.each([false, true])("takes the status text from the inventory like the action (inventory update=%s)", async (known) => {
  const f = await setup({ inventoryUpdate: known });
  f.show();
  await screen.findByText("Introduces");
  await waitFor(() => expect(statusLines()[0]!.querySelector("[data-update-state]")?.textContent).toBe(known ? "Update available" : "Update status unknown"));
  expect(screen.queryByText(/Update available: 2\.0/) === null).toBe(true);
  if (known) expect(await screen.findByRole("link", { name: "Open update" }) !== null).toBe(true);
  else expect(await screen.findByRole("button", { name: "Check for updates" }) !== null).toBe(true);
});

it("separates update state and candidate state in one line", async () => {
  const f = await setup({ inventoryUpdate: false });
  f.show();
  await screen.findByText("Introduces");
  await waitFor(() => expect(statusLines()[0]?.textContent).toBe("Update status unknown·Not checked yet"));
});

it.each(["closes", "failed"] as const)("keeps the candidate proof and refusal inside the status line (%s)", async (state) => {
  const f = await setup({ inventoryUpdate: false });
  if (state === "closes") f.result.verdicts[0]!.verdict = "closes";
  else f.result.state = state as CandidateResult["state"];
  f.show();
  await screen.findByText("Introduces");
  const line = statusLines()[0]!;
  await waitFor(() => expect(line.textContent).toMatch(state === "closes" ? /closes this vulnerability/ : /Candidate check unavailable/));
  // A verified proof replaces the update state; a refusal follows it after the separator.
  expect(!!line.querySelector("[data-update-state]")).toBe(state !== "closes");
});

it("gives a Docklet stack one header and one action row for all its containers", async () => {
  const f = await setup({ inventoryUpdate: false, consumers: [
    { id: "app-1", name: "app-1", state: "running", projectId: "project", project: "Example stack", service: "app" },
    { id: "app-2", name: "app-2", state: "running", projectId: "project", project: "Example stack", service: "app" },
    { id: "solo", name: "solo", state: "running" },
  ] });
  f.show();
  await waitFor(() => expect(document.querySelectorAll("[data-occurrence-workload]").length).toBe(2));
  const [stack, solo] = [...document.querySelectorAll<HTMLElement>("[data-occurrence-workload]")];
  expect([stack!.dataset.occurrenceWorkload, solo!.dataset.occurrenceWorkload]).toEqual(["stack", "container"]);
  expect(stack!.querySelectorAll('a[data-workload="stack"]').length).toBe(1);
  expect([...stack!.querySelectorAll('a[data-workload="container"]')].map((a) => a.textContent)).toEqual(["app-1", "app-2"]);
  expect(within(stack!).getAllByRole("button", { name: "Check for updates" }).length).toBe(1);
  expect(within(solo!).getAllByRole("button", { name: "Check for updates" }).length).toBe(1);
  expect(stack!.querySelectorAll("[data-candidate-status]").length).toBe(2);
});
