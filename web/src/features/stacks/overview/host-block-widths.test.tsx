// Source: docklet-next/issues/861
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 host-block column opt-in regression.

import { waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";

import { simulationStore } from "@/data/demo/simulation";
import ContainersPage from "@/features/containers/ContainersPage";
import ImagesPage from "@/features/images/ImagesPage";
import VolumesPage from "@/features/volumes/VolumesPage";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderWithApp } from "@/test/render";

import StacksPage from "./StacksPage";

beforeEach(() => {
  simulationStore.set((s) => ({ ...s, latency: "instant", live: false }));
  preferencesStore.set((p) => ({
    ...p, stacksLayout: "hosts", containersLayout: "hosts", imagesLayout: "hosts", volumesLayout: "hosts",
  }));
});
afterEach(() => { preferencesStore.reset(); simulationStore.reset(); });

it.each([["Images", ImagesPage], ["Volumes", VolumesPage]] as const)("%s host blocks keep the unmodified overview table (B4.3)", async (_, Page) => {
  const { container } = renderWithApp(<Page />);
  const tables = () => [...container.querySelectorAll<HTMLTableElement>("[data-host-block] table")];
  await waitFor(() => expect(tables().length).toBeGreaterThan(0));
  for (const table of tables()) {
    expect([table.classList.contains("table-fixed"), table.querySelector("colgroup") !== null, table.style.minWidth]).toEqual([false, false, ""]);
  }
});

it.each([["Stacks", StacksPage], ["Containers", ContainersPage]] as const)("%s host blocks render the same column template across hosts", async (_, Page) => {
  const { container } = renderWithApp(<Page />);
  const tables = () => [...container.querySelectorAll<HTMLTableElement>("[data-host-block] table")];
  await waitFor(() => expect(tables().length).toBeGreaterThan(1));
  const signature = (table: HTMLTableElement) => [...table.querySelectorAll<HTMLElement>("colgroup col")].map((col) => col.style.width);
  const expected = signature(tables()[0]!);
  expect(expected.some((width) => width.endsWith("rem"))).toBe(true);
  for (const table of tables()) {
    expect(signature(table)).toEqual(expected);
    expect(table.classList.contains("table-fixed")).toBe(true);
  }
});
