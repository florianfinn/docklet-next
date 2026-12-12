// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useLocation } from "react-router";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderRoutes } from "@/test/render";
import { useComposeDraft } from "@/features/stacks/editor/use-compose-draft";
import { useEnvWriteDraft } from "@/features/stacks/editor/use-env-write-draft";
import type { StackDetail } from "@/domain/model";
import { EnvWriteAction } from "./env-write-action";
import { BulkUpdateDialog } from "./BulkUpdateDialog";
import { ENV_WRITE_LABEL } from "@/domain/compose/env-write-label";

afterEach(() => { cleanup(); setAppLocale("de"); });
const bound = { scope: "service", service: "app", reason: "variable-reference", variable: "IMAGE", shape: "whole", path: ".env" } as const;
function Editor({ stack }: { stack: Pick<StackDetail, "compose" | "env" | "hostId" | "id" | "filesUnavailable"> }) {
 const draft = useComposeDraft({ compose: stack.compose, env: stack.env, hostId: stack.hostId, labels: [], existing: true });
 const conflict = useEnvWriteDraft(stack, draft);
 return <><output data-testid="conflict">{String(conflict)}</output><output data-testid="draft">{draft.compose}</output><output>{String(draft.dirty)}</output><output>{useLocation().search}</output></>;
}
it.each(["en-US", "de"] as const)("opens an unsaved editor draft without a save in %s", async locale => {
 setAppLocale(locale); const adapter = createDemoAdapter();
 const stack = { ...await adapter.getStack("media"), compose: "services:\n  app:\n    image: ${IMAGE}\n" };
 const save = vi.spyOn(adapter, "saveStackFiles"), close = vi.fn();
 renderRoutes([{ path: "/", element: <EnvWriteAction binding={bound} stack={stack} service="app" close={close} /> }, { path: "/stacks/:id", element: <Editor stack={stack} /> }], ["/"], adapter);
 fireEvent.click(await screen.findByRole("button", { name: locale === "de" ? /Docklet darf/ : /Allow Docklet/ }));
 expect((await screen.findByTestId("draft")).textContent).toContain(`${ENV_WRITE_LABEL}: "true"`);
 expect(screen.getByText("true") !== null).toBe(true); expect(screen.getByText("?tab=editor") !== null).toBe(true);
 expect(save).not.toHaveBeenCalled(); expect(close).toHaveBeenCalledOnce();
});
it("unsupported flow layout shows a copyable snippet without navigating or saving", async () => {
 setAppLocale("en-US"); const adapter = createDemoAdapter(); const close = vi.fn();
 const stack = { ...await adapter.getStack("media"), compose: 'services: { app: { image: "${IMAGE}" } }' };
 const writeText = vi.fn().mockResolvedValue(undefined); Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
 renderRoutes([{ path: "/", element: <EnvWriteAction binding={bound} stack={stack} service="app" close={close} /> }], ["/"], adapter);
 fireEvent.click(await screen.findByRole("button", { name: /Allow Docklet/ }));
 fireEvent.click(await screen.findByRole("button", { name: "Copy snippet" }));
 await screen.findByRole("button", { name: "Copied" }); expect(writeText).toHaveBeenCalledWith(`labels:\n  ${ENV_WRITE_LABEL}: "true"`); expect(close).not.toHaveBeenCalled();
});
it("mixed bulk keeps refused services manual and applies only the eligible stack", async () => {
 setAppLocale("en-US"); const adapter = createDemoAdapter(); const base = await adapter.getStack("media");
 adapter.getCapability = async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true });
 const current = { repository: "example.com/app", tag: "1.0.0" };
 const update = { state: "version" as const, current, latest: { ...current, tag: "1.1.0" }, level: "minor" as const, checkedAt: "2026-12-12T00:00:00Z", registry: "example" };
 adapter.getStack = async id => ({ ...base, id, services: [{ ...base.services[0]!, name: "app", update }] });
 adapter.getUpdateEligibility = async id => ({ services: [{ service: "app", eligible: id === "eligible", ...(id !== "eligible" ? { binding: { scope: "service" as const, reason: "variable-reference" as const, service: "app", variable: "TAG", shape: "tag" as const, path: ".env" } } : {}) }] });
 adapter.getAutoUpdatePolicy = vi.fn(async () => ({ stale: false, candidates: [{}] })) as unknown as typeof adapter.getAutoUpdatePolicy;
 adapter.getUpdateBaseline = vi.fn(async () => ({ available: true, savedRevision: "revision" })) as unknown as typeof adapter.getUpdateBaseline;
 const install = vi.fn().mockResolvedValue(undefined);
 const items = ["manual", "eligible"].map(id => ({ id, name: id, host: "Example", kind: "stack" as const }));
 renderRoutes([{ path: "/", element: <BulkUpdateDialog items={items} install={install} onClose={() => {}} /> }], ["/"], adapter);
 await waitFor(() => expect(screen.getByRole("button", { name: "Install updates" }).hasAttribute("disabled")).toBe(false));
 // One "Manual" badge per row; each hint is its own list item instead of a run-on sentence.
 const manualRow = screen.getByText("manual · Example").closest("li")!;
 expect([within(manualRow).getByText("Manual") !== null, within(manualRow).getAllByRole("listitem").map(li => li.textContent)]).toEqual([true, ["Update available: 1.1.0. Set TAG to 1.1.0 in .env, then redeploy."]]);
 fireEvent.click(screen.getByRole("button", { name: "Install updates" }));
 await waitFor(() => expect(install).toHaveBeenCalled());
 expect(install.mock.calls[0]![0]).toEqual([items[1]]);
 expect(install.mock.calls[0]![2]).toMatchObject([{ id: "manual", outcome: "skipped" }]);
});
it.each(["map", "list"] as const)("an opted-in %s label opens a removal draft", async syntax => {
 setAppLocale("en-US"); const adapter = createDemoAdapter();
 const stack = { ...await adapter.getStack("media"), compose: `services:\n  app:\n    image: $IMAGE\n    labels:\n      ${syntax === "list" ? `- ${ENV_WRITE_LABEL}=true` : `${ENV_WRITE_LABEL}: "true"`}\n` };
 renderRoutes([{ path: "/", element: <EnvWriteAction binding={bound} stack={stack} service="app" close={() => {}} /> }, { path: "/stacks/:id", element: <Editor stack={stack} /> }], ["/"], adapter);
 fireEvent.click(await screen.findByRole("button", { name: /Stop Docklet/ }));
 expect((await screen.findByTestId("draft")).textContent!.includes(ENV_WRITE_LABEL)).toBe(false);
});
it("a changed source preserves the current draft and reports a conflict", async () => {
 setAppLocale("en-US"); const adapter = createDemoAdapter();
 const stack = { ...await adapter.getStack("media"), compose: "services:\n  app:\n    image: ${IMAGE}\n" };
 const changed = { ...stack, compose: stack.compose + "# concurrent edit\n" };
 renderRoutes([{ path: "/", element: <EnvWriteAction binding={bound} stack={stack} service="app" close={() => {}} /> }, { path: "/stacks/:id", element: <Editor stack={changed} /> }], ["/"], adapter);
 fireEvent.click(await screen.findByRole("button", { name: /Allow Docklet/ }));
 expect((await screen.findByTestId("draft")).textContent).toBe(changed.compose);
 expect(screen.getByTestId("conflict").textContent).toBe("true");
});

