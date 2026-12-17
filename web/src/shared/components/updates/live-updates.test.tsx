// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5cb649fa7d72146ff0a078f5d6c7ea5c5b3e8454
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Producer-shaped HTTP fixtures and behavioural guards for issue #231. M34 #546: one blocking reason and a deploy action.

import { formatDateTime } from "@/domain/format";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { StackHeader } from "@/features/stacks/detail/StackHeader";
import { StackUpdateIndicator } from "./update-indicator";
import { StackUpdatePanel } from "./update-panel";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { renderWithApp } from "@/test/render";
import { catalogs } from "@/app/i18n/catalog";
import { UpdateRadarWidget } from "@/features/dashboard/widgets/UpdateRadarWidget";
import type { Stack, UpdateInfo } from "@/domain/model";
import { StackUpdateDialog, StackUpdateDialogController } from "./stack-update-dialog";
import { LiveRestorePoints, LiveStackUpdates } from "./live-stack-updates";
import { updateReasons } from "@/data/http/update-validation";
import { withRunGate } from "@/data/run-gate";
import { updateFixture, point } from "@/data/http/stack-updates.test-support";
import { deferred } from "@/data/http/activity-reader.test-support";
import { response } from "@/data/http/runtime-commands.test-support";
const t = catalogs.de.common.stackUpdates;
async function ready() { const f = updateFixture(); await f.adapter.getCurrentUser(); return f; }
it.each([...[...updateReasons].filter((code) => code !== "update.schedule-owner-unset"), "unexpected.raw-code"])("real submit keeps %s inline without raw message", async (code) => {
  const f = await ready(); f.state.code = code;
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  const error = await screen.findByRole("alert"); const key = code.replaceAll(".", "_");
  expect(error.textContent).toContain((catalogs.de.images.errors as Record<string, string>)[key] ?? catalogs.de.common.commandErrors.failed);
  expect(screen.queryByRole("dialog") !== null).toBe(true); expect(document.body.textContent).not.toContain("raw diagnostic"); expect(f.writes()).toHaveLength(1);
});
it("unavailable descriptor disables send without any effect", async () => {
  const f = await ready(); f.state.denied.add("getUpdateBaseline");
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  await screen.findByText(catalogs.de.activity.capability.unavailable);
  expect(screen.getByRole("button", { name: t.update }).hasAttribute("disabled")).toBe(true); expect(f.writes()).toHaveLength(0);
});
it("restore does not require a current baseline, but requires explicit replacement consent", async () => {
  const f = await ready(); f.state.baseline.available = false; f.state.baseline.code = "update.baseline-unavailable"; const closed = vi.fn();
  renderWithApp(<StackUpdateDialog stackId="direct~project" point={point} onClose={closed} />, f.adapter);
  const ack = await screen.findByRole("checkbox"), send = screen.getByRole("button", { name: t.restore });
  expect(send.hasAttribute("disabled")).toBe(true); await userEvent.click(ack);
  expect(send.hasAttribute("disabled")).toBe(false); await userEvent.click(send); await waitFor(() => expect(closed).toHaveBeenCalledTimes(1));
  expect(JSON.parse(String(f.writes()[0]!.init.body))).toMatchObject({ replaceConfiguration: true, expectedRevision: f.state.baseline.savedRevision, pointId: point.id });
});
it("cold policy shows sending and separate stale/check/apply status after remount", async () => {
  const f = await ready(); const view = renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  await screen.findByText(/Benachrichtigung läuft oder Ergebnis unbekannt/); expect(document.body.textContent).toContain(t.stale); expect(document.body.textContent).toContain(catalogs.de.images.errors["update_config-drift"]);
  view.unmount(); renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  await screen.findByText(/Benachrichtigung läuft oder Ergebnis unbekannt/); expect(f.writes()).toHaveLength(0);
});
it("policy mode gesture keeps revision refusal inline", async () => {
  const f = await ready(); f.state.code = "update.policy-changed";
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const trigger = await screen.findByRole("combobox", { name: /Modus/ });
  await waitFor(() => expect(trigger.hasAttribute("disabled")).toBe(false)); trigger.focus(); await userEvent.keyboard("{Enter}"); await userEvent.click(await screen.findByRole("option", { name: catalogs.de.settings.updates.scheduled }));
  await screen.findByText(catalogs.de.images.errors["update_policy-changed"]); expect(f.writes()).toHaveLength(1);
});
it("point list exposes confirmed delete with server projection", async () => {
  const f = await ready(); renderWithApp(<LiveRestorePoints stackId="direct~project" />, f.adapter);
  await screen.findByText(formatDateTime(point.createdAt)); expect(document.body.textContent).toContain(t.noData);
  expect(screen.getByRole("button", { name: t.deletePoint }).hasAttribute("disabled")).toBe(false); expect(document.body.textContent).toContain(catalogs.de.common.restorePoints.noRetentionAnchor); expect(f.writes()).toHaveLength(0);
});
it("closing before a delayed refusal prevents stale result publication", async () => {
  const f = await ready(), held = deferred<Response>(), started = deferred<void>();
  f.state.hold = (path, init) => { if (path.endsWith("/update") && init.method === "POST") { started.resolve(); return held.promise; } };
  const view = renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false)); await userEvent.click(send); await started.promise;
  view.unmount(); await act(async () => { held.resolve(response({ success: false, error: { code: "update.config-drift", message: "raw diagnostic" } }, 409)); });
  expect(screen.queryByRole("alert") === null).toBe(true); expect(f.writes()).toHaveLength(1);
});

