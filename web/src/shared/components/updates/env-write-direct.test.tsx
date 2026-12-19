// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 direct env-write switch proofs through the real HTTP adapter and decoders.

import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { useState } from "react";
import { setAppLocale } from "@/app/i18n/locale-store";
import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { ENV_WRITE_SNIPPET } from "@/domain/compose/env-write-label";
import type { UpdateInfo } from "@/domain/model";
import { renderRoutes } from "@/test/render";
import { StackBindingNotice } from "./stack-binding-notice";

afterEach(() => {
  cleanup();
  setAppLocale("de");
});

const stackId = "direct~project";
const revision = "a".repeat(64);
const compose = "services:\n  api:\n    image: registry.example.com/app:$TAG\n    labels:\n      - purpose=api\n  worker:\n    image: registry.example.com/worker:$TAG\n    labels:\n      purpose: worker\n";
const en = catalogs["en-US"].common.stackUpdates;
const tagUpdate = (): UpdateInfo => {
  const current = { repository: "registry.example.com/app", tag: "1.0.0" };
  return { state: "version", current, latest: { ...current, tag: "1.1.0" }, level: "minor", checkedAt: "2026-12-14T00:00:00Z", registry: "example" };
};
const refused = (service: string) => ({ service, eligible: false, binding: { service, scope: "service", reason: "variable-reference", variable: "TAG", shape: "tag", path: ".env", sharedWith: [service === "api" ? "worker" : "api"] } });
const json = (body: unknown, status: number) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));

async function directFixture({ contract = 35, savedRevision = revision as string | null, deny = [] as string[], base = compose, reply = () => Promise.resolve(new Response(null, { status: 204 })) } = {}) {
  setAppLocale("en-US");
  const f = updateFixture(["saveStackFiles", "setEnvWrite"]);
  for (const operation of deny) f.state.denied.add(operation);
  await f.adapter.getCurrentUser();
  const demo = createDemoAdapter();
  const host = (await demo.listHosts())[0]!;
  host.id = "direct";
  host.componentVersion = { ...host.componentVersion, agentContractVersion: contract } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  const initial = await demo.getStack("media");
  let stackReads = 0;
  f.adapter.getStack = async () => {
    stackReads++;
    return { ...initial, id: stackId, hostId: "direct", compose: base, services: ["api", "worker"].map(name => ({ ...initial.services[0]!, name, update: tagUpdate() })) };
  };
  const puts: { path: string; body: unknown }[] = [];
  f.state.hold = (path, init) => {
    if (path.endsWith("/update-eligibility")) return json({ success: true, data: { services: [refused("api"), refused("worker")], ...(savedRevision ? { savedRevision } : {}) } }, 200);
    if (path.endsWith("/env-write")) {
      puts.push({ path, body: JSON.parse(String(init.body)) });
      return reply();
    }
    return undefined;
  };
  function Page() {
    const [dirty, setDirty] = useState(false);
    return <>
      <StackBindingNotice stackId={stackId} editorDirty={dirty} />
      <button onClick={() => setDirty(!dirty)}>Toggle draft</button>
    </>;
  }
  const { router } = renderRoutes([{ path: "/stacks/:id", element: <Page /> }], [`/stacks/${stackId}`], f.adapter);
  const proposals: unknown[] = [];
  router.subscribe(state => { if (state.location.state?.envWriteDraft) proposals.push(state.location.state.envWriteDraft); });
  await userEvent.click(await screen.findByRole("button", { name: "2 updates need your approval" }));
  const toggle = screen.getByRole("switch", { name: en.approvalSwitch });
  return { f, toggle, puts, proposals, stackReads: () => stackReads, eligibilityReads: () => f.calls.filter(call => call.path.endsWith("/update-eligibility")).length };
}

// B6.14: 204 saves only through the host route, sends the saved revision and refetches the stack.
it("saves the label directly with the saved revision and refetches the stack", async () => {
  const { toggle, puts, proposals, stackReads, eligibilityReads } = await directFixture();
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  const reads = stackReads(), checks = eligibilityReads();
  await userEvent.click(toggle);
  await waitFor(() => expect(puts.length).toBe(1));
  expect(puts[0]!.path).toBe("/api/environments/direct/projects/project/env-write");
  expect(puts[0]!.body).toEqual({ services: ["api", "worker"], enabled: true, expectedRevision: revision });
  await waitFor(() => expect(stackReads() > reads).toBe(true));
  await waitFor(() => expect(eligibilityReads() > checks).toBe(true));
  expect(proposals.length).toBe(0);
});

