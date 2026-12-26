// Source: docklet-next/issues/861
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 stack update dialog observation tests.

import { screen, within } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { mapUpdateInfo } from "@/data/http/update-mapping";
import { observation } from "@/data/http/update-observation.test-support";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import type { UpdateInfo } from "@/domain/model";
import { renderWithApp } from "@/test/render";

import { StackUpdateDialog } from "./stack-update-dialog";

afterEach(() => setAppLocale("de"));

it("only summarizes confirmed current checks and names every other result (B4.2)", async () => {
  setAppLocale("en-US");
  const f = updateFixture();
  const stack = await createDemoAdapter().getStack("media");
  const current = { repository: "example", tag: "1.0.0" };
  const registry = "docker.io", checkedAt = "2026-10-26T00:00:00Z";
  const checked = { current, registry, checkedAt };
  const cases: Record<string, UpdateInfo> = {
    confirmed: mapUpdateInfo(observation("current"), current, "example:1.0.0"),
    stale: { state: "current", ...checked, stale: true },
    incomplete: { state: "current", ...checked, incomplete: true },
    registryUnknown: { state: "unknown", current, checkedAt },
    notChecked: { state: "unchecked", current },
    localBuild: { state: "local", current },
    registryFailed: { state: "error", current, checkedAt, message: "", code: "registry.unavailable" },
    updated: mapUpdateInfo(observation("version"), current, "example:1.0.0"),
  };
  f.adapter.getStack = async (id) => ({
    ...stack, id, services: Object.entries(cases).map(([name, update]) => ({ ...stack.services[0]!, name, update })),
  });
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => undefined} />, f.adapter);

  const { stackUpdates: t, updates: states } = catalogs["en-US"].common;
  const list = await screen.findByRole("list", { name: t.serviceResults });
  const rows = within(list).getAllByRole("listitem");
  expect(rows).toHaveLength(7);
  expect(within(rows[0]!).queryByText("updated") !== null).toBe(true);
  expect(rows[0]!.querySelector("[data-slot=update-current]")?.textContent).toBe("1.0.0");
  const target = rows[0]!.querySelector("[data-slot=update-target]");
  expect([target?.textContent, target?.getAttribute("data-tone")]).toEqual(["1.1.0", "warn"]);
  expect(screen.getByText(/^No update:/).textContent).toBe("No update: confirmed");
  for (const [name, reason] of Object.entries({
    stale: t.checkStale, incomplete: states.descUnchecked, registryUnknown: states.descUnknown,
    notChecked: states.descUnchecked, localBuild: states.descLocal, registryFailed: catalogs["en-US"].images.errors.registry_unavailable,
  })) {
    expect(screen.getByText(name).nextElementSibling?.textContent).toBe(reason);
  }
  expect(screen.getByRole("combobox", { name: t.update }) !== null).toBe(true);
});