it("lost permission disables repeat submit and keeps the denial inline", async () => {
  const f = await ready(); f.state.code = "update.permission-denied"; f.state.status = 403;
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send); await screen.findByRole("alert");
  expect(send.hasAttribute("disabled")).toBe(true); expect(f.writes()).toHaveLength(1);
});
it.each(["update.policy-changed", "update.invalid-policy"])("policy save %s stays inline", async (code) => {
  const f = await ready(); f.state.code = code;
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const trigger = await screen.findByRole("combobox", { name: /Modus/ });
  await waitFor(() => expect(trigger.hasAttribute("disabled")).toBe(false)); trigger.focus(); await userEvent.keyboard("{Enter}"); await userEvent.click(await screen.findByRole("option", { name: catalogs.de.settings.updates.scheduled }));
  expect((await screen.findByRole("alert")).textContent).toContain((catalogs.de.images.errors as Record<string, string>)[code.replaceAll(".", "_")]);
});

it.each(["pending", "sending", "sent", "unconfigured", "failed", "not-requested"] as const)("notification %s is read from durable candidate state", async (state) => {
  const f = await ready(); f.state.policy.candidates[0]!.notificationState = state;
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  await screen.findByRole("combobox", { name: /Modus/ }); expect(document.body.textContent).toContain(t.notification[state]); expect(f.writes()).toHaveLength(0);
});

it("a late policy save cannot update a different target", async () => {
  const f = await ready(), held = deferred<Response>(), started = deferred<void>();
  f.state.hold = (path, init) => { if (path.includes("/policies/") && init.method === "PUT") { started.resolve(); return held.promise; } };
  const view = renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const select = await screen.findByRole("combobox", { name: /Modus/ }); await waitFor(() => expect(select.hasAttribute("disabled")).toBe(false)); select.focus(); await userEvent.keyboard("{Enter}"); await userEvent.click(await screen.findByRole("option", { name: catalogs.de.settings.updates.scheduled })); await started.promise;
  view.unmount();
  await act(async () => { held.resolve(response({ success: true, data: f.state.policy })); });
  expect(screen.queryByRole("alert") === null).toBe(true); expect(f.writes()).toHaveLength(1);
});