// B6.14: 409 shows the conflict text in the row, not the snippet.
it("shows the save conflict text for compose.revision-conflict", async () => {
  const { toggle, puts } = await directFixture({ reply: () => json({ success: false, error: { code: "compose.revision-conflict", message: "x" } }, 409) });
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(toggle);
  const row = within(toggle.closest("li")!);
  expect(await row.findByText(en.envWriteSaveConflict) !== null).toBe(true);
  expect(row.queryByText(ENV_WRITE_SNIPPET, { normalizer: value => value }) === null).toBe(true);
  expect(puts.length).toBe(1);
});

// B6.14: 422 shows the copyable snippet; the server refusal wins over the local splice.
it("shows the copyable snippet for compose.label-edit-unsupported", async () => {
  const { toggle } = await directFixture({ reply: () => json({ success: false, error: { code: "compose.label-edit-unsupported", message: "x" } }, 422) });
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(toggle);
  const row = within(toggle.closest("li")!);
  const status = within(await row.findByRole("status"));
  expect(status.getAllByText(ENV_WRITE_SNIPPET, { normalizer: value => value }).length).toBe(2);
  expect(row.queryByText(en.envWriteSaveConflict) === null).toBe(true);
});

it("sends no request when the local splice refuses the layout", async () => {
  const base = compose.replace("    labels:\n      purpose: worker", "    labels: {purpose: worker}");
  const { toggle, puts } = await directFixture({ base });
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(toggle);
  const status = within(await within(toggle.closest("li")!).findByRole("status"));
  expect(status.getAllByText(ENV_WRITE_SNIPPET, { normalizer: value => value }).length).toBe(2);
  expect(puts.length).toBe(0);
});

// B6.12: an agent below contract 35 keeps the draft flow and receives no PUT.
it("keeps the draft flow for a contract 34 agent", async () => {
  const { toggle, puts, proposals } = await directFixture({ contract: 34 });
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(toggle);
  await waitFor(() => expect(proposals.length).toBe(1));
  expect(puts.length).toBe(0);
});

it("keeps the draft flow when eligibility carries no saved revision", async () => {
  const { toggle, puts, proposals } = await directFixture({ savedRevision: null });
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(toggle);
  await waitFor(() => expect(proposals.length).toBe(1));
  expect(puts.length).toBe(0);
});

// B6.16: the web follows the server descriptor; without setEnvWrite no PUT is sent, without either write the switch is disabled.
it("follows the setEnvWrite descriptor", async () => {
  const draft = await directFixture({ deny: ["setEnvWrite"] });
  await waitFor(() => expect(draft.toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(draft.toggle);
  await waitFor(() => expect(draft.proposals.length).toBe(1));
  expect(draft.puts.length).toBe(0);
  cleanup();
  const none = await directFixture({ deny: ["setEnvWrite", "saveStackFiles"] });
  await waitFor(() => expect(none.f.fetcher.mock.calls.some(([url]) => String(url).includes("/capabilities") && String(url).includes("kind=stack"))).toBe(true));
  await waitFor(() => expect(none.toggle.getAttribute("title")).toBe(catalogs["en-US"].activity.capability.unavailable));
  expect(none.toggle.hasAttribute("disabled")).toBe(true);
  await userEvent.click(none.toggle);
  expect(none.puts.length).toBe(0);
  expect(none.proposals.length).toBe(0);
});

it("disables the direct switch while the editor draft is dirty and says why", async () => {
  const { toggle, puts } = await directFixture();
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  await userEvent.click(screen.getByRole("button", { name: "Toggle draft" }));
  await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(true));
  expect(within(toggle.closest("li")!).getByText(en.envWriteDraftDirty) !== null).toBe(true);
  await userEvent.click(toggle);
  expect(puts.length).toBe(0);
});
