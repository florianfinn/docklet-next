// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 consumer proofs for unparented container confirmations and the unreadable .env reason.

import { readFileSync } from "node:fs";
import { afterEach, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "use-intl";
import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { RuntimePeerDialog } from "@/shared/components/runtime-peer-dialog";
import { useRuntimeError } from "@/features/activity/use-runtime-error";
import { ProjectEnvUnreadableError } from "../project-env-problem";
import { runtimeParent } from "../runtime-peer-confirmation";
import { runtimePeerAudit } from "./runtime-peer-audit";
import { renderMessage } from "../message-code";
import { runBulk } from "@/shared/hooks/bulk-run";
import type { DockletAdapter } from "../adapter";
import { envelope, response, RUN_ID, runtimeFixture } from "./runtime-commands.test-support";

// The hub producer's exact refusal (TestRuntimeParentRefusalFixture keeps them equal).
const producer = JSON.parse(readFileSync("../types/activity/testdata/runtime-parent-refusal.json", "utf8")) as { status: number; body: { error: { parent: { digest: string } } } };
const digest = producer.body.error.parent.digest;

afterEach(cleanup);
function dialog(f: ReturnType<typeof runtimeFixture>, locale: "en-US" | "de" = "en-US") {
 const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
 return render(<QueryClientProvider client={client}><AdapterContext.Provider value={f.adapter}><IntlProvider locale={locale} messages={catalogs[locale]}><MemoryRouter><RuntimePeerDialog /></MemoryRouter></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
}
const refused = () => response(producer.body, producer.status);
const admission = (f: ReturnType<typeof runtimeFixture>) => envelope({ activityId: RUN_ID, code: "run.started", activity: f.state.run }, 202);

it.each(["en-US", "de"] as const)("B3.10: the %s parent dialog states the facts and confirm re-admits once with the digest", async (locale) => {
 const f = runtimeFixture(); dialog(f, locale);
 f.state.command = () => f.commands().length === 1 ? refused() : admission(f);
 const task = f.helper.runContainerCommand("0~web", "restart");
 const shown = await screen.findByRole("alertdialog");
 expect(shown.hasAttribute("data-runtime-parent-dialog")).toBe(true);
 const text = shown.textContent ?? "";
 expect(text).toContain("ext");
 expect(text).toContain("Example env");
 expect(text).toContain("config/app.env");
 expect(text).toContain("Example peer");
 expect(text).toContain(catalogs[locale].common.runtimePeers.parentLock);
 expect(text).toContain(locale === "de" ? "2 Stacks nicht lesen" : "could not read 2 stacks");
 const original = f.commands()[0]!;
 fireEvent.click(screen.getByRole("button", { name: catalogs[locale].common.runtimePeers.confirm }));
 await expect(task).resolves.toBe(RUN_ID);
 expect(f.commands()).toHaveLength(2);
 expect(f.commands()[1]!.url.toString()).toBe(original.url.toString());
 expect(f.commands()[1]!.init.body).toBe(JSON.stringify({ acknowledgedUncertainty: digest }));
 expect(new Headers(f.commands()[1]!.init.headers).get("Idempotency-Key")).not.toBe(new Headers(original.init.headers).get("Idempotency-Key"));
 f.helper.reset();
});

it("B3.10: cancel sends nothing more, and a refused re-admission never asks again", async () => {
 const f = runtimeFixture(); dialog(f);
 f.state.command = () => refused();
 const cancelled = f.helper.runContainerCommand("0~web", "stop").catch((error: unknown) => error);
 await screen.findByRole("alertdialog");
 fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
 await cancelled;
 expect(f.commands()).toHaveLength(1);

 const again = f.helper.runContainerCommand("0~web", "start").catch((error: unknown) => error);
 await screen.findByRole("alertdialog");
 fireEvent.click(screen.getByRole("button", { name: "Run anyway" }));
 expect(await again).toMatchObject({ outcome: { code: "runtime.parent-unresolved" } });
 expect(f.commands()).toHaveLength(3);
 expect(screen.queryByRole("alertdialog")).toBeNull();
 f.helper.reset();
});

it("bulk admissions never open the dialog and list the container as refused", async () => {
 const f = runtimeFixture(); dialog(f);
 f.state.command = () => refused();
 await expect(f.helper.admitRuntimeCommand({ kind: "container", id: "0~web", command: "start" }, { quiet: true })).rejects.toMatchObject({ outcome: { code: "runtime.parent-unresolved" } });
 expect(screen.queryByRole("alertdialog")).toBeNull();
 expect(f.commands()).toHaveLength(1);
 const adapter = { kind: "http", getCapability: async () => ({ available: true }), admitRuntimeCommand: (request: never) => f.helper.admitRuntimeCommand(request, { quiet: true }) } as unknown as DockletAdapter;
 const [result] = await runBulk(adapter, [{ id: "0~web", name: "web", host: "Local", kind: "container" }], "stop");
 expect(result).toMatchObject({ outcome: "skipped", code: "runtime.parent-unresolved" });
 expect(screen.queryByRole("alertdialog")).toBeNull();
 f.helper.reset();
});

it("malformed parent facts fail closed", () => {
 const parent = producer.body.error.parent as Record<string, unknown>;
 expect(runtimeParent("runtime.parent-unresolved", parent)).toMatchObject({ digest, count: 2 });
 for (const patch of [{ digest: "bad" }, { project: "/srv/private" }, { count: 3 }, { reason: "compose.project-external" }, { peers: [{ peerId: "../bad", name: "x", reason: "compose.identity-unreadable", archived: false }, (parent.peers as unknown[])[1]] }]) {
  expect(runtimeParent("runtime.parent-unresolved", { ...parent, ...patch })).toBeUndefined();
 }
 expect(runtimeParent("runtime.target-unavailable", parent)).toBeUndefined();
});

function Report({ error }: { error: unknown }) {
 const runtime = useRuntimeError(), reported: string[] = [];
 runtime(error, (message) => { reported.push(message); return ""; });
 return <p role="alert">{reported.join(" ")}</p>;
}

it.each(["en-US", "de"] as const)("BE2.3: a stack action refused by an unreadable .env names it in %s", async (locale) => {
 const f = runtimeFixture();
 f.state.command = () => response({ success: false, error: { code: "runtime.target-unavailable", message: "The operation could not be completed.", envUnreadable: { code: "project.env-unreadable", file: ".env", uid: 1000, gid: 1001 } } }, 409);
 const error = await f.helper.runStackCommand("0~target", "restart").catch((e: unknown) => e);
 expect(error instanceof ProjectEnvUnreadableError).toBe(true);
 render(<IntlProvider locale={locale} messages={catalogs[locale]}><Report error={error} /></IntlProvider>);
 const text = screen.getByRole("alert").textContent ?? "";
 expect(text).toBe(locale === "de" ? "Docklet (UID 1000, GID 1001) kann .env nicht lesen, die dieser Stack braucht. Korrigiere die Berechtigungen oder setze PUID/PGID." : "Docklet (uid 1000, gid 1001) cannot read .env, which this stack needs. Fix its permissions or set PUID/PGID.");
 f.helper.reset();
});

it("BE2.3: a refusal without the reason keeps the generic target refusal", async () => {
 const f = runtimeFixture();
 f.state.command = () => response({ success: false, error: { code: "runtime.target-unavailable", envUnreadable: { code: "project.env-unreadable", file: "/srv/private/.env", uid: 1000, gid: 1000 } } }, 409);
 const error = await f.helper.runStackCommand("0~target", "restart").catch((e: unknown) => e);
 expect(error instanceof ProjectEnvUnreadableError).toBe(false);
 expect(error).toMatchObject({ outcome: { code: "runtime.target-unavailable" } });
 f.helper.reset();
});

it.each(["en-US", "de"] as const)("the parent audit renders the project and unreadable count in %s", (locale) => {
 const unreadable = renderMessage(runtimePeerAudit("runtime.parent-acknowledged", { project: "ext", reason: "compose.owner-unreadable", count: 2, peers: [] })!, locale);
 expect(unreadable).toContain("ext");
 expect(unreadable).toContain(locale === "de" ? "2 Stacks waren nicht lesbar" : "2 stacks could not be read");
 const external = renderMessage(runtimePeerAudit("runtime.parent-acknowledged", { project: "ext", reason: "compose.project-external" })!, locale);
 expect(external).toContain("ext");
 expect(external).not.toContain(";");
 expect(renderMessage(runtimePeerAudit("runtime.parent-acknowledged", { project: "/srv/private", reason: "compose.project-external" })!, locale)).not.toContain("/srv/private");
});
