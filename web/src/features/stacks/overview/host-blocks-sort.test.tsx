import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { catalogs } from "@/app/i18n/catalog";
import { renderWithApp } from "@/test/render";

import { blockMaxWidth, columnCount, packBlocks } from "@/shared/lib/host-block-grid";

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
    expect([grid().dataset.maxColumns, grid().style.maxWidth]).toEqual(["3", "calc(3 * 56rem + 2 * 4 * var(--spacing, 0.25rem))"]);
    await userEvent.click(screen.getByRole("radio", { name: /Advanced/ }));
    expect([grid().dataset.maxColumns, grid().style.maxWidth]).toEqual(["2", "calc(2 * 84rem + 1 * 4 * var(--spacing, 0.25rem))"]);
    await userEvent.click(screen.getByRole("radio", { name: /Compact/ }));
    // A search leaves one host block: the grid is one bounded block wide, not the whole row.
    await userEvent.type(screen.getByRole("searchbox", { name: /Stacks/ }), "Media");
    expect([document.querySelectorAll("[data-host-block]").length, grid().style.maxWidth]).toEqual([1, "calc(1 * 56rem + 0 * 4 * var(--spacing, 0.25rem))"]);
    // Issue #788: the layout probe carries the same cap, so a cap-only change resizes it and reaches the observer.
    const probe = document.querySelector<HTMLElement>('[data-slot="host-block-probe"]')!;
    expect(probe.style.maxWidth).toBe(grid().style.maxWidth);
  });

  // Measured blocks are placed absolutely, each below the currently shortest column, all with one column width.
  it("place measured blocks below the shortest column", async () => {
    const heights: Record<string, number> = { atlas: 600, boreal: 500, cedar: 400, delta: 400 };
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const height = heights[this.dataset.hostBlock ?? ""] ?? 40, width = this.dataset.slot === "host-block-grid" ? 1200 : 592;
      return { width, height, top: 0, left: 0, right: width, bottom: height, x: 0, y: 0, toJSON: () => ({}) };
    });
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    const grid = document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
    const place = (id: string) => { const b = document.querySelector<HTMLElement>(`[data-host-block="${id}"]`)!.style; return [b.position, b.width, b.left, b.top].join(" "); };
    expect([place("atlas"), place("boreal"), place("cedar"), place("delta"), grid.style.height]).toEqual(["absolute 592px 0px 0px", "absolute 592px 608px 0px", "absolute 592px 608px 516px", "absolute 592px 0px 616px", "1016px"]);
  });

  // Issue #781 R4-02: at a 20 px root the gap is 20 px like the width cap's gaps, so a capped column stays at 56rem.
  it("keep capped columns within the block width at a 20 px root", async () => {
    document.documentElement.style.fontSize = "20px";
    try {
      vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
        const width = this.dataset.slot === "host-block-grid" ? 3 * 1120 + 2 * 20 : 1120;
        return { width, height: 400, top: 0, left: 0, right: width, bottom: 400, x: 0, y: 0, toJSON: () => ({}) };
      });
      renderWithApp(<StacksPage />);
      await screen.findByRole("link", { name: "Stack Media öffnen" });
      const blocks = [...document.querySelectorAll<HTMLElement>("[data-host-block]")].map((b) => `${b.style.width} ${b.style.left}`);
      expect(blocks).toEqual(["1120px 0px", "1120px 1140px", "1120px 2280px", "1120px 0px"]);
    } finally {
      document.documentElement.style.fontSize = "";
    }
  });

  // Review R1-01: resizing blocks inside a block-only callback would be an undeliverable ResizeObserver loop; the probe one level up carries width and gap changes.
  it("resize blocks inside the observer callback only when the layout probe was delivered", async () => {
    const observers: { notify: ResizeObserverCallback; targets: Element[] }[] = [];
    vi.stubGlobal("ResizeObserver", class {
      targets: Element[] = [];
      constructor(notify: ResizeObserverCallback) { observers.push({ notify, targets: this.targets }); }
      observe(el: Element) { this.targets.push(el); }
      unobserve() {}
      disconnect() {}
    });
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const width = this.dataset.slot === "host-block-grid" ? 1200 : 592;
      return { width, height: 400, top: 0, left: 0, right: width, bottom: 400, x: 0, y: 0, toJSON: () => ({}) };
    });
    try {
      renderWithApp(<StacksPage />);
      await screen.findByRole("link", { name: "Stack Media öffnen" });
      const grid = document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
      const blocks = [...document.querySelectorAll<HTMLElement>("[data-host-block]")];
      const probe = document.querySelector<HTMLElement>('[data-slot="host-block-probe"]')!;
      const masonry = observers.findLast((o) => o.targets.includes(probe))!;
      expect(masonry.targets.includes(grid)).toBe(false);
      const deliver = (targets: Element[]) => masonry.notify(targets.map((target) => ({ target }) as ResizeObserverEntry), {} as ResizeObserver);
      const widths = () => [...new Set(blocks.map((b) => b.style.width))];
      expect(widths()).toEqual(["592px"]);
      // Should a gap change reach only the blocks, their widths wait for the next frame.
      document.documentElement.style.fontSize = "20px";
      deliver(blocks);
      expect(widths()).toEqual(["592px"]);
      frames.splice(0).forEach((f) => f(0));
      expect(widths()).toEqual(["1200px"]);
      // With the probe among the delivered targets the blocks are deeper, so their widths follow at once.
      document.documentElement.style.fontSize = "";
      deliver([probe, ...blocks]);
      expect(widths()).toEqual(["592px"]);
      // Issue #790: a root font change alone moves the rem-based minimum width; the 1rem probe reports it, so the widths follow at once.
      const remProbe = document.querySelector<HTMLElement>('[data-slot="host-block-probe-rem"]');
      expect(remProbe !== null && masonry.targets.includes(remProbe)).toBe(true);
      document.documentElement.style.fontSize = "20px";
      deliver([remProbe!, ...blocks]);
      expect([widths(), frames.length]).toEqual([["1200px"], 0]);
    } finally {
      document.documentElement.style.fontSize = "";
      vi.unstubAllGlobals();
    }
  });

  // Review R2-01: a block that grows in the same notification as a gap change is repacked at once at the current widths; only the new width waits a frame.
  it("repack a growing block at the current widths while a width change waits for the next frame", async () => {
    const observers: { notify: ResizeObserverCallback; targets: Element[] }[] = [];
    vi.stubGlobal("ResizeObserver", class {
      targets: Element[] = [];
      constructor(notify: ResizeObserverCallback) { observers.push({ notify, targets: this.targets }); }
      observe(el: Element) { this.targets.push(el); }
      unobserve() {}
      disconnect() {}
    });
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
    const heights: Record<string, number> = { atlas: 400, boreal: 400, cedar: 400, delta: 400 };
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const width = this.dataset.slot === "host-block-grid" ? 1200 : 592, height = heights[this.dataset.hostBlock ?? ""] ?? 40;
      return { width, height, top: 0, left: 0, right: width, bottom: height, x: 0, y: 0, toJSON: () => ({}) };
    });
    try {
      renderWithApp(<StacksPage />);
      await screen.findByRole("link", { name: "Stack Media öffnen" });
      const grid = document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
      const blocks = [...document.querySelectorAll<HTMLElement>("[data-host-block]")];
      const masonry = observers.findLast((o) => o.targets.includes(document.querySelector('[data-slot="host-block-probe"]')!))!;
      const place = () => blocks.map((b) => [b.dataset.hostBlock, b.style.width, b.style.left, b.style.top].join(" "));
      expect(place()).toEqual(["atlas 592px 0px 0px", "boreal 592px 608px 0px", "cedar 592px 0px 416px", "delta 592px 608px 416px"]);
      // Atlas expands its hidden rows while a larger root font widens the gap (20 px) and would need one 1,200 px column.
      heights.atlas = 600;
      document.documentElement.style.fontSize = "20px";
      masonry.notify(blocks.map((target) => ({ target }) as unknown as ResizeObserverEntry), {} as ResizeObserver);
      expect(place()).toEqual(["atlas 592px 0px 0px", "boreal 592px 608px 0px", "cedar 592px 608px 420px", "delta 592px 0px 620px"]);
      // Review R3-01: the grid grows in the same callback, so content below it is never covered.
      expect(grid.style.height).toBe("1020px");
      frames.splice(0).forEach((f) => f(0));
      expect(place()).toEqual(["atlas 1200px 0px 0px", "boreal 1200px 0px 620px", "cedar 1200px 0px 1040px", "delta 1200px 0px 1460px"]);
    } finally {
      document.documentElement.style.fontSize = "";
      vi.unstubAllGlobals();
    }
  });

  // Review R3-01: a growing block moves its neighbours and the grid height in the same callback, before paint.
  it("move blocks and the grid height in the callback when a block grows", async () => {
    const observers: { notify: ResizeObserverCallback; targets: Element[] }[] = [];
    vi.stubGlobal("ResizeObserver", class {
      targets: Element[] = [];
      constructor(notify: ResizeObserverCallback) { observers.push({ notify, targets: this.targets }); }
      observe(el: Element) { this.targets.push(el); }
      unobserve() {}
      disconnect() {}
    });
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
    const heights: Record<string, number> = { atlas: 400, boreal: 400, cedar: 400, delta: 400 };
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const width = this.dataset.slot === "host-block-grid" ? 1200 : 592, height = heights[this.dataset.hostBlock ?? ""] ?? 40;
      return { width, height, top: 0, left: 0, right: width, bottom: height, x: 0, y: 0, toJSON: () => ({}) };
    });
    try {
      renderWithApp(<StacksPage />);
      await screen.findByRole("link", { name: "Stack Media öffnen" });
      const grid = document.querySelector<HTMLElement>('[data-slot="host-block-grid"]')!;
      const blocks = [...document.querySelectorAll<HTMLElement>("[data-host-block]")];
      const masonry = observers.findLast((o) => o.targets.includes(document.querySelector('[data-slot="host-block-probe"]')!))!;
      expect(grid.style.height).toBe("816px");
      heights.cedar = 700;
      masonry.notify([{ target: blocks[2]! } as unknown as ResizeObserverEntry], {} as ResizeObserver);
      expect([blocks[3]!.style.left, blocks[3]!.style.top, grid.style.height, frames.length]).toEqual(["608px", "416px", "1116px", 0]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  // Issue #790 review R1-01: a sub-pixel root font change can move the column count without resizing any observed element.
  it("re-run the layout when the root font size changes without a ResizeObserver notification", async () => {
    vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const width = this.dataset.slot === "host-block-grid" ? 1200 : 592;
      return { width, height: 400, top: 0, left: 0, right: width, bottom: 400, x: 0, y: 0, toJSON: () => ({}) };
    });
    try {
      renderWithApp(<StacksPage />);
      await screen.findByRole("link", { name: "Stack Media öffnen" });
      const blocks = [...document.querySelectorAll<HTMLElement>("[data-host-block]")];
      const widths = () => [...new Set(blocks.map((b) => b.style.width))];
      expect(widths()).toEqual(["592px"]);
      document.documentElement.style.fontSize = "20px";
      await Promise.resolve();
      expect([widths(), frames.length]).toEqual([["1200px"], 0]);
    } finally {
      document.documentElement.style.fontSize = "";
      vi.unstubAllGlobals();
    }
  });

  it("stay a plain stack while nothing can be measured", async () => {
    renderWithApp(<StacksPage />);
    await screen.findByRole("link", { name: "Stack Media öffnen" });
    expect([...document.querySelectorAll<HTMLElement>("[data-host-block]")].every((b) => b.style.position === "" && b.style.top === "")).toBe(true);
  });

  it("pack each block below the shortest column in host order", () => {
    // Report: Ionos (short) and Local Docker side by side; Unraid belongs below Ionos, not below the taller block.
    expect(packBlocks([500, 1000, 1100], 2)).toEqual({ places: [{ column: 0, top: 0 }, { column: 1, top: 0 }, { column: 0, top: 516 }], height: 1616 });
    // Review R3 probe: 600/500/400/400 px in two columns fit in 1,016 px (balanced CSS columns needed 1,114 px).
    expect(packBlocks([600, 500, 400, 400], 2).height).toBe(1016);
    // Row by row would put the last block below the tall one (1,116 px); the shortest column keeps 1,000 px.
    expect(packBlocks([100, 1000, 100, 100], 2)).toEqual({ places: [{ column: 0, top: 0 }, { column: 1, top: 0 }, { column: 0, top: 116 }, { column: 0, top: 232 }], height: 1000 });
    expect(packBlocks([], 3)).toEqual({ places: [], height: 0 });
  });

  it("fit columns to the width, the mode's cap and the number of blocks", () => {
    expect([columnCount(1200, 576, 4, 3), columnCount(2400, 576, 4, 3), columnCount(2400, 576, 2, 3), columnCount(360, 576, 4, 3), columnCount(2400, 576, 9)]).toEqual([2, 3, 2, 1, 4]);
    expect([blockMaxWidth(5, 3, "56rem"), blockMaxWidth(1, 3, "56rem"), blockMaxWidth(4)]).toEqual(["calc(3 * 56rem + 2 * 4 * var(--spacing, 0.25rem))", "calc(1 * 56rem + 0 * 4 * var(--spacing, 0.25rem))", undefined]);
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