// S4 review R2: "Allow" only with the hub's shape proof, and never names a file the hub did not report.
it("offers Allow only for a proven shape and names no file without a path", async () => {
 setAppLocale("en-US"); const adapter = createDemoAdapter();
 const stack = { ...await adapter.getStack("media"), compose: "services:\n  app:\n    image: registry.example.com/app:${TAG}\n" };
 // variable-external keeps shape and variable from the producer, but the writer always refuses it.
 for (const binding of [undefined, { scope: "service", service: "app", reason: "variable-reference", variable: "TAG" } as const, { scope: "service", service: "app", reason: "variable-external", variable: "TAG", shape: "tag", path: ".env" } as const]) {
  renderRoutes([{ path: "/", element: <EnvWriteAction binding={binding} stack={stack} service="app" close={() => {}} /> }], ["/"], adapter);
  await waitFor(() => expect(screen.queryByRole("button", { name: /Allow Docklet/ }) === null).toBe(true)); cleanup();
 }
 renderRoutes([{ path: "/", element: <EnvWriteAction binding={{ scope: "service", service: "app", reason: "variable-reference", variable: "TAG", shape: "tag" }} stack={stack} service="app" close={() => {}} /> }], ["/"], adapter);
 const button = await screen.findByRole("button", { name: /Allow Docklet to update TAG/ });
 expect(button.textContent!.includes(".env")).toBe(false);
});
