// Source: docklet-next/pull/776
// Revision: 9f4a95fb1bd9eab7ebd7e751841530406f87ab70
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original overview per-image rows that open the findings table scoped to that image.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { advisoryKey } from "@/data/vulnerability-advisory";
import { occurrenceSelectionKey } from "./advisory-selection";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import { simulationStore } from "@/data/demo/simulation";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import type { Finding, ScannedImage } from "@/domain/model";
import { renderRoutes, renderWithApp } from "@/test/render";

import SecurityPage from "./SecurityPage";
import { FindingsTab, OverviewTab } from "./SecurityTabs";
import { resolveScope } from "./finding-scope";

// Two images on one host share the short name app:1; an untagged third image is named differently by the scan.
const findings = [
  { id: "CVE-2026-1001", severity: "high", pkg: "first", installed: "1.0.0", fixedIn: "2.0.0", image: "registry.example.com/one/app:1", imageId: "image-a", hostId: "example", cvss: 8.1, title: "First" },
  { id: "CVE-2026-1002", severity: "low", pkg: "second", installed: "1.0.0", image: "registry.example.com/two/app:1", imageId: "image-b", hostId: "example", cvss: 2.1, title: "Second" },
  { id: "CVE-2026-1003", severity: "low", pkg: "third", installed: "1.0.0", image: "registry.example.com/three:2", imageId: "image-c", hostId: "example", cvss: 2.1, title: "Third" },
] as Finding[];
const image = (id: string, ref: string, high: number, low: number): ScannedImage => ({ id: `example~${id}`, ref, hostId: "example", usage: "running", status: "completed", counts: { critical: 0, high, medium: 0, low, unknown: 0 }, scannedAt: "2026-12-04T03:00:00Z" });
const images = [image("image-a", "registry.example.com/one/app:1", 1, 0), image("image-b", "registry.example.com/two/app:1", 0, 1), image("image-c", "registry.example.com/three@<none>", 0, 1), image("image-d", "clean:1", 0, 0)];
const hosts = new Map([["example", { ...HOSTS[0]!, id: "example", name: "Example host" }]]);

describe("overview per-image rows", () => {
  it("pass host and scan image identity and leave clean images plain", async () => {
    setAppLocale("en-US");
    const onImage = vi.fn();
    renderWithApp(<OverviewTab images={images} findings={findings} history={[]} stacks={[]} hosts={hosts} animate={false} onFocus={vi.fn()} onImage={onImage} />);
    const rows = [...screen.getByText(catalogs["en-US"].security.perImage).parentElement!.querySelectorAll("li")];
    expect(rows.map((row) => !!row.querySelector("button"))).toEqual([true, true, true, false]);
    for (const row of rows.slice(0, 3)) await act(async () => { row.querySelector("button")!.click(); });
    expect(onImage.mock.calls.map(([scope]) => scope)).toEqual([
      { kind: "image", hostId: "example", image: "image-a" },
      { kind: "image", hostId: "example", image: "image-b" },
      { kind: "image", hostId: "example", image: "image-c" },
    ]);
    // The scope label uses the scan's image name like the findings table.
    expect(["image-a", "image-c"].map((id) => resolveScope({ kind: "image", hostId: "example", image: id }, images, findings).label)).toEqual(["app:1", "three:2"]);
  });

  it("a scope keeps only its own image even when another image has the same short name", async () => {
    setAppLocale("en-US");
    const onClear = vi.fn();
    renderWithApp(<FindingsTab findings={findings} hosts={hosts} highlight={null} scope={resolveScope({ kind: "image", hostId: "example", image: "image-b" }, images, findings)} onClearScope={onClear} />);
    const table = document.querySelector('[data-slot="security-table"]')!;
    expect(["CVE-2026-1001", "CVE-2026-1002", "CVE-2026-1003"].map((id) => table.textContent!.includes(id))).toEqual([false, true, false]);
    await userEvent.click(screen.getByRole("button", { name: catalogs["en-US"].security.imageScope.clear }));
    expect(onClear.mock.calls.length).toBe(1);
  });
});

