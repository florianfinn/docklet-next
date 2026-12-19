// Source: docklet-next/issues/594
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original regressions: update actions name the concrete binding reason; the dialog and the stack page show it once as a warning.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { AdapterOutcomeError } from "@/data/capability";
import type { ImageBinding } from "@/data/http/update-binding";
import { useImageError } from "@/features/images/use-image-error";
import { renderWithApp } from "@/test/render";
import { StackUpdateDialog } from "./stack-update-dialog";
import { OverviewTab } from "@/features/stacks/detail/OverviewTab";
import { StackHeader } from "@/features/stacks/detail/StackHeader";
import { useStackEligibility, useStackUpdateBlock } from "./stack-binding-notice";

const de = catalogs.de;
const outside: ImageBinding = { scope: "project", reason: "outside-project", path: "/srv/elsewhere/app.env" };

async function refusedStack(binding: { project?: ImageBinding; db?: ImageBinding }, appPending = false) {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  const demo = createDemoAdapter(), host = (await demo.listHosts())[0]!;
  host.id = "direct"; host.componentVersion = { ...host.componentVersion, agentContractVersion: 23 } as NonNullable<typeof host.componentVersion>;
  f.adapter.listHosts = async () => [host];
  const detail = await demo.getStack((await demo.listStacks())[0]!.id), template = detail.services[0]!;
  const current = { state: "current", current: { tag: "1.0.0" }, checkedAt: "2026-11-24T00:00:00Z", registry: "registry.example.com" } as unknown as typeof template.update;
  const version = { state: "version", current: { tag: "1.0.0" }, latest: { tag: "1.1.0" }, level: "minor", checkedAt: "2026-11-24T00:00:00Z", registry: "registry.example.com" } as unknown as typeof template.update;
  detail.id = "direct~project"; detail.services = [{ ...template, name: "app", update: appPending ? version : current }, { ...template, name: "db", update: version }];
  f.adapter.getStack = async () => detail;
  f.adapter.getUpdateEligibility = async () => binding.project ? { project: binding.project, services: [] } : { services: [{ service: "app", eligible: true }, { service: "db", eligible: false, binding: binding.db! }] };
  // The baseline read refuses with the same binding as the eligibility read.
  if (binding.project) f.adapter.getUpdateBaseline = async () => { throw new AdapterOutcomeError({ kind: "error", code: "update.image-binding-unsupported", status: 409, binding: binding.project }); };
  return f;
}

function Reasons() {
  const block = useStackUpdateBlock("direct~project");
  return <><p data-testid="stack">{block.reason("*") ?? "offered"}</p><p data-testid="app">{block.reason("app") ?? "offered"}</p><p data-testid="db">{block.reason("db") ?? "offered"}</p></>;
}

it("names the concrete reason for the whole stack and only for the refused service", async () => {
  const f = await refusedStack({ db: { scope: "service", service: "db", reason: "digest-pinned" } });
  renderWithApp(<Reasons />, f.adapter);
  await waitFor(() => expect(screen.getByTestId("db").textContent?.startsWith("Update nicht angeboten:")).toBe(true));
  expect(screen.getByTestId("stack").textContent).toBe(screen.getByTestId("db").textContent);
  expect(screen.getByTestId("app").textContent).toBe("offered");
});

it("names the outside input for every selection when the project is refused", async () => {
  const f = await refusedStack({ project: outside });
  renderWithApp(<Reasons />, f.adapter);
  await waitFor(() => expect(screen.getByTestId("stack").textContent?.includes("/srv/elsewhere/app.env")).toBe(true));
  expect(screen.getByTestId("app").textContent?.includes("/srv/elsewhere/app.env")).toBe(true);
});

