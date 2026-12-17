// Source: docklet-next/issues/646
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-17
// License: Apache-2.0
// Deviations: Original M62 reproduction attempt of #646 B5.2 with the real overview table (resize path; green on main, kept as guard).

import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { IntlProvider } from "use-intl";

import { catalogs } from "@/app/i18n/catalog";
import { OverviewTable } from "./overview-table";

let available = 600;
let widths: Record<string, number> = {};
const observers: (() => void)[] = [];

beforeEach(() => {
  observers.length = 0;
  vi.stubGlobal("ResizeObserver", class {
    constructor(private readonly callback: () => void) { observers.push(() => this.callback()); }
    observe() {}
    disconnect() {}
  });
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(function (this: HTMLElement) {
    return this.dataset.slot === "overview-fit" ? available : 0;
  });
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    // The measured element is the table (table or condensed) or the cards wrapper.
    return new DOMRect(0, 0, widths[this.getAttribute("data-view") ?? ""] ?? 0, 100);
  });
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

function Table({ fitKey }: { fitKey: string }) {
  return <IntlProvider locale="en-US" messages={catalogs["en-US"]} timeZone="UTC">
    <OverviewTable fitKey={fitKey} columns={() => [{ id: "name", label: "Name" }]} dense={false} selecting={false} actionsLabel="Actions">{() => null}</OverviewTable>
  </IntlProvider>;
}

it("B5.2 real overview table: resize remeasures in cards, then a fit key change returns to a table that fits (#646)", () => {
  widths = { table: 700, condensed: 650, cards: 500 };
  const { container, rerender } = render(<Table fitKey="rows-a" />);
  const view = () => container.querySelector("[data-slot=overview-fit]")!.getAttribute("data-view");
  expect(view()).toBe("cards");
  // The container shrinks while cards show: each resize measures the current view.
  for (const w of [580, 560, 540]) { available = w; act(() => { for (const o of [...observers]) o(); }); }
  expect(view()).toBe("cards");
  // New rows are narrower and the table fits again: the new key starts from the widest view.
  widths = { table: 520, condensed: 500, cards: 480 };
  rerender(<Table fitKey="rows-b" />);
  expect(view()).toBe("table");
});