it("100 stack observation panels do not fan out scoped descriptor reads", async () => {
  const f = await ready();
  renderWithApp(<>{Array.from({ length: 100 }, (_, i) => <StackUpdatePanel key={i} services={[]} actions={{ onUpdate: () => {} }} />)}</>, f.adapter);
  await act(async () => { await Promise.resolve(); });
  expect(f.calls.filter((call) => call.path.endsWith("/capabilities"))).toHaveLength(0);
});
it("changing host during a held dialog admission does not publish to the new dialog", async () => {
  const f = await ready(), held = deferred<Response>(), started = deferred<void>();
  f.state.hold = (path, init) => { if (path.endsWith("/update") && init.method === "POST") { started.resolve(); return held.promise; } };
  const closed = vi.fn();
  function SwitchingDialog() { const [host, setHost] = useState("direct"); return <><button onClick={() => setHost("other")}>Switch host</button><StackUpdateDialog stackId={`${host}~project`} onClose={closed} /></>; }
  renderWithApp(<SwitchingDialog />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false)); await userEvent.click(send); await started.promise;
  // The test actor changes the same mounted consumer while the old POST ignores abort.
  await act(async () => { screen.getByText("Switch host").click(); });
  await waitFor(() => expect(screen.getByRole("button", { name: t.update }).hasAttribute("disabled")).toBe(false));
  await act(async () => { held.resolve(response({ success: true, data: { code: "run.started", activityId: f.run.id, activity: f.run } }, 202)); });
  expect(screen.queryByRole("alert") === null).toBe(true);
  expect(closed).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: t.update }).hasAttribute("disabled")).toBe(false);
});

it("a point from a replaced stack identity cannot be restored", async () => {
  const f = await ready();
  renderWithApp(<StackUpdateDialog stackId="direct~project" point={{ ...point, targetIdentity: "c".repeat(64) }} onClose={() => {}} />, f.adapter);
  await userEvent.click(await screen.findByRole("checkbox"));
  expect(screen.getByRole("button", { name: t.restore }).hasAttribute("disabled")).toBe(true); expect(f.writes()).toHaveLength(0);
});

it("the radar service observation opens a service update review", async () => {
  const f = await ready();
  const stack: Stack = { id: "direct~project", hostId: "direct", name: "Example", labels: [], autoUpdate: { mode: "check" }, services: [{ name: "app", image: { repository: "example", tag: "1.0.0" }, state: "running", health: "none", ports: [], networks: [], restartPolicy: "always", memLimitMb: 0, restarts24h: 0, update: { state: "version", current: { repository: "example", tag: "1.0.0" }, latest: { repository: "example", tag: "1.1.0", version: "1.1.0" }, level: "minor", checkedAt: point.createdAt, registry: "docker.io" } }] };
  renderWithApp(<><UpdateRadarWidget stacks={[stack]} hosts={new Map()} /><StackUpdateDialogController /></>, f.adapter);
  await userEvent.click(screen.getByRole("button", { name: /Example \/ app/ }));
  await userEvent.click(screen.getByRole("button", { name: t.service.replace("{name}", "app") }));
  const dialog = await screen.findByRole("dialog", { name: t.update });
  const send = within(dialog).getByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false)); await userEvent.click(send);
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true));
  expect(JSON.parse(String(f.writes()[0]!.init.body))).toEqual({ expectedRevision: f.state.baseline.savedRevision, services: ["app"] });
});

