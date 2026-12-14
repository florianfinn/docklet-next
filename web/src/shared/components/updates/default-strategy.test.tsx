// Source: docklet-next/docs/design/image-versions-and-variable-updates.md
// Revision: fe164fe9fa4926915063cc6f0b0c9848c71ef21a
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original bilingual effective strategy and old-agent omission tests.

import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithApp } from "@/test/render";
import { setAppLocale } from "@/app/i18n/locale-store";
import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { updateEligibility } from "@/data/http/update-binding";
import { ServiceUpdateStrategies } from "./stack-update-dialog";

afterEach(() => setAppLocale("de"));

it.each(["en-US", "de"] as const)("summarizes and discloses the executor strategy and source in %s", async locale => {
  setAppLocale(locale);
  const services = updateEligibility({ services: [
    { service: "app", eligible: true, strategy: "tag", policySource: "default" },
    { service: "worker", eligible: true, strategy: "digest", policySource: "label" },
    { service: "older-agent", eligible: true },
  ] }).services;
  const t = catalogs[locale].common.stackUpdates;
  renderWithApp(<ServiceUpdateStrategies services={services} selection="*" stackId="direct~example" />);
  const summary = screen.getByText(t.strategySummary.replace("{summary}", t.strategyMixed));
  expect(summary.closest("details")?.open).toBe(false);
  expect(screen.getByText(t.strategyManualVersions) !== null).toBe(true);
  await userEvent.click(summary);
  expect(summary.closest("details")?.open).toBe(true);
  expect(screen.getByText(`${t.strategyTag} · ${t.strategyDefault}`) !== null).toBe(true);
  expect(screen.getByText(`${t.strategyDigest} · ${t.strategyLabel}`) !== null).toBe(true);
  expect(screen.queryByText("older-agent") === null).toBe(true);
  expect(screen.getByRole("link", { name: t.strategyEdit }).getAttribute("href")).toBe("/stacks/direct~example?tab=editor");
});