it("shows a project refusal once as a warning, without the generic text or a service selection", async () => {
  const f = await refusedStack({ project: outside });
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await waitFor(() => expect(dialog.queryAllByText(/\/srv\/elsewhere\/app\.env/).length).toBe(1));
  expect(dialog.queryByText(de.containers.updateCheck.generic) === null).toBe(true);
  expect(dialog.queryByRole("combobox") === null).toBe(true);
  expect(dialog.getByRole("button", { name: de.common.stackUpdates.update }).hasAttribute("disabled")).toBe(true);
});

it("formats a binding refusal error with its reason instead of the generic code text", async () => {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  function Probe() {
    const text = useImageError();
    return <p data-testid="text">{text(new AdapterOutcomeError({ kind: "error", code: "update.image-binding-unsupported", status: 409, binding: outside }))}</p>;
  }
  renderWithApp(<Probe />, f.adapter);
  const text = (await screen.findByTestId("text")).textContent ?? "";
  expect(text.includes("/srv/elsewhere/app.env")).toBe(true);
  expect(text === de.containers.updateCheck.generic).toBe(false);
});

// Review R1-08: the whole-stack action follows the dialog's rule; the eligible service keeps its own action.
it("refuses the whole stack when one of two pending services is refused", async () => {
  const f = await refusedStack({ db: { scope: "service", service: "db", reason: "digest-pinned" } }, true);
  renderWithApp(<Reasons />, f.adapter);
  await waitFor(() => expect(screen.getByTestId("stack").textContent?.startsWith("Update nicht angeboten:")).toBe(true));
  expect(screen.getByTestId("app").textContent).toBe("offered");
});