describe("security page", () => {
  beforeEach(() => simulationStore.set((s) => ({ ...s, latency: "instant", live: false })));
  afterEach(() => { simulationStore.reset(); localStorage.clear(); setAppLocale("de"); });

  it("names a missing host's reason, scopes findings to a clicked image and drops the scope for another overview target", async () => {
    setAppLocale("en-US");
    const adapter = createDemoAdapter();
    const read = adapter.getSecurity.bind(adapter);
    let all: Finding[] = [];
    adapter.getSecurity = async (...args) => {
      const data = await read(...args);
      all = data.findings;
      return { ...data, unavailable: [{ hostId: data.images[0]!.hostId, code: "vulnerability.response-too-large" }] };
    };
    const { router } = renderRoutes([{ path: "/security", element: <SecurityPage /> }], ["/security"], adapter);
    const security = catalogs["en-US"].security;
    const alert = await screen.findByText((text) => text.endsWith(catalogs["en-US"].images.errors["vulnerability_response-too-large"]));
    expect(alert.textContent!.startsWith(security.hostUnavailable.split("{host}")[0]!)).toBe(true);

    const row = screen.getByText(security.perImage).parentElement!.querySelector("li button") as HTMLButtonElement;
    const ref = row.querySelector(".font-mono")!.textContent!;
    const own = all.filter((f) => f.image === ref);
    const other = all.find((f) => f.image !== ref)!;
    expect(own.length > 0 && !!other).toBe(true);
    row.focus();
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).get("tab")).toBe("findings"));
    await waitFor(() => expect(document.activeElement?.getAttribute("role")).toBe("tab"));
    expect(document.activeElement?.textContent?.includes(security.tabs.findings)).toBe(true);
    const table = () => document.querySelector('[data-slot="security-table"]')!.textContent!;
    expect(document.querySelector('[data-slot="image-scope"]') !== null).toBe(true);
    expect(own.every((f) => table().includes(f.id)) && !table().includes(other.image)).toBe(true);

    // Back on the overview, a top finding of another image opens unscoped.
    await userEvent.click(screen.getByRole("tab", { name: security.tabs.overview }));
    const top = screen.getByText(security.top).parentElement!;
    const target = within(top).getAllByRole("button").find((button) => !button.textContent!.includes(ref.split("/").pop()!))!;
    await userEvent.click(target);
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).get("tab")).toBe("findings"));
    expect(document.querySelector('[data-slot="image-scope"]')).toBe(null);
    expect(table().includes(target.querySelector(".font-mono")!.textContent!)).toBe(true);
  });

  it.each(["history", "advisory link"] as const)("ends the image scope when the URL leaves it (%s)", async (via) => {
    setAppLocale("en-US");
    const adapter = createDemoAdapter();
    const all = (await adapter.getSecurity()).findings;
    const { router } = renderRoutes([{ path: "/security", element: <SecurityPage /> }], ["/security"], adapter);
    const security = catalogs["en-US"].security;
    const row = (await screen.findByText(security.perImage)).parentElement!.querySelector("li button") as HTMLButtonElement;
    const ref = row.querySelector(".font-mono")!.textContent!;
    await userEvent.click(row);
    await waitFor(() => expect(document.querySelector('[data-slot="image-scope"]') !== null).toBe(true));
    const other = all.find((f) => f.image !== ref)!;
    if (via === "history") {
      // Navigation that bypasses the tab handler, then back to findings.
      await act(async () => { await router.navigate("/security?tab=images"); });
      await userEvent.click(screen.getByRole("tab", { name: security.tabs.findings }));
    } else {
      await act(async () => { await router.navigate(`/security?tab=findings&finding=${encodeURIComponent(advisoryKey(other.id))}`); });
    }
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).get("tab")).toBe("findings"));
    expect(document.querySelector('[data-slot="image-scope"]')).toBe(null);
    expect(document.querySelector('[data-slot="security-table"]')!.textContent!.includes(other.image)).toBe(true);
  });

  it("resolves advisory links like the findings table: a legacy id inside the scope keeps it, an occurrence outside ends it", async () => {
    setAppLocale("en-US");
    const adapter = createDemoAdapter();
    const read = adapter.getSecurity.bind(adapter);
    // The first finding's advisory also affects another image on the same host.
    adapter.getSecurity = async (...args) => {
      const data = await read(...args);
      const [first] = data.findings;
      const other = data.findings.find((f) => f.hostId === first!.hostId && f.image !== first!.image)!;
      return { ...data, findings: [...data.findings, { ...other, id: first!.id, pkg: "shared-package" }] };
    };
    const all = (await adapter.getSecurity()).findings;
    const shared = all[0]!;
    const elsewhere = all.at(-1)!;
    expect(elsewhere.id === shared.id && elsewhere.image !== shared.image).toBe(true);
    const { router } = renderRoutes([{ path: "/security", element: <SecurityPage /> }], ["/security"], adapter);
    const security = catalogs["en-US"].security;
    const rows = [...(await screen.findByText(security.perImage)).parentElement!.querySelectorAll("li button")] as HTMLButtonElement[];
    const row = rows.find((button) => button.querySelector(".font-mono")!.textContent === shared.image)!;
    await userEvent.click(row);
    await waitFor(() => expect(document.querySelector('[data-slot="image-scope"]') !== null).toBe(true));
    // The scope lives in the URL; links that carry it keep it unless their target lies outside.
    const scope = new URLSearchParams(router.state.location.search).get("scope")!;
    await act(async () => { await router.navigate(`/security?tab=findings&scope=${encodeURIComponent(scope)}&finding=${encodeURIComponent(shared.id)}`); });
    expect(document.querySelector('[data-slot="image-scope"]') !== null).toBe(true);
    const occ = occurrenceSelectionKey({ host: elsewhere.hostId, imageId: elsewhere.imageId ?? "", package: elsewhere.pkg, installed: elsewhere.installed, class: "", type: "" });
    await act(async () => { await router.navigate(`/security?tab=findings&scope=${encodeURIComponent(scope)}&finding=${encodeURIComponent(advisoryKey(shared.id))}&occ=${encodeURIComponent(occ)}`); });
    await waitFor(() => expect(document.querySelector('[data-slot="image-scope"]')).toBe(null));
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).has("scope")).toBe(false));
  });
});

