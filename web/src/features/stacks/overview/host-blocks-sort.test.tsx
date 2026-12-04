import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { catalogs } from "@/app/i18n/catalog";
import { renderWithApp } from "@/test/render";

import { cappedGrid } from "@/shared/lib/host-block-grid";

import StacksPage from "./StacksPage";

beforeEach(() => {
  simulationStore.set((s) => ({ ...s, latency: "instant", live: false }));
  preferencesStore.set((p) => ({ ...p, stacksLayout: "hosts" }));
});

afterEach(() => {
  vi.restoreAllMocks();
  preferencesStore.reset();
  simulationStore.reset();
  localStorage.clear();
});

const atlasNames = () => within(screen.getByRole("region", { name: /Atlas/ })).getAllByRole("link", { name: /^Stack .+ öffnen$/ }).map((a) => a.textContent);

describe("stack host blocks", () => {
  it("sort through their table headers without a sort bar above the blocks", async () => {
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    const blocks = document.querySelector<HTMLElement>('[data-slot="host-blocks"]')!;
    expect([...blocks.querySelectorAll('[data-slot="host-block-actions"] button')].every((b) => b.textContent === "Auf Updates prüfen")).toBe(true);
    expect(blocks.querySelectorAll('[data-slot="host-block-actions"] button').length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: "Alle Hosts auf Updates prüfen" }) instanceof HTMLElement).toBe(true);
    expect([blocks.querySelector('[data-slot="card-sort-bar"]') === null, blocks.querySelector('[data-slot="host-block-sort"]') === null]).toEqual([true, true]);

    const atlas = screen.getByRole("region", { name: /Atlas/ });
    expect(atlasNames()).toEqual(["Home", "Media", "Paperless"]);
    await userEvent.click(within(atlas).getByRole("button", { name: "Nach Stack sortieren" }));
    await userEvent.click(within(atlas).getByRole("button", { name: "Nach Stack sortieren" }));
    // Header sorting applies to every block.
    expect(atlasNames()).toEqual(["Paperless", "Media", "Home"]);
    expect(within(atlas).getByRole("button", { name: "Nach Stack sortieren" }).closest("th")?.getAttribute("aria-sort")).toBe("descending");
  });

  it("offer a compact sort control in the header of blocks that fell back to cards", async () => {
    // Every block's table overflows its column, so all blocks fall back to cards.
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(300);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ width: 900, height: 40, top: 0, left: 0, right: 900, bottom: 40, x: 0, y: 0, toJSON: () => ({}) });
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    const blocks = document.querySelector<HTMLElement>('[data-slot="host-blocks"]')!;
    const atlas = screen.getByRole("region", { name: /Atlas/ });
    expect([atlas.getAttribute("data-view"), blocks.querySelector(':scope > div > [data-slot="card-sort-bar"]') === null]).toEqual(["cards", true]);

    expect(atlas.querySelector('[data-slot="host-block-actions"] button')?.textContent).toBe("Auf Updates prüfen");
    const header = within(atlas.querySelector<HTMLElement>("header")!);
    expect(atlasNames()).toEqual(["Home", "Media", "Paperless"]);
    // Radix Select opens from the keyboard under happy-dom.
    header.getByRole("combobox", { name: "Sortieren nach (Atlas)" }).focus();
    await userEvent.keyboard("{Enter}");
    await userEvent.click(await screen.findByRole("option", { name: "Stack" }));
    await userEvent.click(within(screen.getByRole("region", { name: /Atlas/ }).querySelector<HTMLElement>("header")!).getByRole("button", { name: "Sortierrichtung umkehren: Aufsteigend (Atlas)" }));
    expect(atlasNames()).toEqual(["Paperless", "Media", "Home"]);
    expect(within(screen.getByRole("region", { name: /Atlas/ }).querySelector<HTMLElement>("header")!).getByRole("button", { name: "Sortierrichtung umkehren: Absteigend (Atlas)" }) instanceof HTMLElement).toBe(true);
  });

  it("cap compact at three and advanced at two blocks per row and bound a lone host's width", async () => {
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    const grid = () => document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
    expect([grid().dataset.maxColumns, grid().style.maxWidth]).toEqual(["3", "calc(3 * 56rem + 2rem)"]);
    await userEvent.click(screen.getByRole("radio", { name: /Advanced/ }));
    expect([grid().dataset.maxColumns, grid().style.maxWidth]).toEqual(["2", "calc(2 * 84rem + 1rem)"]);
    await userEvent.click(screen.getByRole("radio", { name: /Compact/ }));
    // A search leaves one host block: the grid is one bounded block wide, not the whole row.
    await userEvent.type(screen.getByRole("searchbox", { name: /Stacks/ }), "Media");
    expect([document.querySelectorAll("[data-host-block]").length, grid().style.maxWidth]).toEqual([1, "calc(1 * 56rem + 0rem)"]);
  });

  const packed = async (height: number) => {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ width: 900, height, top: 0, left: 0, right: 900, bottom: height, x: 0, y: 0, toJSON: () => ({}) });
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    const grid = document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
    const spans = [...document.querySelectorAll<HTMLElement>("[data-host-block]")].map((b) => Number(b.style.gridRowEnd.replace("span ", "")));
    return { unit: parseFloat(grid.style.gridAutoRows), rowGap: grid.style.rowGap, spans };
  };

  it("pack blocks like masonry: each spans its measured height plus the gap", async () => {
    expect(await packed(240.4)).toEqual({ unit: 4, rowGap: "0px", spans: [65, 65, 65, 65] });
  });

  // Browsers cap a grid's tracks (Firefox at 10,000); tall blocks must neither exceed it nor overlap.
  it("keep even very tall blocks within a bounded number of grid tracks", async () => {
    const { unit, spans } = await packed(20_000);
    expect([spans.reduce((n, s) => n + s, 0) <= 5000 + spans.length, spans.every((s) => s * unit >= 20_016)]).toEqual([true, true]);
  });

  it("derive the column floor from the cap so no further column fits", () => {
    const style = cappedGrid(3, 5, "56rem");
    expect([style.gridTemplateColumns, style.maxWidth]).toEqual(["repeat(auto-fit, minmax(min(100%, max(var(--hb-min), calc((100% - 2rem) / 3))), 1fr))", "calc(3 * 56rem + 2rem)"]);
    expect(cappedGrid(2, 1).maxWidth).toBe(undefined);
  });
});

// AUTO-9: no stack anywhere keeps the first-run empty state; the header checks all hosts.
it("keeps the first-run empty state with the all-hosts check when no stack exists", async () => {
 const adapter = createDemoAdapter(), hosts = await adapter.listHosts();
 adapter.listHosts = async () => [hosts[0]!]; adapter.listStacks = async () => [];
 renderWithApp(<StacksPage />, adapter);
 expect((await screen.findByRole("button", { name: catalogs.de.stacks.hostCheck.all })) instanceof HTMLElement).toBe(true);
 await waitFor(() => expect(screen.queryByText(catalogs.de.stacks.emptyAll.title) !== null).toBe(true));
 expect(document.querySelectorAll('[data-slot="host-block-actions"]').length).toBe(0);
});