it("a racing restore refusal stays in the acknowledged dialog", async () => {
  const f = await ready(); f.state.code = "update.config-drift";
  renderWithApp(<StackUpdateDialog stackId="direct~project" point={point} onClose={() => {}} />, f.adapter);
  await userEvent.click(await screen.findByRole("checkbox"));
  await userEvent.click(screen.getByRole("button", { name: t.restore }));
  expect((await screen.findByRole("alert")).textContent).toContain(catalogs.de.images.errors["update_config-drift"]);
  expect(screen.queryByRole("dialog") !== null).toBe(true); expect(f.writes()).toHaveLength(1);
});
it("a conflicting local intent is shown inline without sending a second effect", async () => {
  const f = await ready(), adapter = withRunGate(f.adapter), held = deferred<Response>(), started = deferred<void>();
  f.state.hold = (path, init) => { if (path.endsWith("/update") && init.method === "POST") { started.resolve(); return held.promise; } };
  const first = adapter.installStackUpdates("direct~project", { expectedRevision: "c".repeat(64) }); await started.promise;
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false)); await userEvent.click(send);
  expect((await screen.findByRole("alert")).textContent).toContain(catalogs.de.activity.runtime.busyBody); expect(f.writes()).toHaveLength(1);
  held.resolve(response({ success: true, data: { code: "run.started", activityId: f.run.id, activity: f.run } }, 202)); await first;
});

it("a slow update preflight shows a waiting status until the hub answers", async () => {
  const f = await ready(), held = deferred<Response>(), started = deferred<void>();
  f.state.hold = (path, init) => { if (path.endsWith("/update") && init.method === "POST") { started.resolve(); return held.promise; } };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update }); await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  expect(screen.queryByText(t.preparingUpdate) === null).toBe(true);
  await userEvent.click(send); await started.promise;
  const waiting = await screen.findByRole("status"); expect(waiting.textContent).toBe(t.preparingUpdate);
  expect(waiting.querySelector(".animate-spin") !== null).toBe(true); expect(send.querySelector(".animate-spin") !== null).toBe(true);
  held.resolve(response({ success: true, data: { code: "run.started", activityId: f.run.id, activity: f.run } }, 202));
  await waitFor(() => expect(screen.queryByText(t.preparingUpdate) === null).toBe(true));
});

it("an uncertain policy save blocks further inline writes", async () => {
  const f = await ready();
  f.state.hold = (path, init) => { if (path.includes("/policies/") && init.method === "PUT") { f.state.policy = { ...f.state.policy, mode: "scheduled", window: { kind: "daily", time: "04:00" }, revision: 2 }; return Promise.reject(new TypeError("network")); } };
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const trigger = await screen.findByRole("combobox", { name: /Modus/ }); await waitFor(() => expect(trigger.hasAttribute("disabled")).toBe(false)); trigger.focus(); await userEvent.keyboard("{Enter}"); await userEvent.click(await screen.findByRole("option", { name: catalogs.de.settings.updates.scheduled }));
  await screen.findByText(t.stale);
  await waitFor(() => expect(screen.getByRole("combobox", { name: /Modus/ }).textContent).toBe(catalogs.de.settings.updates.scheduled));
  const alert = screen.queryByRole("alert"); expect(alert !== null).toBe(true);
  expect(alert?.textContent).toContain(catalogs.de.activity.runtime.ambiguous);
  expect(trigger.hasAttribute("disabled")).toBe(true); expect(f.writes()).toHaveLength(1);
});

