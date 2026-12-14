// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original typed eligibility consumer and old-agent capability gate proofs.

import { cleanup, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import { setAppLocale } from "@/app/i18n/locale-store";
import { updateEligibility } from "@/data/http/update-binding";
import type { UpdateInfo } from "@/domain/model";
import { ENV_WRITE_LABEL, ENV_WRITE_SNIPPET } from "@/domain/compose/env-write-label";
import { useComposeDraft } from "@/features/stacks/editor/use-compose-draft";
import { useEnvWriteDraft } from "@/features/stacks/editor/use-env-write-draft";
import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { envelope } from "@/data/http/runtime-commands.test-support";
import { renderRoutes, renderWithApp } from "@/test/render";
import { StackBindingNotice, useStackEligibility } from "./stack-binding-notice";
import { approvalGroups } from "./binding-text";
import { parse } from "yaml";

it("renders the typed service binding before any dialog or write",async()=>{
 const f=updateFixture();await f.adapter.getCurrentUser();
 const host=(await createDemoAdapter().listHosts())[0]!;
 host.id="direct";host.componentVersion={...host.componentVersion,agentContractVersion:23} as NonNullable<typeof host.componentVersion>;
 f.adapter.listHosts=async()=>[host];
 f.state.hold=path=>path.endsWith("/update-eligibility")?Promise.resolve(envelope({services:[{service:"app",eligible:false,binding:{scope:"service",service:"app",reason:"variable-reference",variable:"SERVICE_IMAGE"}}]})):undefined;
 renderWithApp(<StackBindingNotice stackId="direct~project" />,f.adapter);
 await screen.findByText(/SERVICE_IMAGE/);expect(document.body.textContent).toContain("app");expect(f.writes()).toHaveLength(0);
 expect(f.calls.filter(call=>call.path.endsWith("/update-eligibility"))).toHaveLength(1);
});
it("predicts no refusal for a v22 agent and sends no unsupported eligibility command",async()=>{
 const f=updateFixture();await f.adapter.getCurrentUser();const host=(await createDemoAdapter().listHosts())[0]!;
 host.id="direct";host.componentVersion={...host.componentVersion,agentContractVersion:22} as NonNullable<typeof host.componentVersion>;let hostsRead=false;f.adapter.listHosts=async()=>{hostsRead=true;return [host];};
 renderWithApp(<StackBindingNotice stackId="direct~project" />,f.adapter);
 await waitFor(()=>expect(hostsRead).toBe(true));
 await new Promise(resolve=>setTimeout(resolve,100));
 expect(document.body.textContent?.includes(catalogs.de.containers.updateCheck.generic)).toBe(false);
 expect(document.body.textContent?.includes(catalogs.de.containers.updateCheck.notOffered.split(":")[0]!)).toBe(false);
 expect(f.calls.filter(call=>call.path.endsWith("/update-eligibility"))).toHaveLength(0);expect(f.writes()).toHaveLength(0);
});
it.each(["en-US","de"] as const)("%s groups build services with their built-locally reason and the rebuild action (#817)",async locale=>{
 const {setAppLocale}=await import("@/app/i18n/locale-store");setAppLocale(locale);
 const f=updateFixture();await f.adapter.getCurrentUser();
 const host=(await createDemoAdapter().listHosts())[0]!;
 host.id="direct";host.componentVersion={...host.componentVersion,agentContractVersion:31} as NonNullable<typeof host.componentVersion>;
 f.adapter.listHosts=async()=>[host];
 const demo=await createDemoAdapter().getStack("media");f.adapter.getStack=async()=>({...demo,id:"direct~project",hostId:"direct",hasBuildDirective:true});
 f.state.hold=path=>path.endsWith("/update-eligibility")?Promise.resolve(envelope({services:[{service:"app",eligible:false,binding:{scope:"service",service:"app",reason:"build-service"}}]})):undefined;
 renderWithApp(<StackBindingNotice stackId="direct~project" />,f.adapter);
 await screen.findByRole("button",{name:locale==="de"?"Neu bauen und bereitstellen":"Rebuild and deploy"});
 const text=document.body.textContent??"";
 expect(text.includes(locale==="de"?"Update nicht angeboten:":"Update not offered:")).toBe(true);
 expect(text.includes("app")).toBe(true);
 setAppLocale("de");
});

afterEach(() => {
  cleanup();
  setAppLocale("de");
});

const tagUpdate = (tag = "1.1.0"): UpdateInfo => {
  const current = { repository: "registry.example.com/app", tag: "1.0.0" };
  return { state: "version", current, latest: { ...current, tag }, level: "minor", checkedAt: "2026-12-14T00:00:00Z", registry: "example" };
};
function refused(service: string, fields: { variable?: string; shape?: "tag" | "whole"; path?: string; sharedWith?: string[] } = {}) {
  return { service, eligible: false, binding: { service, scope: "service", reason: "variable-reference", variable: "TAG", shape: "tag", path: ".env", ...fields } };
}

it("B1.1 groups decoded rows by variable, file and shape, exposing conflicting targets", () => {
  const rows = [
    refused("api"), refused("worker"), refused("other-file", { path: "release.env" }),
    refused("other-shape", { shape: "whole" }), refused("other-variable", { variable: "OTHER" }),
    refused("current"), refused("rebuild"), refused("drift"),
    { service: "allowed", eligible: true },
  ];
  const services = rows.map(({ service: name }) => ({ name, update: tagUpdate(name === "worker" ? "1.2.0" : undefined) }));
  services.find(s => s.name === "current")!.update = { state: "current", current: tagUpdate().current, checkedAt: "2026-12-14T00:00:00Z", registry: "example" };
  services.find(s => s.name === "rebuild")!.update = {
    ...tagUpdate(), state: "rebuild", latest: tagUpdate().current, checkedAt: "2026-12-14T00:00:00Z", registry: "example",
  };
  services.find(s => s.name === "drift")!.update = { ...tagUpdate(), runningImageRefs: ["registry.example.com/app:1.0.1"] };
  const groups = approvalGroups(updateEligibility({ services: rows }), services);
  expect(groups.map(group => [group.variable, group.path, group.services, [...group.targets]])).toEqual([
    // Users without a pending target stay members (the backend writes for all of them) and make it a conflict (S1 review R1).
    ["TAG", ".env", ["api", "worker", "current", "rebuild", "drift"], ["1.1.0", "1.2.0"]],
    ["TAG", "release.env", ["other-file"], ["1.1.0"]],
    ["TAG", ".env", ["other-shape"], ["registry.example.com/app:1.1.0"]],
    ["OTHER", ".env", ["other-variable"], ["1.1.0"]],
  ]);
});

it("B1.2 includes all ten decoded members despite the capped previews", () => {
  const all = Array.from({ length: 10 }, (_, index) => `service-${index}`);
  const eligibility = updateEligibility({ services: all.map(service =>
    refused(service, { sharedWith: all.filter(name => name !== service).slice(0, 8) })) });
  const groups = approvalGroups(eligibility, all.map(name => ({ name, update: tagUpdate() })));
  expect(groups.map(group => group.services)).toEqual([all]);
});

it("B1.7 a shared variable whose other user has no pending update is a conflict, never half a write", () => {
  const current = { state: "current" as const, current: { repository: "app", tag: "1.0.0" }, checkedAt: "2026-12-01T00:00:00Z", registry: "docker.io" };
  const shared = approvalGroups(updateEligibility({ services: [refused("api"), refused("worker")] }), [{ name: "api", update: tagUpdate() }, { name: "worker", update: current }]);
  expect(shared.map(group => [group.services, group.pending, group.conflict])).toEqual([[["api", "worker"], ["api"], true]]);
  const outsider = approvalGroups(updateEligibility({ services: [refused("api", { sharedWith: ["cron"] })] }), [{ name: "api", update: tagUpdate() }]);
  expect(outsider.map(group => group.conflict)).toEqual([true]);
  const clean = approvalGroups(updateEligibility({ services: [refused("api", { sharedWith: ["worker"] }), refused("worker", { sharedWith: ["api"] })] }), [{ name: "api", update: tagUpdate() }, { name: "worker", update: tagUpdate() }]);
  expect(clean.map(group => [group.pending, group.conflict])).toEqual([[["api", "worker"], false]]);
});

it("B1.5 groups reversed, frozen query rows without sorting or changing their data", () => {
  const eligibility = updateEligibility({ services: [refused("worker"), refused("api")] });
  const before = structuredClone(eligibility);
  for (const row of eligibility.services) {
    Object.freeze(row.binding);
    Object.freeze(row);
  }
  Object.freeze(eligibility.services);
  Object.freeze(eligibility);
  const services = Object.freeze([Object.freeze({ name: "worker", update: Object.freeze(tagUpdate()) }), Object.freeze({ name: "api", update: Object.freeze(tagUpdate()) })]);
  expect(() => approvalGroups(eligibility, services)).not.toThrow();
  expect(eligibility).toEqual(before);
});

const stackId = "direct~project";
const compose = [
  "services:",
  "  api:",
  "    image: registry.example.com/app:$TAG",
  "    labels:",
  "      - purpose=api",
  "  worker:",
  "    image: registry.example.com/worker:$TAG",
  "    labels:",
  "      purpose: worker",
  "",
].join("\n");
const proposed = compose.replace("      - purpose", `      - ${ENV_WRITE_LABEL}=true\n      - purpose`)
  .replace("      purpose: worker", `      ${ENV_WRITE_LABEL}: "true"\n      purpose: worker`);

async function approvalFixture({ base = compose, conflict = false, editorStackId = stackId }: { base?: string; conflict?: boolean; editorStackId?: string } = {}) {
  setAppLocale("en-US");
  const f = updateFixture(["saveStackFiles"]);
  await f.adapter.getCurrentUser();
  const demo = createDemoAdapter();
  const host = (await demo.listHosts())[0]!;
  host.id = "direct";
  host.componentVersion = { ...host.componentVersion, agentContractVersion: 31 } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  const initial = await demo.getStack("media");
  let saved = base, allowed: string[] = [];
  const save = vi.spyOn(f.adapter, "saveStackFiles").mockImplementation(async (_id, next) => {
    saved = next;
    const source = parse(next) as { services: Record<string, { labels?: string[] | Record<string, string> }> };
    allowed = Object.keys(source.services).filter(service => {
      const labels = source.services[service]?.labels;
      return Array.isArray(labels) ? labels.includes(`${ENV_WRITE_LABEL}=true`) : labels?.[ENV_WRITE_LABEL] === "true";
    });
  });
  f.adapter.getStack = async () => ({ ...initial, id: stackId, hostId: "direct", compose: saved, services: ["api", "worker"].map(name => ({
    ...initial.services[0]!, name, update: tagUpdate(conflict && name === "worker" ? "1.2.0" : undefined),
  })) });
  f.state.hold = path => path.endsWith("/update-eligibility") ? Promise.resolve(envelope({
    services: ["api", "worker"].map(service => allowed.includes(service) ? { service, eligible: true } :
      refused(service, { sharedWith: [service === "api" ? "worker" : "api"] })),
  })) : undefined;
  function Page() {
    const eligibility = useStackEligibility(stackId);
    const client = useQueryClient();
    const [seed, setSeed] = useState(base);
    const [generation, setGeneration] = useState(0);
    const draft = useComposeDraft({ compose: seed, env: "", labels: [], hostId: "direct", existing: true });
    const conflict = useEnvWriteDraft({ id: editorStackId, compose: seed }, draft);
    const editor = useLocation().search === "?tab=editor";
    return <>
      <StackBindingNotice stackId={stackId} />
      <output data-testid="draft">{draft.compose}</output>
      <output data-testid="conflict">{String(conflict)}</output>
      <output data-testid="generation">{generation}</output>
      <button onClick={() => draft.setCompose(base + "# local draft\n")}>Edit draft</button>
      <button onClick={() => setSeed(base + "# newer source\n")}>New source</button>
      <button onClick={async () => { await eligibility.refetch(); setGeneration(generation + 1); }}>Refetch</button>
      {editor && <button onClick={async () => {
        await f.adapter.saveStackFiles(stackId, draft.compose, draft.env);
        setSeed(draft.compose);
        draft.markSaved();
        await client.invalidateQueries({ queryKey: ["stack", stackId] });
      }}>Save draft</button>}
    </>;
  }
  const { router } = renderRoutes([{ path: "/stacks/:id", element: <Page /> }], [`/stacks/${stackId}`], f.adapter);
  const proposal = vi.fn();
  router.subscribe(state => {
    if (state.location.state?.envWriteDraft) proposal(state.location.state.envWriteDraft);
  });
  await userEvent.click(await screen.findByRole("button", { name: "2 updates need your approval" }));
  const toggle = screen.getByRole("switch", { name: "Docklet may set this variable" });
  if (!conflict) await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
  return { f, toggle, proposal, save };
}

it("B1.1 disables a conflict switch and keeps the reason, targets, and both services visible", async () => {
  const { toggle, proposal } = await approvalFixture({ conflict: true });
  const row = within(toggle.closest("li")!);
  expect(toggle.hasAttribute("disabled")).toBe(true);
  for (const text of ["api", "worker", "1.1.0", "1.2.0", ".env", "Every service using this variable must take the same new value. Set it by hand or update them together."]) {
    expect(row.getByText(text) !== null).toBe(true);
  }
  await userEvent.click(toggle);
  expect(proposal).not.toHaveBeenCalled();
});

it("hands off one exact unsaved proposal, then drops the saved group and exposes a single-service off switch", async () => {
  const { f, toggle, proposal, save } = await approvalFixture();
  await userEvent.click(toggle);
  expect(proposal).toHaveBeenCalledExactlyOnceWith({ stackId, base: compose, compose: proposed });
  expect(screen.getByTestId("draft").textContent).toBe(proposed);
  expect(save).not.toHaveBeenCalled();
  expect(f.writes()).toHaveLength(0);
  await userEvent.click(screen.getByRole("button", { name: "Save draft" }));
  await screen.findByRole("button", { name: "Variable permissions" });
  expect(screen.queryByRole("button", { name: "2 updates need your approval" }) === null).toBe(true);
  const off = screen.getAllByRole("switch", { name: "Docklet may set its variable" });
  expect(off.map(item => item.getAttribute("aria-checked"))).toEqual(["true", "true"]);
  await userEvent.click(off[0]!);
  const removed = proposed.replace(`      - ${ENV_WRITE_LABEL}=true
`, "");
  expect(proposal).toHaveBeenLastCalledWith({ stackId, base: proposed, compose: removed });
  expect(screen.getByTestId("draft").textContent).toBe(removed);
  expect(save).toHaveBeenCalledOnce();
});

it("B1.3 preserves dirty draft bytes across an eligibility refetch and the real approval toggle", async () => {
  const { toggle, proposal, save } = await approvalFixture();
  await userEvent.click(screen.getByRole("button", { name: "Edit draft" }));
  const edited = compose + "# local draft\n";
  expect(screen.getByTestId("draft").textContent).toBe(edited);
  await userEvent.click(screen.getByRole("button", { name: "Refetch" }));
  await waitFor(() => expect(screen.getByTestId("generation").textContent).toBe("1"));
  expect(screen.getByTestId("draft").textContent).toBe(edited);
  await userEvent.click(toggle);
  expect(proposal).toHaveBeenCalledExactlyOnceWith({ stackId, base: compose, compose: proposed });
  expect(screen.getByTestId("draft").textContent).toBe(edited);
  expect(screen.getByTestId("conflict").textContent).toBe("true");
  expect(save).not.toHaveBeenCalled();
});

it("B1.3 refuses a stale Compose base after an eligibility refetch", async () => {
  const { toggle, save } = await approvalFixture();
  await userEvent.click(screen.getByRole("button", { name: "New source" }));
  await userEvent.click(screen.getByRole("button", { name: "Refetch" }));
  await waitFor(() => expect(screen.getByTestId("generation").textContent).toBe("1"));
  await userEvent.click(toggle);
  expect(screen.getByTestId("draft").textContent).toBe(compose + "# newer source\n");
  expect(screen.getByTestId("conflict").textContent).toBe("true");
  expect(save).not.toHaveBeenCalled();
});

it("B1.3 rejects another stack's proposal even if the Compose bytes match", async () => {
  const { toggle, proposal, save } = await approvalFixture({ editorStackId: "direct~other" });
  await userEvent.click(toggle);
  expect(proposal).toHaveBeenCalledExactlyOnceWith({ stackId, base: compose, compose: proposed });
  expect(screen.getByTestId("draft").textContent).toBe(compose);
  expect(screen.getByTestId("conflict").textContent).toBe("true");
  expect(save).not.toHaveBeenCalled();
});

it("B1.4 shows every manual snippet when the second service cannot be spliced", async () => {
  const base = compose.replace("    labels:\n      purpose: worker", "    labels: {purpose: worker}");
  const { toggle, proposal, save } = await approvalFixture({ base });
  await userEvent.click(toggle);
  expect(proposal).not.toHaveBeenCalled();
  expect(save).not.toHaveBeenCalled();
  expect(screen.getByTestId("draft").textContent).toBe(base);
  const status = within(within(toggle.closest("li")!).getByRole("status"));
  expect(status.getAllByText(ENV_WRITE_SNIPPET, { normalizer: value => value }).length).toBe(2);
  expect(status.getByText(/under service api/) !== null).toBe(true);
  expect(status.getByText(/under service worker/) !== null).toBe(true);
});

it("keeps variable rebuild guidance and unsupported bindings in quiet rows without a switch", async () => {
  setAppLocale("en-US");
  const f = updateFixture();
  await f.adapter.getCurrentUser();
  const demo = createDemoAdapter(), host = (await demo.listHosts())[0]!;
  host.id = "direct";
  host.componentVersion = { ...host.componentVersion, agentContractVersion: 31 } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  const initial = await demo.getStack("media"), update = tagUpdate();
  const services = [
    { ...initial.services[0]!, name: "rebuild", update: { state: "rebuild" as const, current: update.current, latest: update.current, checkedAt: "2026-12-14T00:00:00Z", registry: "example" } },
    { ...initial.services[0]!, name: "external", update },
    { ...initial.services[0]!, name: "current", update: { state: "current" as const, current: update.current, checkedAt: "2026-12-14T00:00:00Z", registry: "example" } },
    { ...initial.services[0]!, name: "drift", update: { ...update, runningImageRefs: ["registry.example.com/app:1.0.1"] } },
  ];
  f.adapter.getStack = async () => ({ ...initial, id: stackId, hostId: "direct", services });
  f.state.hold = path => path.endsWith("/update-eligibility") ? Promise.resolve(envelope({
    services: [
      refused("rebuild"), refused("current", { variable: "CURRENT_TAG" }), refused("drift"),
      { service: "external", eligible: false, binding: { scope: "service", reason: "variable-external", variable: "EXTERNAL_TAG", shape: "tag", service: "external" } },
    ],
  })) : undefined;
  renderWithApp(<StackBindingNotice stackId={stackId} />, f.adapter);
  const copy = catalogs["en-US"].common.stackUpdates;
  await screen.findByText(copy.manualRebuild);
  expect(screen.getByText(/CURRENT_TAG/) !== null).toBe(true);
  expect(screen.getByText(/external/i, { selector: 'p[role="status"]' }) !== null).toBe(true);
  expect(screen.getByText(`drift: ${catalogs["en-US"].stacks.imageDrift.title}`) !== null).toBe(true);
  expect(screen.queryByRole("button", { name: /needs your approval/ }) === null).toBe(true);
  expect(screen.queryByRole("switch") === null).toBe(true);
});
