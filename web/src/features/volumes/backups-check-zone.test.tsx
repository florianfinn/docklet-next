// Source: docklet-next/issues/475
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-17
// License: Apache-2.0
// Deviations: Original M62 hub-zone coverage for the volume backup target check time.

import { screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import BackupsPage from "./BackupsPage";

const at = "2026-01-02T03:00:00Z";
afterEach(() => setAppLocale("de"));

it.each(["en-US", "de"] as const)("B2.1 the volume backup target check shows the hub wall time in %s (#883)", async (locale) => {
  setAppLocale(locale);
  const demo = createDemoAdapter();
  const settings = await demo.getSettings();
  const host = (await demo.listHosts())[0]!;
  const target = { id: "t-check", name: "Archive", kind: "local" as const, hostId: host.id, path: "/archive", hasSecret: false, createdAt: at, configVersion: 1, checks: [{ hostId: host.id, at, ok: true, configVersion: 1, setVersion: 1, activityId: "check", earlierSettings: false }], delivery: [] };
  const adapter = { ...demo, getSettings: async () => ({ ...settings, general: { ...settings.general, timeZone: "Asia/Tokyo" } }), listBackupTargets: async () => [target] };
  renderWithApp(<BackupsPage />, adapter);
  // 03:00 UTC is 12:00 in Tokyo; the browser zone of the test process never gives noon here.
  const expected = locale === "de" ? "02.01.2026, 12:00" : "Jan 2, 2026, 12:00 PM";
  const card = (await screen.findByText("Archive")).parentElement!.parentElement!;
  await waitFor(() => expect(card.textContent).toContain(locale === "de" ? "Zuletzt erfolgreich getestet" : "Last test successful"));
  expect(card.textContent).toContain(expected);
});
