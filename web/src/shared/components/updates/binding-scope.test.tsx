// Source: docklet-next/issues/594
// Revision: 6e3c477e97192029f67bcf924da27b3b3849bbd8
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original review regression proofs: binding scope against the selection, no predicted refusal, repeatable checks. Header decision through the shared refusal reason.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { envelope, response } from "@/data/http/runtime-commands.test-support";
import { AdapterOutcomeError } from "@/data/capability";
import { renderWithApp } from "@/test/render";
import { StackUpdateDialog } from "./stack-update-dialog";
import { CheckUpdatesButton } from "./check-updates-button";
import { StackUpdateIndicator } from "./update-indicator";
import { StackUpdatePanel } from "./update-panel";
import { StackBindingNotice, useStackEligibility, useStackUpdateBlock } from "./stack-binding-notice";

const de = catalogs.de;

async function stackFixture(bound: "app" | "db" | "variable") {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  const demo = createDemoAdapter(), host = (await demo.listHosts())[0]!;
  host.id = "direct"; host.componentVersion = { ...host.componentVersion, agentContractVersion: 23 } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  const detail = await demo.getStack((await demo.listStacks())[0]!.id), template = detail.services[0]!;
  const current = { state: "current", current: { tag: "1.0.0" }, checkedAt: "2026-11-24T00:00:00Z", registry: "registry.example.com" } as unknown as typeof template.update;
  const version = { state: "version", current: { tag: "1.0.0" }, latest: { tag: "1.1.0" }, level: "minor", checkedAt: "2026-11-24T00:00:00Z", registry: "registry.example.com" } as unknown as typeof template.update;
  // app is built locally without an update; db has a pending image update.
  detail.id = "direct~project"; detail.services = [{ ...template, name: "app", update: current }, { ...template, name: "db", update: version }];
  if (bound === "variable") detail.compose = "services:\n  app:\n    build: .\n  db:\n    image: registry.example.com/db:${DB_IMAGE}\n";
  f.adapter.getStack = async () => detail;
  f.state.hold = (path) => path.endsWith("/update-eligibility") ? Promise.resolve(envelope({ services: [
    { service: "app", eligible: bound === "db", ...(bound !== "db" ? { binding: { scope: "service", service: "app", reason: "build-service" } } : {}) },
    { service: "db", eligible: bound === "app", ...(bound === "db" ? { binding: { scope: "service", service: "db", reason: "digest-pinned" } } : bound === "variable" ? { binding: { scope: "service", service: "db", reason: "variable-reference", variable: "DB_IMAGE", shape: "tag", path: ".env" } } : {}) }] })) : undefined;
  return f;
}

it("offers the whole-stack update when only a service without an update has a binding", async () => {
  const f = await stackFixture("app");
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await waitFor(() => expect(f.calls.some((call) => call.path.endsWith("/update-eligibility"))).toBe(true));
  await waitFor(() => expect(dialog.getByRole("button", { name: de.common.stackUpdates.update }).hasAttribute("disabled")).toBe(false));
  // A service without an update is not explained; the update of its peer stays offered.
  expect(dialog.queryAllByRole("status").some((node) => node.textContent?.includes("app:") === true)).toBe(false);
});

it("explains a variable-bound update as an instruction and leads to the service's own env-write action", async () => {
  const f = await stackFixture("variable");
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  const hint = await dialog.findByText(de.common.stackUpdates.manualVariableFile.replace("{version}", "1.1.0").replace("{variable}", "DB_IMAGE").replace("{file}", ".env").replace("{value}", "1.1.0"));
  // The binding refuses the whole stack, so its instruction is a marked blocker that names the service.
  const notice = hint.closest("[data-slot=alert]");
  expect(notice?.querySelector("[data-slot=alert-title]")?.textContent).toBe("1 Update ist durch eine Variable blockiert");
  expect(notice?.textContent?.includes("db")).toBe(true);
  const allowName = de.common.stackUpdates.envWriteAllow.replace("{variable}", "DB_IMAGE").replace("{file}", ".env");
  // The whole stack cannot prove the variable's users; the draft lives with the selected service.
  expect(dialog.queryByRole("button", { name: allowName }) === null).toBe(true);
  // The build service without an update gets no refusal text.
  expect(dialog.queryAllByRole("status").some((node) => node.textContent?.includes("app:") === true)).toBe(false);
  await userEvent.click(dialog.getByRole("button", { name: de.common.stackUpdates.reviewService.replace("{service}", "db") }));
  await dialog.findByRole("button", { name: allowName });
  expect(dialog.queryByRole("button", { name: de.common.stackUpdates.reviewService.replace("{service}", "db") }) === null).toBe(true);
});

