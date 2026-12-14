// Source: docklet-next/issues/864
// Revision: 126684e475e356d474a2e0e6f67c97babc0a3ea7
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 tests for the calm UI primitives.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";

import { helpStore, setHelpMode } from "@/shared/preferences/help-store";
import { renderWithApp } from "@/test/render";

import { InfoHint } from "./info-hint";
import { PageHeader } from "./page";
import { TruncatedList } from "./truncated-list";

afterEach(() => {
  helpStore.reset();
  localStorage.clear();
});

const items = (n: number) => Array.from({ length: n }, (_, i) => ({ key: `p${i}`, text: `80${i}:80${i}/tcp` }));

describe("InfoHint", () => {
  it("renders with explanations off and toggles on click, closes on Escape", async () => {
    setHelpMode("off");
    renderWithApp(<InfoHint title="Updates">Install manually or restore later.</InfoHint>);
    const trigger = screen.getByRole("button", { name: /Updates/ });
    // A tap without hover (touch) toggles; userEvent's hover could open it first under load.
    fireEvent.pointerDown(trigger); fireEvent.click(trigger);
    expect((await screen.findByRole("tooltip")).textContent).toContain("Install manually");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("tooltip")).toBeNull());
  });
});

describe("TruncatedList", () => {
  it("shows two entries and a +N button that lists every entry", async () => {
    renderWithApp(<TruncatedList items={items(5)} />);
    expect(document.querySelectorAll('[data-slot="truncated-item"]').length).toBe(2);
    const more = screen.getByRole("button", { name: /3/ });
    expect(more.textContent).toBe("+3");
    expect(more.getAttribute("aria-label")).toContain("804:804/tcp");
    await userEvent.click(more);
    const all = await waitFor(() => {
      const list = document.querySelector('[data-slot="truncated-all"]');
      if (!list) throw new Error("list not open");
      return list as HTMLElement;
    });
    expect(within(all).getAllByRole("listitem").map((li) => li.textContent)).toEqual(items(5).map((i) => i.text));
    // A long list stays inside the viewport and its scroll region takes focus for keyboard scrolling (closing review C2).
    expect([all.getAttribute("aria-label"), document.activeElement === all, all.className.includes("overflow-y-auto"), all.className.includes("--radix-popover-content-available-height")])
      .toEqual(["Alle 5 Einträge", true, true, true]);
    // The popover itself opens as a named dialog (closing verify V1).
    expect(screen.queryByRole("dialog", { name: "Alle 5 Einträge" }) !== null).toBe(true);
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(document.querySelector('[data-slot="truncated-all"]')).toBeNull());
    expect(document.activeElement === more).toBe(true);
  });

  it("shows three entries in full", () => {
    renderWithApp(<TruncatedList items={items(3)} />);
    expect(document.querySelectorAll('[data-slot="truncated-item"]').length).toBe(3);
    expect(document.querySelector('[data-slot="truncated-more"]')).toBeNull();
  });
});

describe("PageHeader info mode", () => {
  it("moves the description into the info trigger and keeps the scope visible", async () => {
    renderWithApp(<PageHeader title="Stacks" info description="Stacks are Compose projects." scope="All hosts" />);
    expect(screen.getByRole("heading", { name: "Stacks" })).toBeTruthy();
    expect(screen.queryByText("Stacks are Compose projects.")).toBeNull();
    expect(screen.getByText("All hosts")).toBeTruthy();
    const info = screen.getByRole("button", { name: /About this page|Zu dieser Seite/ });
    fireEvent.pointerDown(info); fireEvent.click(info);
    expect((await screen.findByRole("tooltip")).textContent).toContain("Stacks are Compose projects.");
  });

  it("keeps the description as text without info mode", () => {
    renderWithApp(<PageHeader title="Stacks" description="Stacks are Compose projects." />);
    expect(screen.getByText("Stacks are Compose projects.")).toBeTruthy();
    expect(document.querySelector('[data-slot="info-hint"]')).toBeNull();
  });
});