// Review R1-09: a refusal returned by the submit shows one warning, not a second error line.
it("shows a submit refusal once", async () => {
  const f = await refusedStack({ db: { scope: "service", service: "db", reason: "digest-pinned" } }, true);
  const refusal: ImageBinding = { scope: "service", service: "app", reason: "variable-reference", variable: "APP_TAG" };
  f.adapter.installStackUpdates = async () => { throw new AdapterOutcomeError({ kind: "error", code: "update.image-binding-unsupported", status: 409, binding: refusal }); };
  renderWithApp(<StackUpdateDialog stackId="direct~project" services={["app"]} onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  const button = dialog.getByRole("button", { name: de.common.stackUpdates.update });
  await waitFor(() => expect(button.hasAttribute("disabled")).toBe(false));
  await userEvent.click(button);
  await waitFor(() => expect(dialog.queryAllByText(/APP_TAG/).length).toBe(1));
  expect(dialog.queryByRole("alert")?.textContent?.includes("APP_TAG") === true).toBe(false);
});

// Review R2-03: a baseline refusal that differs from the eligibility read stays visible.
it("keeps a differing baseline refusal visible", async () => {
  const f = await refusedStack({ project: outside });
  const newer: ImageBinding = { scope: "project", reason: "outside-project", path: "/srv/elsewhere/newer.env" };
  f.adapter.getUpdateBaseline = async () => { throw new AdapterOutcomeError({ kind: "error", code: "update.image-binding-unsupported", status: 409, binding: newer }); };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const dialog = within(await screen.findByRole("dialog"));
  await waitFor(() => expect(dialog.queryAllByText(/\/srv\/elsewhere\/newer\.env/).length).toBe(1));
  expect(dialog.queryAllByText(/\/srv\/elsewhere\/app\.env/).length).toBe(1);
});

// Sandbox PR #774: the stack page shows a project refusal once, in the header notice.
// The overview's update panel withholds its button without repeating the reason, and
// the policy card does not add the generic text of the baseline refusal, which the
// real baseline read returns without the binding, also before the support read settles.
it("shows a project refusal once on the stack page", async () => {
  const f = await refusedStack({ project: outside }, true);
  let baselineRead = false, settle: () => void = () => {};
  f.adapter.getUpdateBaseline = async () => { baselineRead = true; throw new AdapterOutcomeError({ kind: "error", code: "update.image-binding-unsupported", status: 409 }); };
  const eligibility = f.adapter.getUpdateEligibility!;
  f.adapter.getUpdateEligibility = (id) => new Promise((resolve) => { settle = () => resolve(eligibility(id)); });
  const stack = renderStackDetail(await f.adapter.getStack("direct~project"), "de");
  renderWithApp(<><StackHeader stack={stack} host={undefined} /><OverviewTab stack={stack} host={undefined} /></>, f.adapter);
  const generic = () => screen.queryAllByText(/Image-Zuordnung unterstützt/).length;
  // The baseline refusal arrives first; the support read is still pending.
  await waitFor(() => expect(baselineRead).toBe(true));
  await screen.findAllByText(de.stacks.detail.actions.checkingSupport);
  expect(generic()).toBe(0);
  settle();
  await waitFor(() => expect(screen.queryAllByText(/\/srv\/elsewhere\/app\.env/).length).toBe(1));
  expect(generic()).toBe(0);
  expect(screen.queryByRole("button", { name: de.common.updates.actionUpdateStack }) === null).toBe(true);
});

// Sandbox review PR #774: while the support read is pending, the overview names the
// check instead of silently withholding the update.
it("names a pending support check in the overview", async () => {
  const f = await refusedStack({ project: outside }, true);
  f.adapter.getUpdateEligibility = () => new Promise(() => {});
  const stack = renderStackDetail(await f.adapter.getStack("direct~project"), "de");
  renderWithApp(<OverviewTab stack={stack} host={undefined} />, f.adapter);
  expect((await screen.findAllByText(de.stacks.detail.actions.checkingSupport)).length).toBe(1);
});

function SupportReady() {
 const eligibility = useStackEligibility("direct~project");
 return <output>{eligibility.data && eligibility.updatable ? "support-ready" : "waiting"}</output>;
}

it.each(["header", "dialog", "updates"] as const)("keeps the refused version visible through the %s consumer (#840, #858)", async placement => {
 const binding: ImageBinding = { scope: "service", service: "db", reason: "variable-reference", shape: "tag", variable: "V", path: ".env" };
 const f = await refusedStack({ db: binding });
 renderWithApp(<><SupportReady />{placement === "header" ? <StackHeader host={undefined} stack={renderStackDetail(await f.adapter.getStack("direct~project"), "de")} /> : placement === "dialog" ? <StackUpdateDialog stackId="direct~project" onClose={() => {}} /> : <OverviewTab host={undefined} stack={renderStackDetail(await f.adapter.getStack("direct~project"), "de")} />}</>, f.adapter);
 await screen.findByText("support-ready");
 if (placement === "header") {
   const summary = await screen.findByRole("button", { name: "1 Update braucht deine Freigabe" });
   await userEvent.click(summary);
   const row = within(screen.getByRole("switch", { name: de.common.stackUpdates.approvalSwitch }).closest("li")!);
   expect(row.getByText("1.1.0") !== null).toBe(true);
   expect(row.getByText(".env") !== null).toBe(true);
   expect(row.getByText("db") !== null).toBe(true);
 } else if (placement === "dialog") {
   expect(document.body.textContent).toContain("Setze V in .env auf 1.1.0");
 } else {
   expect(screen.queryByRole("button", { name: de.common.updates.actionUpdateStack }) === null).toBe(true);
   expect(document.body.textContent).not.toContain("Setze V in .env auf 1.1.0");
 }
 expect(f.writes()).toHaveLength(0);
});

// shared-image-anchor covers merge keys, aliases to the service and anchored images (S4-R2): the remedy names all of them.
it("names merge keys and aliases in the shared YAML source refusal in both languages", () => {
  for (const text of [catalogs["en-US"].images.errors["binding_shared-image-anchor"], catalogs.de.images.errors["binding_shared-image-anchor"]]) {
    expect(text.includes("<<")).toBe(true);
    expect(/alias/i.test(text)).toBe(true);
  }
});
