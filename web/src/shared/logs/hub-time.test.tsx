// Source: docklet-next/issues/475
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 hub-zone regression coverage.

import { act, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/data/query-keys";
import { useTranslations } from "use-intl";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { useHubTimeZone } from "@/shared/hooks/use-hub-time-zone";
import { formatTime, setFormatTimeZone } from "@/domain/format";
import { renderWithApp } from "@/test/render";
import { formatLogSpan, formatLogStamp } from "./log-time";
import { localInput, parseInput } from "./pattern-range";

const at = "2026-01-02T03:00:00Z";
afterEach(() => { setAppLocale("de"); setFormatTimeZone("UTC"); });
it.each(["en-US", "de"] as const)("B2.1 central and log times use the hub zone in %s", (locale) => {
  setAppLocale(locale); setFormatTimeZone("Asia/Tokyo");
  expect(formatTime(at)).toBe(locale === "de" ? "12:00" : "12:00 PM");
  expect(formatLogStamp(Date.parse(at), false)).toBe(locale === "de" ? "12:00:00" : "12:00:00 PM");
});
it("B2.2 custom wall times share schedule validation and fold/gap conversion", () => {
  expect(localInput(Date.parse(at), "Asia/Tokyo")).toBe("2026-01-02T12:00");
  expect(new Date(parseInput("2026-01-02T12:00", "Asia/Tokyo")).toISOString()).toBe("2026-01-02T03:00:00.000Z");
  expect(new Date(parseInput("2026-10-25T02:30", "Europe/Berlin")).toISOString()).toBe("2026-10-25T00:30:00.000Z");
  expect(new Date(parseInput("2026-03-29T02:30", "Europe/Berlin")).toISOString()).toBe("2026-03-29T01:30:00.000Z");
  expect(Number.isNaN(parseInput("2026-02-31T12:00", "UTC"))).toBe(true);
});
it("B2.3 log span day boundaries use hub days", () => {
  setAppLocale("de"); setFormatTimeZone("Asia/Tokyo");
  expect(formatLogSpan(Date.parse("2026-01-02T14:59:00Z"), Date.parse("2026-01-02T15:01:00Z"))).toBe("02.01., 23:59:00 – 03.01., 00:01:00");
  expect(formatLogSpan(Date.parse("2026-01-02T23:59:00Z"), Date.parse("2026-01-03T00:01:00Z"))).toBe("03.01., 08:59:00 – 09:01:00");
});
it("B2.4 demo settings arrive before descendants format unchanged instants", async () => {
  setAppLocale("de");
  const demo = createDemoAdapter();
  let release!: (v: Awaited<ReturnType<typeof demo.getSettings>>) => void;
  const settings = await demo.getSettings();
  const pending = new Promise<typeof settings>(resolve => { release = resolve; });
  let client!: QueryClient;
  function Consumer() { client = useQueryClient(); useTranslations(); const zone = useHubTimeZone(); return <p data-testid="wall" data-zone={zone}>{formatTime(at)}</p>; }
  renderWithApp(<Consumer />, { ...demo, getSettings: () => pending });
  await act(async () => { release({ ...settings, general: { ...settings.general, timeZone: "Asia/Tokyo" } }); });
  await waitFor(() => expect(screen.getByTestId("wall").getAttribute("data-zone")).toBe("Asia/Tokyo"));
  expect(screen.getByTestId("wall").textContent).toBe("12:00");
  act(() => client.setQueryData(queryKeys.settings, { ...settings, general: { ...settings.general, timeZone: "America/New_York" } }));
  await waitFor(() => expect(screen.getByTestId("wall").getAttribute("data-zone")).toBe("America/New_York"));
  expect(screen.getByTestId("wall").textContent).toBe("22:00");
});

it.each([true, false])("B2.4 connected admin=%s reads fallback, fetched and saved zones synchronously", async isAdmin => {
  setAppLocale("de");
  const demo = createDemoAdapter();
  const settings = await demo.getSettings();
  let resolveZone!: (zone: string) => void;
  const pending = new Promise<string>(resolve => { resolveZone = resolve; });
  let client!: QueryClient;
  function Consumer() {
    client = useQueryClient(); useTranslations();
    const zone = useHubTimeZone();
    return <p data-testid="wall" data-zone={zone}>{formatTime(at)}</p>;
  }
  const adapter = { ...demo, kind: "http" as const, getCurrentUser: async () => ({ id: "viewer", username: "viewer", isAdmin, requiresPasswordChange: false }),
    getHubTimeZone: () => pending, getConnectedSettings: async () => ({ ...settings, general: { ...settings.general, timeZone: await pending } }) };
  renderWithApp(<Consumer />, adapter);
  expect(screen.getByTestId("wall").textContent).toBe("03:00");
  await act(async () => { resolveZone("Asia/Tokyo"); });
  await waitFor(() => expect(screen.getByTestId("wall").getAttribute("data-zone")).toBe("Asia/Tokyo"));
  expect(screen.getByTestId("wall").textContent).toBe("12:00");
  act(() => { if (isAdmin) client.setQueryData(queryKeys.connectedSettings, { ...settings, general: { ...settings.general, timeZone: "America/New_York" } });
    else client.setQueryData([...queryKeys.connectedSettings, "hub-time-zone"], "America/New_York"); });
  await waitFor(() => expect(screen.getByTestId("wall").getAttribute("data-zone")).toBe("America/New_York"));
  expect(screen.getByTestId("wall").textContent).toBe("22:00");
});
