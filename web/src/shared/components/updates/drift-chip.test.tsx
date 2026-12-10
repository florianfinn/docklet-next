// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original visible-service drift chip and update-count regression tests.

import { cleanup, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import { setAppLocale } from "@/app/i18n/locale-store";
import { summarizeUpdates } from "@/domain/updates";
import { StackUpdateIndicator } from "./update-indicator";

afterEach(() => { cleanup(); setAppLocale("de"); });
it.each(["unchecked", "current", "version"] as const)("shows drift alongside actionable %s information without changing update counts", async state => {
  setAppLocale("en-US");
  const stack = await createDemoAdapter().getStack("media");
  const base = stack.services[0]!;
  const drift = {...base, name: "drift", update: {state: "unchecked" as const, current: base.image, runningImageRefs: ["example.com/app:2"]}};
  const other = {...base, name: "other", update: state === "version" ? {state, current: base.image, latest: {...base.image, tag: "2"}, level: "minor" as const, checkedAt: "2026-12-10T00:00:00Z", registry: "example.com"} : {state, current: base.image, checkedAt: "2026-12-10T00:00:00Z", registry: "example.com"}};
  const services = state === "unchecked" ? [drift] : [drift, other];
  renderWithApp(<StackUpdateIndicator name="Example" services={services}/>);
  const badge = screen.getByText("Runs a different image");
  expect(badge.closest('[data-tone="warn"]') !== null).toBe(true);
  expect(screen.queryByText("Not checked") === null).toBe(true);
  expect(screen.queryByText("Current") === null).toBe(true);
  expect(summarizeUpdates(services).pending).toBe(state === "version" ? 1 : 0);
  if (state === "version") expect(screen.queryByText(/1 update/) !== null).toBe(true);
});