it("offers the approval instead of a deploy while a variable refuses the update and the baseline is missing", async () => {
  const f = await stackFixture("variable");
  f.state.baseline = { ...f.state.baseline, available: false, code: "update.baseline-unavailable" };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const t = de.common.stackUpdates, reason = de.images.errors["update_baseline-unavailable"];
  const dialog = within(await screen.findByRole("dialog"));
  const review = await dialog.findByRole("button", { name: t.reviewService.replace("{service}", "db") });
  // A deploy would not lift the variable, so neither its button nor its reason is shown.
  expect(dialog.queryByRole("button", { name: t.deployNow }) === null).toBe(true);
  expect(dialog.queryByText(reason) === null).toBe(true);
  await userEvent.click(review);
  await dialog.findByRole("button", { name: t.envWriteAllow.replace("{variable}", "DB_IMAGE").replace("{file}", ".env") });
  expect(dialog.queryByRole("button", { name: t.deployNow }) === null).toBe(true);
});

it("names services sharing one variable in a single instruction", async () => {
  const f = await stackFixture("variable");
  const detail = await f.adapter.getStack("direct~project"), db = detail.services[1]!;
  detail.services = [db, { ...db, name: "worker" }];
  const binding = { scope: "service", reason: "variable-reference", variable: "DB_IMAGE", shape: "tag", path: ".env" };
  f.state.hold = (path) => path.endsWith("/update-eligibility") ? Promise.resolve(envelope({ services: ["db", "worker"].map(service => ({ service, eligible: false, binding: { ...binding, service } })) })) : undefined;
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await dialog.findByText("db, worker");
  expect(dialog.getAllByText(/Setze DB_IMAGE in \.env/)).toHaveLength(1);
  expect(dialog.queryByText("2 Updates sind durch Variablen blockiert") !== null).toBe(true);
});

it("names the refusing variable in the hover card, read only once the card opens", async () => {
  const f = await stackFixture("variable"), stack = await f.adapter.getStack("direct~project");
  renderWithApp(<StackUpdateIndicator stackId={stack.id} name={stack.name} services={stack.services} actions={{ onUpdate: () => {} }} />, f.adapter);
  expect(f.calls.some((call) => call.path.endsWith("/update-eligibility") || call.path.endsWith("/capabilities"))).toBe(false);
  await userEvent.click(screen.getByRole("button"));
  const card = within(await screen.findByRole("dialog"));
  await card.findByText("1 Update ist durch eine Variable blockiert");
  expect(card.queryByText("DB_IMAGE") !== null).toBe(true);
  // The build service without an update is no blocker, and the action promises no start.
  expect(card.queryAllByText(/app:/).length).toBe(0);
  expect(card.queryByRole("button", { name: de.common.updates.actionReviewUpdates }) !== null).toBe(true);
});

it("keeps the pending update's colour in the hover card header beside a failed check", async () => {
  const f = await stackFixture("app"), stack = await f.adapter.getStack("direct~project"), db = stack.services[1]!;
  const failed = { ...db, name: "failed", update: { state: "error" as const, current: db.image, checkedAt: "2026-11-24T00:00:00Z", message: "" } };
  const view = renderWithApp(<StackUpdatePanel services={[db, failed]} />, f.adapter);
  expect(view.container.querySelector(".tone-surface")?.getAttribute("data-tone")).toBe("warn");
});

it("offers the service shortcut only once the picker lists the service", async () => {
  const f = await stackFixture("variable");
  const read = f.adapter.getStack;
  let release!: () => void;
  const held = new Promise<void>((resolve) => { release = resolve; });
  f.adapter.getStack = async (id) => { await held; return read(id); };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  const shortcut = de.common.stackUpdates.reviewService.replace("{service}", "db");
  // Eligibility arrives first; with an unknown update set the db binding is explained without a shortcut.
  await dialog.findByText((_, node) => node?.getAttribute("role") === "status" && node.textContent?.includes("db:") === true);
  expect(dialog.queryByRole("button", { name: shortcut }) === null).toBe(true);
  release();
  await dialog.findByRole("button", { name: shortcut });
});