it("initial missing baseline shows deploy-once guidance before any submit", async () => {
  const f = await ready(); f.state.baseline.available = false; f.state.baseline.code = "update.baseline-unavailable";
  const completed = deferred<void>(), original = f.adapter.getUpdateBaseline!;
  f.adapter.getUpdateBaseline = async (id) => { const value = await original(id); completed.resolve(); return value; };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  await act(async () => { await completed.promise; });
  // The reason shows once; controls that cannot succeed give way to the deploy that resolves it.
  const reason = catalogs.de.images.errors["update_baseline-unavailable"];
  const status = await screen.findByText(reason);
  expect(status.getAttribute("role")).toBe("status");
  expect(document.body.textContent?.split(reason).length).toBe(2);
  expect(screen.queryByRole("button", { name: t.update }) === null).toBe(true);
  expect(screen.queryByRole("combobox") === null).toBe(true);
  expect(screen.getByRole("button", { name: t.deployNow }).hasAttribute("disabled")).toBe(false);
  expect(screen.queryByRole("dialog") !== null).toBe(true); expect(f.writes()).toHaveLength(0);
});
it("readable baseline cannot enable send without the write descriptor", async () => {
  function ReadStatus() { const query = useQuery({ queryKey: ["stack", "direct~project", "update-baseline"], enabled: false }); return <span>{query.isSuccess ? "Baseline read settled" : "Baseline read pending"}</span>; }
  const f = await ready(); f.state.denied.add("installStackUpdates");
  const completed = deferred<void>(), original = f.adapter.getUpdateBaseline!;
  f.adapter.getUpdateBaseline = async (id) => { const value = await original(id); completed.resolve(); return value; };
  renderWithApp(<><StackUpdateDialog stackId="direct~project" onClose={() => {}} /><ReadStatus /></>, f.adapter);
  await act(async () => { await completed.promise; });
  await screen.findByText("Baseline read settled");
  await screen.findByText(catalogs.de.activity.capability.unavailable);
  const send = screen.getByRole("button", { name: t.update });
  expect(send.hasAttribute("disabled")).toBe(true); await userEvent.click(send); expect(f.writes()).toHaveLength(0);
});


it("HTTP header check is enabled only by the stack-scoped descriptor", async () => {
  const f = await ready(), original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init) => {
    const response = await original(input, init), url = new URL(String(input), "https://hub.example.com");
    if (!url.pathname.endsWith("/capabilities")) return response;
    const body = await response.json();
    body.data = body.data.map((d: { operationId: string }) => d.operationId === "checkUpdates" ? { ...d, available: url.searchParams.get("kind") === "stack" && url.searchParams.get("id") === "direct~project" } : d);
    return new Response(JSON.stringify(body), { headers: response.headers });
  });
  renderWithApp(<StackHeader stack={{ id: "direct~project", hostId: "direct", name: "Example", labels: [], services: [], autoUpdate: { mode: "check" }, deployments: [], restorePoints: [], compose: "", env: "" }} host={undefined} />, f.adapter);
  const item = await screen.findByRole("button", { name: catalogs.de.containers.updateCheck.check });
  await waitFor(() => expect(item.hasAttribute("disabled")).toBe(false));
  await userEvent.click(item);
  await waitFor(() => expect(f.writes().some((write) => write.path === "/api/environments/direct/updater/projects/project/check")).toBe(true));
});

it("edits the v14 default policy at revision zero", async () => {
  const initial = (await import("@/data/http/testdata/unset-policy.json")).default;
  const f = await ready();
  f.state.policy = { ...initial, mode: "check", targetKind: "stack", targetName: "project", targetMissing: false, environmentId: "direct", targetId: "project", candidates: [] };
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const select = await screen.findByRole("combobox", { name: /Modus/ }); await waitFor(() => expect(select.hasAttribute("disabled")).toBe(false)); select.focus(); await userEvent.keyboard("{Enter}"); await userEvent.click(await screen.findByRole("option", { name: catalogs.de.settings.updates.scheduled }));
  await waitFor(() => expect(f.writes()).toHaveLength(1));
  expect(JSON.parse(String(f.writes()[0]!.init.body))).toMatchObject({ mode: "scheduled", expectedRevision: 0, window: { kind: "weekly", day: 0, time: "04:00" } });
  expect(f.state.policy.targetIdentity).toBe(initial.targetIdentity);
});

