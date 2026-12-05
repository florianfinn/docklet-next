// Source: docklet-next/issues/765
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original health wait skip consumer.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, cleanup } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "use-intl";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { renderRun } from "@/data/message-code";
import { mapRuntime } from "@/data/http/runtime-mapping";
import { envelope, response, RUN_ID, runtimeDetail, runtimeFixture, snapshot } from "@/data/http/runtime-commands.test-support";
import { RuntimeControls } from "./RuntimeControls";
import { ServiceProgress } from "./ServiceProgress";
import { parseDeployServices } from "./deploy-services";
import { queryKeys } from "@/data/query-keys";
import { healthSkipLists } from "./health-skip-lists.fixture";
import { healthSkipFixture as fixture } from "./health-skip.fixture";

const clients: QueryClient[] = [];
afterEach(() => { cleanup(); clients.splice(0).forEach((client) => client.clear()); vi.restoreAllMocks(); });
function mount({ locale = "en-US", terminal = false, eligible = true, canCancel = true, version = 30, host = "0", type = "project_deploy" } : { locale?: "en-US" | "de"; terminal?: boolean; eligible?: boolean; canCancel?: boolean; version?: number; host?: string; type?: string } = {}) {
  const f = runtimeFixture();
  const metadata = structuredClone(terminal ? fixture.settled : fixture.waiting) as Record<string, unknown>;
  if (!eligible) delete metadata.healthWait;
  if (terminal) metadata.healthWait = { skippable: true };
  const dto = snapshot(host, { type, status: terminal ? "success" : "running", outcomeState: "known", metadata });
  const detail = runtimeDetail(dto, { messages: terminal ? [{ ...fixture.warning, payload: healthSkipLists, id: "example", activityId: RUN_ID, message: "Health wait skipped", timestamp: "2026-12-04T00:00:00Z" }] as never : [] });
  const run = renderRun(mapRuntime(dto, host, RUN_ID, detail, { canCancel }), locale);
  const skip = vi.fn(async () => ({ result: "accepted" as const }));
  const adapter = { ...f.adapter, skipRuntimeHealthWait: skip, listHosts: async () => [{ id: host, componentVersion: { agentContractVersion: version } }] as never };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); clients.push(client);
  const view = render(<AdapterContext.Provider value={adapter}><QueryClientProvider client={client}><IntlProvider locale={locale} messages={catalogs[locale]}><RuntimeControls run={run} /><ServiceProgress run={run} /></IntlProvider></QueryClientProvider></AdapterContext.Provider>);
  return { ...view, skip, run, client };
}
it.each(["en-US", "de"] as const)("%s producer waiting eligibility opens a confirmation with all K-2 consequences", async (locale) => {
  const f = mount({ locale });
  const text = catalogs[locale].activity.healthSkip;
  await userEvent.click(screen.getByRole("button", { name: text.continue }));
  expect(screen.getByText(text.consequence).textContent).toBe(text.consequence);
  expect(f.skip).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: text.confirm }));
  await waitFor(() => expect(f.skip).toHaveBeenCalledWith("0", RUN_ID));
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true));
});
it.each(["en-US", "de"] as const)("%s settled producer rows and frozen warning lists keep skipped semantics", (locale) => {
  const f = mount({ locale, terminal: true });
  const text = catalogs[locale].activity;
  expect(screen.queryByRole("button", { name: text.healthSkip.continue }) === null).toBe(true);
  expect(screen.getByText(text.serviceStages.summary.healthSkipped).textContent).toBe(text.serviceStages.summary.healthSkipped);
  expect(screen.getByText(text.healthSkip.awaitingVerification.replace("{services}", "app")).textContent).toContain("app");
  expect(screen.getByText(text.healthSkip.starting.replace("{services}", "warming")).textContent).toContain("warming");
  expect(screen.getByText(text.healthSkip.notRunningOrCompleted.replace("{services}", "migration")).textContent).toContain("migration");
  expect(f.container.querySelector('[data-stage="health"][data-state="skipped"]') !== null).toBe(true);
});
it.each([{ eligible: false }, { canCancel: false }, { terminal: true }])("no control without live eligibility and cancel permission: %j", (options) => {
  mount(options);
  expect(screen.queryByRole("button", { name: catalogs["en-US"].activity.healthSkip.continue }) === null).toBe(true);
});
it("an old agent with a running health row offers only a disabled explanation", async () => {
  mount({ eligible: false, host: "edge", version: 29 });
  const text = catalogs["en-US"].activity.healthSkip;
  await screen.findByText(text.unsupportedAgent);
  expect(screen.getByRole("button", { name: text.continue }).hasAttribute("disabled")).toBe(true);
});
it("an old agent's update run with a running health row shows no skip control", async () => {
  const f = mount({ eligible: false, host: "edge", version: 29, type: "project_update" });
  // The host's agent version is the evidence the fallback reads; wait until it answered.
  await waitFor(() => expect(f.client.getQueryState(queryKeys.hosts)?.status).toBe("success"));
  await screen.findByText(catalogs["en-US"].activity.serviceStages.summary.waiting);
  expect(screen.queryByRole("button", { name: catalogs["en-US"].activity.healthSkip.continue }) === null).toBe(true);
});
it.each(["en-US", "de"] as const)("%s renders every typed refusal inline", async (locale) => {
  const text = catalogs[locale].activity.healthSkip;
  const refusals = { "not-waiting": text.notWaiting, finished: text.finished, cancelled: text.cancelled, "already-requested": text.alreadyRequested, "unsupported-run": text.unsupportedRun, "unsupported-agent": text.unsupportedAgent };
  for (const [reason, message] of Object.entries(refusals)) {
    const f = mount({ locale });
    f.skip.mockResolvedValue({ result: "refused", reason } as never);
    const text = catalogs[locale].activity.healthSkip;
    await userEvent.click(screen.getByRole("button", { name: text.continue }));
    await userEvent.click(screen.getByRole("button", { name: text.confirm }));
    expect((await screen.findByRole("alert")).textContent).toContain(message);
    f.unmount();
  }
});
it("skipped is accepted only for health; unknown values still hide the whole projection", () => {
  expect(parseDeployServices(fixture.settled.deployServices)?.rows[0]?.health).toBe("skipped");
  for (const stage of ["build", "create", "start", "health"]) {
    const rows = structuredClone(fixture.settled.deployServices) as { services: Record<string, unknown>[] };
    rows.services[0]![stage] = stage === "health" ? "future" : "skipped";
    expect(parseDeployServices(rows)).toBeUndefined();
  }
});
it.each([200, 409])("typed HTTP %s control decoder uses the generated route and refreshes only accepted runs", async (status) => {
  const f = runtimeFixture();
  const result = status === 200 ? { result: "accepted" } : { result: "refused", reason: "not-waiting" };
  f.state.read = (_url, init) => init.method === "POST" ? envelope(result, status) : envelope(runtimeDetail(f.state.run));
  expect(await f.adapter.skipRuntimeHealthWait!("0", RUN_ID)).toEqual(result);
  expect(f.calls.some(({ url }) => url.pathname === `/api/environments/0/runtime-runs/${RUN_ID}/skip-health-wait`)).toBe(true);
  if (status === 200) await waitFor(() => expect(f.calls.some(({ url, init }) => url.pathname.endsWith(RUN_ID) && !init.method)).toBe(true));
  else expect(f.calls.some(({ url }) => url.pathname.endsWith(RUN_ID))).toBe(false);
});
it("malformed or generic 409 responses stay errors and missing grants send no control", async () => {
  const f = runtimeFixture(); f.state.read = () => response({ success: false, error: { code: "example" } }, 409);
  await expect(f.helper.skipRuntimeHealthWait("0", RUN_ID)).rejects.toMatchObject({ outcome: { status: 409 } });
  const denied = runtimeFixture(); denied.state.permissions = [];
  await expect(denied.helper.skipRuntimeHealthWait("0", RUN_ID)).rejects.toMatchObject({ outcome: { status: 403 } });
  expect(denied.calls.some(({ url }) => url.pathname.endsWith("skip-health-wait"))).toBe(false);
});
it("a double click on Continue sends one control", async () => {
  const f = mount();
  const text = catalogs["en-US"].activity.healthSkip;
  let answer!: (value: { result: "accepted" }) => void;
  f.skip.mockImplementation(() => new Promise((resolve) => { answer = resolve; }));
  await userEvent.click(screen.getByRole("button", { name: text.continue }));
  const confirm = screen.getByRole("button", { name: text.confirm });
  fireEvent.click(confirm); fireEvent.click(confirm);
  await waitFor(() => expect(f.skip).toHaveBeenCalledTimes(1));
  await act(async () => answer({ result: "accepted" }));
  expect(f.skip).toHaveBeenCalledTimes(1);
});
it("a refusal that answers after the dialog was closed stays out of the reopened dialog", async () => {
  const f = mount();
  const text = catalogs["en-US"].activity.healthSkip;
  let answer!: (value: { result: "refused"; reason: "not-waiting" }) => void;
  f.skip.mockImplementation(() => new Promise((resolve) => { answer = resolve; }) as never);
  await userEvent.click(screen.getByRole("button", { name: text.continue }));
  await userEvent.click(screen.getByRole("button", { name: text.confirm }));
  await userEvent.click(screen.getByRole("button", { name: text.back }));
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true));
  await act(async () => answer({ result: "refused", reason: "not-waiting" }));
  await userEvent.click(screen.getByRole("button", { name: text.continue }));
  expect(screen.getByRole("dialog") !== null).toBe(true);
  expect(screen.queryByRole("alert") === null).toBe(true);
});
it("without the adapter method the control is disabled with its own explanation, linked for assistive technology", async () => {
  const f = runtimeFixture();
  const metadata = structuredClone(fixture.waiting) as Record<string, unknown>;
  const dto = snapshot("0", { type: "project_deploy", status: "running", outcomeState: "known", metadata });
  const run = renderRun(mapRuntime(dto, "0", RUN_ID, runtimeDetail(dto, { messages: [] }), { canCancel: true }), "en-US");
  const adapter = { ...f.adapter, skipRuntimeHealthWait: undefined, listHosts: async () => [{ id: "0", componentVersion: { agentContractVersion: 30 } }] as never };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); clients.push(client);
  render(<AdapterContext.Provider value={adapter}><QueryClientProvider client={client}><IntlProvider locale="en-US" messages={catalogs["en-US"]}><RuntimeControls run={run} /></IntlProvider></QueryClientProvider></AdapterContext.Provider>);
  const text = catalogs["en-US"].activity.healthSkip;
  const button = screen.getByRole("button", { name: text.continue });
  expect(button.hasAttribute("disabled")).toBe(true);
  expect(screen.queryByText(text.unsupportedAgent) === null).toBe(true);
  const hint = screen.getByText(text.unsupportedHere);
  expect(button.getAttribute("aria-describedby")).toBe(hint.id);
});