it("keeps the refusal of a selected service without an update next to one rebuild action", async () => {
  const f = await stackFixture("app");
  renderWithApp(<StackUpdateDialog stackId="direct~project" services={["app"]} onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await dialog.findByText(spanWith(de.images.errors["binding_build-service"].replace("{service}", "app")));
  expect(dialog.getByRole("button", { name: de.common.stackUpdates.update }).hasAttribute("disabled")).toBe(true);
});

const tag = (name: string, pending: boolean) => ({ name, update: { state: pending ? "version" : "current", current: { tag: "1.0.0" }, ...(pending ? { latest: { tag: "1.1.0" }, level: "minor" } : {}), checkedAt: "2026-11-24T00:00:00Z", registry: "registry.example.com" } });
const spanWith = (text: string) => (_: string, node: Element | null) => node?.tagName === "SPAN" && node.textContent?.includes(text) === true;

it("keeps one rebuild action when Install returns a build refusal", async () => {
  const f = await stackFixture("app");
  const detail = await f.adapter.getStack("direct~project");
  detail.hasBuildDirective = true;
  f.adapter.getStack = async () => detail;
  const eligibility = f.state.hold!;
  f.state.hold = (path, init) => init.method === "POST" && path.endsWith("/update")
    ? Promise.resolve(response({ success: false, error: { code: "update.image-binding-unsupported", message: "refused", binding: { scope: "service", service: "app", reason: "build-service" } } }, 409))
    : eligibility(path, init);
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  const install = dialog.getByRole("button", { name: de.common.stackUpdates.update });
  await waitFor(() => expect(install.hasAttribute("disabled")).toBe(false));
  expect(dialog.getAllByRole("button", { name: de.stacks.rebuild.action }).length).toBe(1);
  await userEvent.click(install);
  await dialog.findByText(spanWith(de.images.errors["binding_build-service"].replace("{service}", "app")));
  expect(dialog.getAllByRole("button", { name: de.stacks.rebuild.action }).length).toBe(1);
});

it("shows one rebuild action for several build refusals", async () => {
  const f = await stackFixture("app");
  const detail = await f.adapter.getStack("direct~project");
  detail.hasBuildDirective = true;
  detail.services = [tag("app", true), tag("worker", true)].map((row) => ({ ...detail.services[0]!, ...row })) as typeof detail.services;
  f.adapter.getStack = async () => detail;
  f.state.hold = (path) => path.endsWith("/update-eligibility") ? Promise.resolve(envelope({ services: ["app", "worker"].map((service) => ({ service, eligible: false, binding: { scope: "service", service, reason: "build-service" } })) })) : undefined;
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await dialog.findByText(spanWith(de.images.errors["binding_build-service"].replace("{service}", "worker")));
  expect(dialog.getAllByRole("button", { name: de.stacks.rebuild.action }).length).toBe(1);
});

it("refuses the whole-stack update when a service with an update has a binding", async () => {
  const f = await stackFixture("db");
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  const refusal = de.images.errors["binding_digest-pinned"].replace("{service}", "db");
  await dialog.findByText((_, node) => node?.tagName === "SPAN" && node.textContent?.includes(refusal) === true);
  expect(dialog.getByRole("button", { name: de.common.stackUpdates.update }).hasAttribute("disabled")).toBe(true);
});

// The header hides its whole-stack update action when a service with an update is refused.
function HeaderDecision() {
  const e = useStackEligibility("direct~project"), block = useStackUpdateBlock("direct~project");
  return <p>{e.checking || !e.isSuccess || !e.updatable ? "checking" : block.reason("*") ? "blocked" : "offered"}</p>;
}
it.each([["app", "offered"], ["db", "blocked"]] as const)("header decision with a binding on %s is %s", async (bound, decision) => {
  const f = await stackFixture(bound);
  renderWithApp(<HeaderDecision />, f.adapter);
  const shown = await screen.findByText(/^(offered|blocked)$/);
  expect(shown.textContent).toBe(decision);
});

it("keeps a manual check usable after an unknown outcome and says it did not finish", async () => {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  let calls = 0;
  const check = async () => { calls++; if (calls === 1) throw new AdapterOutcomeError({ kind: "error", code: "runtime.admission-unknown" }); return { hasUpdate: false }; };
  renderWithApp(<CheckUpdatesButton owner="example" check={check} />, f.adapter);
  const button = await screen.findByRole("button", { name: de.containers.updateCheck.check });
  await userEvent.click(button);
  await screen.findByText(de.containers.updateCheck.unfinished);
  expect(button.hasAttribute("disabled")).toBe(false);
  await userEvent.click(button);
  await waitFor(() => expect(calls).toBe(2));
});

// A prediction belongs to the current successful read only.
it("drops a predicted refusal when the eligibility refetch fails", async () => {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  const host = (await createDemoAdapter().listHosts())[0]!;
  host.id = "direct"; host.componentVersion = { ...host.componentVersion, agentContractVersion: 23 } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  let failed = false;
  f.adapter.getUpdateEligibility = async () => { if (failed) throw new Error("failed read"); return { project: { scope: "project", reason: "unparsable" }, services: [] }; };
  function Probe() {
    const e = useStackEligibility("direct~project");
    const block = useStackUpdateBlock("direct~project");
    return <><p>{e.isError ? "failed" : e.isSuccess ? "ready" : "pending"}</p><p>{block.reason("*") ? "blocked" : "offered"}</p><button onClick={() => { failed = true; void e.refetch(); }}>refetch</button><StackBindingNotice stackId="direct~project" /></>;
  }
  renderWithApp(<Probe />, f.adapter);
  await screen.findByText("ready");
  expect(screen.getByText("blocked").textContent).toBe("blocked");
  await userEvent.click(screen.getByRole("button", { name: "refetch" }));
  await screen.findByText("failed");
  expect(screen.queryByText("blocked") === null).toBe(true);
  expect(screen.queryByRole("status") === null).toBe(true);
});
