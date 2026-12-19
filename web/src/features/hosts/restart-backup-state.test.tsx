// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 agent restart with an unreadable backup state (W5).

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import type { components } from "@/api/generated/schema";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createHttpAdapter } from "@/data/http/http-adapter";
import { mapHost } from "@/data/http/hosts";
import { renderWithApp } from "@/test/render";
import { HostSettingsDialog } from "./HostSettingsDialog";

type Restart = components["schemas"]["EnvironmentAgentRestartRun"];
const host = mapHost({ id: "example-host", name: "Example", color: null, registrationRevision: 1, apiUrl: "http://agent.example.com", enabled: true, status: "online", isEdge: false });
const settled = (code: Restart["code"]): Restart => ({ runId: "run-refused", createdAt: "2026-12-19T10:00:00Z", deadline: "2026-12-19T10:03:00Z", state: "failed", code, settledAt: "2026-12-19T10:00:02Z" });
afterEach(() => { vi.restoreAllMocks(); setAppLocale("de"); });

/** A stub hub with the producer's latest-restart and restart intake answers; records every restart POST. */
function stubHub(latest: Restart) {
  const posts: unknown[] = [];
  const fetcher = vi.fn(async (input: string | URL | Request, init?: RequestInit) => {
    const url = new URL(String(input), "https://hub.example.com");
    const json = (data: unknown, status = 200) => new Response(JSON.stringify({ success: true, data }), { status, headers: { "Content-Type": "application/json" } });
    if (url.pathname.endsWith("/agent/restarts/latest")) return json({ run: latest });
    if (url.pathname === "/api/auth/mode") return new Response("{}", { headers: { "Content-Type": "application/json", "X-CSRF-Token": crypto.randomUUID() } });
    if (url.pathname.endsWith("/agent/restart") && init?.method === "POST") {
      posts.push(init.body === undefined ? undefined : JSON.parse(String(init.body)));
      return json({ runId: "run-next", createdAt: "2026-12-19T10:01:00Z", deadline: "2026-12-19T10:04:00Z", state: "reserved" }, 202);
    }
    if (url.pathname === "/api/capabilities") return json([{ operationId: "restartAgent", available: true, resourceRef: { kind: "host", id: host.id } }]);
    return new Response(JSON.stringify({ success: true, data: [], pagination: { totalItems: 0 } }), { headers: { "Content-Type": "application/json" } });
  });
  return { fetcher: fetcher as unknown as typeof fetch, posts };
}

async function openAgentPanel(fetcher: typeof fetch, tab: string) {
  renderWithApp(<HostSettingsDialog host={host} component={undefined} open onOpenChange={() => {}} />, createHttpAdapter({ fetch: fetcher }));
  await userEvent.click(screen.getByRole("tab", { name: tab }));
}

it("B5.7 offers restart anyway for an unreadable backup state and sends one acknowledged POST", async () => {
  setAppLocale("en-US");
  const hub = stubHub(settled("host.backup-state-unknown"));
  await openAgentPanel(hub.fetcher, "Agent container");
  expect((await screen.findByRole("alert")).textContent).toBe("The agent could not read whether a backup or restore is running on this host, so it did not restart.");
  await userEvent.click(await screen.findByRole("button", { name: "Restart anyway" }));
  const confirm = await screen.findByRole("alertdialog", { name: "Restart agent on Example anyway?" });
  expect(hub.posts.length).toBe(0);
  await userEvent.click(within(confirm).getByRole("button", { name: "Restart anyway" }));
  await waitFor(() => expect(hub.posts).toEqual([{ acknowledgeBackupStateUnknown: true }]));
});

it("B5.7 never offers restart anyway for a proven busy host", async () => {
  setAppLocale("en-US");
  const hub = stubHub(settled("host.busy"));
  await openAgentPanel(hub.fetcher, "Agent container");
  expect((await screen.findByRole("alert")).textContent).toBe("Restart refused: a backup or restore is running on this host.");
  expect(screen.queryByRole("button", { name: "Restart anyway" }) === null).toBe(true);
  expect(hub.posts.length).toBe(0);
});

it("B5.7 names the unreadable backup state in German", async () => {
  setAppLocale("de");
  const hub = stubHub(settled("host.backup-state-unknown"));
  await openAgentPanel(hub.fetcher, "Agent-Container");
  expect((await screen.findByRole("alert")).textContent).toBe("Der Agent konnte nicht lesen, ob auf diesem Host eine Sicherung oder Wiederherstellung läuft, und hat nicht neu gestartet.");
  expect(await screen.findByRole("button", { name: "Trotzdem neu starten" }) !== null).toBe(true);
});
