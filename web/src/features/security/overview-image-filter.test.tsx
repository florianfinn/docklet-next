// Source: docklet-next/web/src/features/security/overview-image-filter.test.tsx
// Revision: 9f4a95fb3ad83d7aa7cb5bbf03a1fa7fbbcc1d1a
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original overview per-image rows that open the findings table filtered to that image.

import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import { simulationStore } from "@/data/demo/simulation";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import type { Finding, ScannedImage } from "@/domain/model";
import { renderRoutes, renderWithApp } from "@/test/render";

import SecurityPage from "./SecurityPage";
import { FindingsTab, OverviewTab } from "./SecurityTabs";

// The scan reports a different image name than the inventory reference, as for untagged images.
const findings = [
  { id: "CVE-2026-1001", severity: "high", pkg: "first", installed: "1.0.0", fixedIn: "2.0.0", image: "registry.example.com/app:1.0.0", imageId: "image-a", hostId: "example", cvss: 8.1, title: "First" },
  { id: "CVE-2026-1002", severity: "low", pkg: "second", installed: "1.0.0", image: "registry.example.com/other:2.0.0", imageId: "image-b", hostId: "example", cvss: 2.1, title: "Second" },
] as Finding[];
const image = (id: string, ref: string, high: number, low: number): ScannedImage => ({ id: `example~${id}`, ref, hostId: "example", usage: "running", status: "completed", counts: { critical: 0, high, medium: 0, low, unknown: 0 }, scannedAt: "2026-12-04T03:00:00Z" });
const images = [image("image-a", "registry.example.com/app@<none>", 1, 0), image("image-b", "registry.example.com/other:2.0.0", 0, 1), image("image-c", "clean:1", 0, 0)];
const hosts = new Map([["example", { ...HOSTS[0]!, id: "example", name: "Example host" }]]);

describe("overview per-image rows", () => {
  it("open the findings filtered by the scanned image name and host; clean images stay plain", async () => {
    setAppLocale("en-US");
    const onImage = vi.fn();
    renderWithApp(<OverviewTab images={images} findings={findings} history={[]} stacks={[]} hosts={hosts} animate={false} onFocus={vi.fn()} onImage={onImage} />);
    const section = screen.getByText(catalogs["en-US"].security.perImage).parentElement!;
    const rows = [...section.querySelectorAll("li")];
    expect(rows.map((row) => !!row.querySelector("button"))).toEqual([true, true, false]);
    await act(async () => { rows[0]!.querySelector("button")!.click(); });
    expect(onImage.mock.calls).toEqual([[{ image: "app:1.0.0", host: "example" }]]);
  });

  it("initial filters restrict the findings table", () => {
    setAppLocale("en-US");
    renderWithApp(<FindingsTab findings={findings} hosts={hosts} highlight={null} initialFilters={{ image: "other:2.0.0", host: "example" }} />);
    expect(screen.queryAllByText("CVE-2026-1001").length).toBe(0);
    expect(screen.getAllByText("CVE-2026-1002").length > 0).toBe(true);
  });
});

describe("security page", () => {
  beforeEach(() => simulationStore.set((s) => ({ ...s, latency: "instant", live: false })));
  afterEach(() => { simulationStore.reset(); localStorage.clear(); setAppLocale("de"); });

  it("names the reason a host is missing and opens filtered findings from an image row", async () => {
    setAppLocale("en-US");
    const adapter = createDemoAdapter();
    const read = adapter.getSecurity.bind(adapter);
    let images: string[] = [];
    adapter.getSecurity = async (...args) => {
      const data = await read(...args);
      images = [...new Set(data.findings.map((f) => f.image))];
      return { ...data, unavailable: [{ hostId: data.images[0]!.hostId, code: "vulnerability.response-too-large" }] };
    };
    const { router } = renderRoutes([{ path: "/security", element: <SecurityPage /> }], ["/security"], adapter);
    const security = catalogs["en-US"].security;
    const alert = await screen.findByText((text) => text.endsWith(catalogs["en-US"].images.errors["vulnerability_response-too-large"]));
    expect(alert.textContent!.startsWith(security.hostUnavailable.split("{host}")[0]!)).toBe(true);
    const row = screen.getByText(security.perImage).parentElement!.querySelector("li button") as HTMLButtonElement;
    const ref = row.querySelector(".font-mono")!.textContent!;
    expect(images.length > 1 && images.includes(ref)).toBe(true);
    await userEvent.click(row);
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).get("tab")).toBe("findings"));
    const table = await waitFor(() => document.querySelector('[data-slot="security-table"]')!);
    // Only the clicked image's findings remain; every other scanned image name disappears from the table.
    expect(table.textContent!.includes(ref)).toBe(true);
    expect(images.filter((other) => other !== ref && table.textContent!.includes(other))).toEqual([]);
  });
});
