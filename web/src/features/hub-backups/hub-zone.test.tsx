// Source: docklet-next/issues/475
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 backup timestamp regression coverage.

import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import HubBackupsPage from "./HubBackupsPage";
import { RepositoryCard } from "@/features/settings/backups/RepositoryCard";
import { BackupTargetsSection } from "@/features/settings/sections/BackupTargetsSection";
const at = "2026-01-02T03:00:00Z";
afterEach(() => setAppLocale("de"));
it.each(["en-US", "de"] as const)("B2.1 backups and check results use hub wall times in %s", async locale => {
  setAppLocale(locale);
  const demo = createDemoAdapter();
  const settings = await demo.getSettings();
  const host = { ...(await demo.listHosts())[0]!, status: "online" as const };
  const run = { ...(await demo.listHubBackups())[0]!, createdAt: at };
  const repository = { ...await demo.getBackupRepository(host.id), lastCheck: { initialized: true, ok: true, at } };
  const adapter = { ...demo, getSettings: async () => ({ ...settings, general: { ...settings.general, timeZone: "Asia/Tokyo" } }), listHubBackups: async () => [run], listHosts: async () => [host], getBackupRepository: async () => repository };
  const target = { id: "t-check", name: "Archive", kind: "local" as const, hostId: host.id, path: "/archive", hasSecret: false, createdAt: at, configVersion: 1, checks: [{ hostId: host.id, at, ok: true, configVersion: 1, setVersion: 1, activityId: "check", earlierSettings: false }], delivery: [] };
  adapter.listBackupTargets = async () => [target];
  const view = renderWithApp(<HubBackupsPage />, adapter);
  const expected = locale === "de" ? "02.01.2026, 12:00:00" : "01/02/2026, 12:00:00 PM";
  await screen.findByText(run.id);
  expect(screen.getByText(expected).textContent).toBe(expected);
  await userEvent.click(screen.getByRole("button", { name: locale === "de" ? "Wiederherstellen" : "Restore" }));
  expect((await screen.findByRole("dialog")).textContent).toContain(expected);
  view.unmount();
  renderWithApp(<><RepositoryCard host={host} recovery={() => {}} /><BackupTargetsSection /></>, adapter);
  await screen.findByText("Archive");
  const cards = screen.getAllByRole("article");
  for (const card of cards) expect((await within(card).findByText(new RegExp("12:00:00"))).textContent).toContain(expected);
});