it("collapses unrequested notifications, keeps failure rows, and gives the baseline its Record action", async () => {
  const f = await ready();
  const candidate = f.state.policy.candidates[0]!;
  f.state.policy.candidates = [
    { ...candidate, service: "api", notificationState: "not-requested" },
    { ...candidate, service: "worker", notificationState: "not-requested" },
    { ...candidate, service: "db", notificationState: "failed" },
  ];
  renderWithApp(<LiveStackUpdates stackId="direct~project" recordBaseline={<button>{catalogs.de.stacks.detail.recordBaseline}</button>} />, f.adapter);
  await screen.findByText(text => text.startsWith("db:") && text.includes(t.notification.failed));
  for (const label of [t.policyLabel, t.baselineLabel, t.lastRunLabel, t.notificationLabel]) {
    expect(screen.getByText(label, { selector: "dt" }) !== null).toBe(true);
  }
  expect(screen.getAllByText(t.notification["not-requested"]).length).toBe(1);
  expect(screen.queryByRole("button", { name: t.check }) === null).toBe(true);
  expect(screen.getByRole("button", { name: catalogs.de.stacks.detail.recordBaseline }).closest("dd")?.previousElementSibling?.textContent).toBe(t.baselineLabel);
  await userEvent.click(screen.getByRole("button", { name: new RegExp(t.notification["not-requested"]) }));
  expect((await screen.findByRole("tooltip")).textContent).toBe("api: 1.1.0, worker: 1.1.0");
});

const checkedAt = "2026-12-14T00:00:00Z";
const image = { repository: "registry.example.com/app", tag: "1.0.0" };
const version = (level: "major" | "minor"): UpdateInfo => ({
  state: "version", level, current: image, latest: { ...image, tag: level === "major" ? "2.0.0" : "1.1.0", version: level === "major" ? "2.0.0" : "1.1.0" }, checkedAt, registry: "example",
});
const failed: UpdateInfo = { state: "error", current: image, message: "Registry unreachable", checkedAt };
const pendingWithFailure = [{ name: "primary", update: version("major") }, { name: "worker", update: version("minor") }, { name: "failed-service", update: failed }];
const updateCopy = catalogs.de.common.updates;

it.each([
  { services: pendingWithFailure, projectPending: undefined, tone: "orange" },
  { services: pendingWithFailure.slice(1), projectPending: undefined, tone: "warn" },
  { services: [{ name: "failed-service", update: failed }], projectPending: 2, tone: "cyan" },
])("uses $tone for the count and keeps the failed check in hover details", async ({ services, projectPending, tone }) => {
  renderWithApp(<StackUpdateIndicator name="Test stack" services={services} projectPending={projectPending} />);
  const trigger = screen.getByRole("button", { name: /Test stack/ });
  expect(trigger.querySelector("[data-tone]")?.getAttribute("data-tone")).toBe(tone);
  await userEvent.click(trigger);
  const failure = (await screen.findByText("failed-service")).closest("li");
  expect(failure?.querySelector("[data-tone]")?.getAttribute("data-tone")).toBe("err");
  expect(screen.queryByText(updateCopy.noteManual) !== null).toBe(projectPending === undefined);
});

it("uses the quiet detail panel with manual restore information behind an InfoHint", async () => {
  renderWithApp(<StackUpdatePanel detail services={pendingWithFailure} />);
  expect(screen.getByRole("heading", { name: updateCopy.detailTitle }) !== null).toBe(true);
  expect(screen.queryByText(updateCopy.noteManual) === null).toBe(true);
  const primary = screen.getByText("primary").closest("li")!;
  expect(primary.querySelector('[data-slot="update-current"]')?.classList.contains("truncate")).toBe(true);
  expect(primary.querySelector('[data-slot="update-target"]')?.classList.contains("shrink-0")).toBe(true);
  const failure = screen.getByText("failed-service").closest("li")!;
  expect(failure.querySelector("[data-tone]")?.getAttribute("data-tone")).toBe("err");
  await userEvent.click(screen.getByRole("button", { name: new RegExp(updateCopy.detailTitle) }));
  expect((await screen.findByRole("tooltip")).textContent).toBe(updateCopy.noteManual);
});