describe("security availability (B4.1)", () => {
  const security = catalogs["en-US"].security;
  const missing = [
    { hostId: "example", code: "vulnerability.response-too-large" },
    { hostId: "second", code: "vulnerability.storage-unavailable" },
  ];
  beforeEach(() => {
    setAppLocale("en-US");
    simulationStore.set((s) => ({ ...s, latency: "instant", live: false }));
  });
  afterEach(() => { setAppLocale("de"); simulationStore.reset(); });

  function setup(state: "unavailable" | "disabled" | "never-scanned" | "error" | "partial") {
    const adapter = createDemoAdapter();
    adapter.listHosts = async () => [{ ...hosts.get("example")! }, { ...hosts.get("example")!, id: "second", name: "Second host" }];
    adapter.getSecurity = async () => {
      if (state === "error") throw new Error("Read failed");
      return {
        enabled: state !== "disabled",
        schedule: { mode: "manual" },
        findings: [], history: [],
        unavailable: state === "unavailable" ? missing : state === "partial" ? missing.slice(1) : [],
        images: state === "unavailable" ? [{ ...images[0]!, unavailable: true }] : state === "partial" ? images
          : state === "never-scanned" ? [{ ...images[0]!, status: "pending", scannedAt: "", counts: { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 } }] : [],
      };
    };
    const runScan = vi.spyOn(adapter, "runScan").mockResolvedValue("example-scan");
    renderWithApp(<SecurityPage />, adapter);
    return runScan;
  }

  it("uses one named empty state only when every scoped host is unavailable", async () => {
    const runScan = setup("unavailable");
    const empty = await screen.findByRole("region", { name: security.scanUnavailable });
    expect(within(empty).getAllByRole("listitem").map((row) => row.textContent)).toEqual([
      security.hostUnavailable.replace("{host}", "Example host") + " " + catalogs["en-US"].images.errors["vulnerability_response-too-large"],
      security.hostUnavailable.replace("{host}", "Second host") + " " + catalogs["en-US"].images.errors["vulnerability_storage-unavailable"],
    ]);
    expect(screen.queryByRole("tablist") === null).toBe(true);
    expect(screen.getAllByRole("button", { name: security.scan })).toHaveLength(1);
    await userEvent.click(within(empty).getByRole("button", { name: security.scan }));
    expect(runScan).toHaveBeenCalledWith({ hostIds: [] });
    // The failed batch's retained image rows keep their diagnostics one disclosure away (closing review C1).
    const retained = screen.queryByRole("button", { name: security.retainedImages.replace("{count, number}", "1") });
    expect(retained !== null).toBe(true);
    await userEvent.click(retained!);
    const table = screen.getByRole("table");
    expect([within(table).getAllByText(images[0]!.ref).length > 0, within(table).getAllByText(security.scanUnavailable).length > 0]).toEqual([true, true]);
  });

  it.each(["disabled", "never-scanned", "error", "partial"] as const)("preserves the %s state and its own actions", async (state) => {
    setup(state);
    if (state === "disabled") {
      expect((await screen.findByRole("button", { name: security.off.enable })).hasAttribute("disabled")).toBe(false);
    } else if (state === "error") {
      expect(await screen.findAllByRole("button", { name: catalogs["en-US"].common.actions.retry })).toHaveLength(1);
    } else {
      await waitFor(() => {
        const tabs = screen.queryByRole("tab", { name: security.tabs.overview });
        const empty = screen.queryByRole("region", { name: security.scanUnavailable });
        expect(!!tabs || !!empty).toBe(true);
      });
      expect(screen.queryByRole("region", { name: security.scanUnavailable }) === null).toBe(true);
      const missingHost = catalogs["en-US"].images.errors["vulnerability_storage-unavailable"];
      if (state === "partial") {
        expect(screen.getByText((text) => text.endsWith(missingHost)) !== null).toBe(true);
      } else {
        expect(screen.queryByText((text) => text.endsWith(missingHost)) === null).toBe(true);
        expect(screen.getByRole("status").textContent).toBe(security.notScanned);
      }
      expect(screen.getByRole("button", { name: security.scan }).hasAttribute("disabled")).toBe(false);
    }
    expect(screen.queryByRole("region", { name: security.scanUnavailable }) === null).toBe(true);
  });
});
