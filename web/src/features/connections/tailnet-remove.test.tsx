// Source: docklet-next/issues/886
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original removal flow coverage for the saved Tailscale credential.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { TailnetConnection } from "./TailnetConnection";
import { connectedStatus, peerHost, tailnetFixture } from "./tailnet.test-support";

beforeEach(() => setAppLocale("en-US"));
afterEach(() => { setAppLocale("de"); vi.restoreAllMocks(); });

const path = "/api/settings/connections/tailnet";
const footer = () => document.querySelector<HTMLElement>('[data-slot="tailnet-connection"] footer')!;

it.each([
  ["en-US", "Remove credential…", "Remove credential", "2 hosts use this route and lose their connection", "stays valid at Tailscale until you revoke it there", "Client ID"],
  ["de", "Zugangsdaten entfernen…", "Zugangsdaten entfernen", "2 Hosts nutzen diesen Weg und verlieren die Verbindung", "bleiben bei Tailscale gültig, bis du sie dort widerrufst", "Client-ID"],
] as const)("removes the credential after a confirmation and refreshes settings, status and form in %s", async (locale, open, confirm, hosts, revoke, clientId) => {
  setAppLocale(locale);
  const f = tailnetFixture();
  f.state.rows = ["a", "b"].map((id) => ({ ...peerHost, id: `example-agent-${id}`, name: `Example agent ${id}` }));
  renderWithApp(<TailnetConnection />, f.adapter);
  await waitFor(() => expect(f.requests.includes("/api/environments")).toBe(true));
  await userEvent.click(await screen.findByRole("button", { name: open }));
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog.textContent).toContain(hosts);
  expect(dialog.textContent).toContain(revoke);
  expect(f.writes).toHaveLength(0);
  await userEvent.click(within(dialog).getByRole("button", { name: confirm }));
  await waitFor(() => expect(screen.queryByRole("alertdialog") === null).toBe(true));
  expect(f.writes).toEqual([{ path, body: {}, method: "DELETE" }]);
  // Status: the shared observation is off. Settings: the cached read model no longer offers the removal or a saved secret.
  expect(f.adapter.tailnet!.current()?.connection.state).toBe("off");
  expect(within(footer()).queryByRole("button", { name: open }) === null).toBe(true);
  expect((screen.getByLabelText(clientId) as HTMLInputElement).value).toBe("");
  const secret = document.querySelector<HTMLInputElement>("#tailnet-secret")!;
  expect(secret.value).toBe("");
  expect(secret.readOnly).toBe(false);
});

it("starts over with an empty form after removing a manual key", async () => {
  const f = tailnetFixture({ ...connectedStatus(), mode: "manual", provisioning: { state: "not-applicable" } });
  delete f.state.settings.clientId;
  renderWithApp(<TailnetConnection />, f.adapter);
  await userEvent.click(await screen.findByRole("button", { name: "Remove credential…" }));
  await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Remove credential" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog") === null).toBe(true));
  const secret = await screen.findByLabelText("Client secret") as HTMLInputElement;
  expect(secret.value).toBe("");
  expect(secret.readOnly).toBe(false);
  expect(screen.queryByRole("button", { name: "Remove credential…" }) === null).toBe(true);
});

it("keeps the credential and explains a refused removal", async () => {
  const f = tailnetFixture();
  const answer = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init) => init?.method === "DELETE" ? new Response(JSON.stringify({ status: 500, title: "Internal Server Error" }), { status: 500, headers: { "Content-Type": "application/problem+json" } }) : answer(input, init));
  renderWithApp(<TailnetConnection />, f.adapter);
  await userEvent.click(await screen.findByRole("button", { name: "Remove credential…" }));
  const dialog = await screen.findByRole("alertdialog");
  await userEvent.click(within(dialog).getByRole("button", { name: "Remove credential" }));
  await within(dialog).findByRole("alert");
  await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(within(footer()).queryByRole("button", { name: "Remove credential…" }) !== null).toBe(true);
  expect(f.adapter.tailnet!.current()?.connection.state).toBe("connected");
});

it("offers no removal without a saved credential or during first-run setup", async () => {
  const empty = tailnetFixture({ ...connectedStatus(), enabled: false, connection: { state: "off" } });
  empty.state.settings.secretConfigured = false;
  const view = renderWithApp(<TailnetConnection />, empty.adapter);
  await screen.findByRole("button", { name: "Reset…" });
  expect(screen.queryByRole("button", { name: "Remove credential…" }) === null).toBe(true);
  view.unmount();
  renderWithApp(<TailnetConnection setup />, tailnetFixture().adapter);
  await screen.findByRole("button", { name: "Continue" });
  expect(screen.queryByRole("button", { name: "Remove credential…" }) === null).toBe(true);
});
