// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 host removal that releases unsettled runs (W4).

import { screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { createHostCommands } from "@/data/http/host-commands";
import { mapHost } from "@/data/http/hosts";
import { renderWithApp } from "@/test/render";
import { HostCard } from "./HostCard";

const host = mapHost({ id: "atlas", name: "Example", color: null, registrationRevision: 1, apiUrl: "http://agent.example.com", enabled: true, status: "offline", isEdge: false });
const first = "4f0228d5-65cd-45e9-86b7-225a077c5402", second = "dd0a51d6-e1d4-4330-9fe3-49e8eeb1abb6";
afterEach(() => { setAppLocale("de"); vi.restoreAllMocks(); });

/** The real host command decoder over the hub's DELETE answers, as EnvironmentRemovalBlocked marshals them. */
function hub(answers: { status: number; body: unknown }[]) {
  const sent: { method: string; body: unknown }[] = [];
  const fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    sent.push({ method: init?.method ?? "GET", body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const answer = answers.shift()!;
    return new Response(JSON.stringify(answer.body), { status: answer.status, headers: { "Content-Type": answer.status < 300 ? "application/json" : "application/problem+json" } });
  }) as typeof globalThis.fetch;
  const commands = createHostCommands("/api", { fetch, token: async () => "example" }, async () => {}, () => {});
  const adapter = createDemoAdapter();
  vi.spyOn(adapter, "removeHost").mockImplementation(commands.removeHost);
  return { adapter, sent };
}

async function openRemoval() {
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  const dialog = await screen.findByRole("alertdialog");
  await userEvent.click(within(dialog).getByRole("button", { name: "Remove host" }));
  return dialog;
}

it("B4.7 lists releasable runs and releases exactly them with the removal", async () => {
  setAppLocale("en-US");
  const { adapter, sent } = hub([
    { status: 409, body: { code: "environment.runs-unsettled", status: 409, runs: [
      { runId: first, type: "project.deploy", target: "Example stack", state: "outcome-unknown", releasable: true },
      { runId: second, type: "container.restart", target: "example-app", state: "outcome-unknown", releasable: true }] } },
    { status: 200, body: { success: true, data: { message: "Environment deleted successfully" } } },
  ]);
  renderWithApp(<HostCard host={host} system={undefined} stacks={undefined} containers={undefined} allIds={[host.id]} />, adapter);
  const dialog = await openRemoval();
  expect((await within(dialog).findByRole("alert")).textContent).toBe("Docklet cannot tell whether these runs finished on the host. Releasing marks them as released without checking their effects; then the host is removed.");
  const rows = within(dialog).getAllByRole("listitem");
  expect(rows.map((row) => row.textContent)).toEqual(["Example stackoutcome unknownOpen run", "example-appoutcome unknownOpen run"]);
  await userEvent.click(within(dialog).getByRole("button", { name: "Release runs and remove" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog") === null).toBe(true));
  expect(sent).toEqual([
    { method: "DELETE", body: undefined },
    { method: "DELETE", body: { releaseRuns: { runIds: [first, second], acknowledged: true } } },
  ]);
});

it("B4.7 lists a running run with open-run links and offers no confirmation", async () => {
  setAppLocale("en-US");
  const { adapter, sent } = hub([{ status: 409, body: { code: "run.busy", status: 409, runs: [
    { runId: first, type: "project.deploy", target: "Example stack", state: "running", releasable: false },
    { runId: second, type: "project.deploy", target: "Other stack", state: "outcome-unknown", releasable: true }] } }]);
  renderWithApp(<HostCard host={host} system={undefined} stacks={undefined} containers={undefined} allIds={[host.id]} />, adapter);
  const dialog = await openRemoval();
  expect((await within(dialog).findByRole("alert")).textContent).toBe("These runs are still active on the host. Wait until they finish, then remove the host.");
  expect(within(dialog).getAllByRole("button", { name: "Open run" }).length).toBe(2);
  expect(within(dialog).getAllByRole("listitem").map((row) => row.textContent)[0]).toBe("Example stackrunningOpen run");
  expect(within(dialog).queryByRole("button", { name: "Release runs and remove" }) === null).toBe(true);
  const confirm = within(dialog).getByRole("button", { name: "Remove host" }) as HTMLButtonElement;
  expect(confirm.disabled).toBe(true);
  await userEvent.click(confirm);
  expect(sent.length).toBe(1);
});

it("B4.7 shows the German removal refusal", async () => {
  setAppLocale("de");
  const { adapter } = hub([{ status: 409, body: { code: "environment.runs-unsettled", status: 409, runs: [
    { runId: first, type: "project.deploy", target: "Example stack", state: "outcome-unknown", releasable: true }] } }]);
  renderWithApp(<HostCard host={host} system={undefined} stacks={undefined} containers={undefined} allIds={[host.id]} />, adapter);
  await userEvent.click(screen.getByRole("button", { name: "Entfernen" }));
  const dialog = await screen.findByRole("alertdialog");
  await userEvent.click(within(dialog).getByRole("button", { name: "Host entfernen" }));
  expect((await within(dialog).findByRole("alert")).textContent?.startsWith("Docklet kann nicht feststellen, ob diese Läufe")).toBe(true);
  expect(within(dialog).getByRole("button", { name: "Läufe freigeben und entfernen" }) !== null).toBe(true);
});
