// Source: docklet-next/issues/866
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 translator cache regression.

import { expect, it, vi } from "vitest";
import { createTranslator } from "use-intl";
import { activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import { renderRun } from "@/data/message-code";
import { outputFallback } from "./output-view-store";

vi.mock("use-intl", async (original) => {
  const actual = await original<typeof import("use-intl")>();
  return { ...actual, createTranslator: vi.fn(actual.createTranslator) };
});

it("N8 caches the fallback translator per locale while retaining specific refusal diagnosis", () => {
  vi.mocked(createTranslator).mockClear();
  const coded = mapActivitySummary({ ...activity("direct"), status: "failed", error: "run.busy", messageCode: "run.busy" });
  for (const locale of ["en-US", "de", "en-US", "de"] as const) {
    expect(outputFallback(renderRun(coded, locale), true, locale, "activity.runtime.busyBody", true).open).toBe(false);
  }
  expect(createTranslator).toHaveBeenCalledTimes(2);
});
