// Source: docklet-next/issues/866
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 focus hints, cancellation and catalogue regressions.

import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderRun } from "@/data/message-code";
import { StackUpdatePanel } from "@/shared/components/updates/update-panel";
import { renderWithApp } from "@/test/render";
import { RunErrorBox, RunFocusBody } from "./RunFocus";
import { ActivityCenter } from "./ActivityCenter";
import { openActivity, activityStore } from "./activity-store";

afterEach(() => { cleanup(); activityStore.reset(); setAppLocale("de"); });

it.each(["en-US", "de"] as const)("N5 / S1 R3 %s uses a neutral restore hint and explains empty update details", (locale) => {
  setAppLocale(locale);
  const run = renderRun(mapActivitySummary({ ...activity("direct"), status: "failed" }), locale);
  const error = renderWithApp(<RunErrorBox run={{ ...run, restorePointId: "restore" }} focus />);
  expect(screen.getByRole("button", { name: new RegExp(catalogs[locale].activity.restorePoint) }) !== null).toBe(true);
  error.unmount();
  renderWithApp(<StackUpdatePanel detail services={[]} />);
  expect(screen.getByText(catalogs[locale].common.updates.titleStackUnchecked) !== null).toBe(true);
});

it.each(["project_deploy", "project_redeploy", "project_update"])("N6 only running deploy/redeploy adds the progress hint (%s)", (type) => {
  const coded = mapActivitySummary({ ...activity("direct"), type: type === "project_update" ? "project_deploy" : type, status: "running", step: "pull", metadata: { deployServices: { v: 1, services: [{ name: "app" }] } } });
  const run = renderRun(coded, "de");
  // Retain a producer projection when the consumer presents another action kind.
  const view = renderWithApp(<RunFocusBody run={type === "project_update" ? { ...run, kind: "update" } : run} now={0} />);
  expect(view.container.querySelector('[data-slot="run-status-block"] [data-slot="info-hint"]') !== null).toBe(type !== "project_update");
});

it("N7 shows the cancelled reason muted on the collapsed line", async () => {
  const coded = mapActivitySummary({ ...activity("direct", "cancelled"), status: "cancelled", error: "Operator cancelled this example" });
  const adapter = createDemoAdapter();
  adapter.listActions = async () => [coded]; adapter.subscribeActions = (push) => { push([coded]); return () => {}; };
  openActivity(); renderWithApp(<ActivityCenter />, adapter);
  await waitFor(() => {
    const row = document.getElementById("run-cancelled");
    expect(row?.querySelector('[data-slot="activity-run-trigger"]')?.getAttribute("aria-expanded")).toBe("false");
    const reason = row?.querySelector('[data-slot="activity-run-error"]');
    expect(reason?.textContent).toBe("Operator cancelled this example");
    expect(reason?.classList.contains("text-muted-foreground")).toBe(true);
  });
});
