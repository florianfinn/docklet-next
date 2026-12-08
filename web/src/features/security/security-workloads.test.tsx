// Source: docklet-next/issues/807
// Revision: ce76f788b01dac4b76510afb0e16cdf8cd17509c
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original M55 #807 workload identity: image consumers as stack/container links and the URL findings scope.

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import type { ContainerRow, ProjectRow } from "@/data/http/inventory-mapping";
import { mapImage } from "@/data/http/resource-mapping";
import { securityFixture } from "@/data/http/vulnerabilities.test-support";
import type { Finding, ScannedImage } from "@/domain/model";
import { imageWorkloads } from "@/domain/security-workloads";
import { renderRoutes, renderWithApp } from "@/test/render";

import { findingScopeHref, parseFindingScope, resolveScope, scopeParam } from "./finding-scope";
import SecurityPage from "./SecurityPage";
import { OverviewTab } from "./SecurityTabs";

afterEach(() => { setAppLocale("de"); localStorage.clear(); });

const at = "2026-12-08T03:00:00Z";
const inventory = { observedAt: at, stale: false } as Parameters<typeof mapImage>[4];
const project: ProjectRow = { id: "p-app", name: "app", status: "running", isArchived: false, runningCount: 2, serviceCount: 2, path: "/srv/projects/app", createdAt: at, updatedAt: at, tags: [], runtimeServices: [] };
const second: ProjectRow = { ...project, id: "p-jobs", name: "jobs", runningCount: 0, serviceCount: 1, path: "/srv/projects/jobs" };
const row = (id: string, labels: Record<string, string>, state = "running", origin: ContainerRow["origin"] = "compose"): ContainerRow => ({
  id, names: [`/${id}`], image: "example:1.0.0", imageId: "sha256:shared", imagePlatform: "unknown", command: "", created: 0, ports: [], labels, state, status: state === "running" ? "Up" : "Exited (0)",
  hostConfig: {}, networkSettings: { networks: {} }, mounts: [], autoUpdateEnabled: false, origin, originSource: "detected",
} as ContainerRow);
const containers = [
  row("app-web-1", { "com.docker.compose.project": "app", "com.docker.compose.service": "web" }, "exited"),
  row("app-web-2", { "com.docker.compose.project": "app", "com.docker.compose.service": "web" }),
  row("jobs-worker-1", { "com.docker.compose.project": "jobs", "com.docker.compose.service": "worker" }, "exited"),
  row("edge-db-1", { "com.docker.compose.project": "edge", "com.docker.compose.service": "authentik-postgres" }),
  row("standalone", {}, "running", "standalone"),
  row("agent", { "io.docklet.system": "agent" }),
];
const summary = { id: "sha256:shared", repo: "example", tag: "1.0.0", repoTags: ["example:1.0.0"], repoDigests: [], created: 1700000000, size: 1, virtualSize: 0, labels: {}, usageState: "known", protectionReasons: [], inUse: true,
  usedBy: [{ type: "container", id: "hidden", name: "hidden" }] } as unknown as Parameters<typeof mapImage>[0];

describe("image workloads from the real inventory producer", () => {
  it("group Docklet stack members, keep other containers one by one with their Compose project, and never link system users", () => {
    const image = mapImage(summary, "first", containers, [project, second], inventory);
    expect(imageWorkloads(image.consumers)).toEqual([
      { kind: "stack", id: "first~p-app", hostId: "first", name: "app", running: true },
      { kind: "stack", id: "first~p-jobs", hostId: "first", name: "jobs", running: false },
      { kind: "container", id: "first~edge-db-1", hostId: "first", name: "edge-db-1", project: "edge", service: "authentik-postgres", running: true },
      { kind: "container", id: "first~standalone", hostId: "first", name: "standalone", running: true },
    ]);
    // The hidden usage still marks the image used without becoming a link.
    expect(image.consumers.some((c) => c.containerId === "first~hidden" && c.system)).toBe(true);
  });

  it("reach getSecurity through the real HTTP producer for every consumer shape", async () => {
    const f = securityFixture();
    const previous = f.fetcher.getMockImplementation()!;
    // Raw hub shapes: two Docklet projects share the image (one with two replicas), a foreign Compose project,
    // a standalone container, Docklet's agent, an image used only by hidden system usage and one without consumers.
    const extend = (path: string, data: unknown[]): unknown[] => {
      if (path.endsWith("/projects")) return [...data, { ...(data[0] as object), id: "jobs", name: "jobs", path: "/srv/projects/jobs" }];
      if (path.endsWith("/containers")) {
        const base = data[0] as ContainerRow;
        const extra = (id: string, labels: Record<string, string>, origin: ContainerRow["origin"], state = "running") => ({ ...base, id, names: [`/${id}`], labels, origin, state, ports: [], mounts: [] });
        return [...data, extra("jobs-1", { "com.docker.compose.project": "jobs", "com.docker.compose.service": "worker" }, "compose", "exited"),
          extra("edge-db", { "com.docker.compose.project": "edge", "com.docker.compose.service": "db" }, "compose"), extra("solo", {}, "standalone"), extra("agent", { "io.docklet.system": "agent" }, "compose")];
      }
      if (path.endsWith("/images")) return [...data, { ...(data[1] as object), id: "system-only", repoTags: ["system:1"], usedBy: [{ type: "container", id: "hidden", name: "hidden" }], inUse: true }];
      return data;
    };
    f.fetcher.mockImplementation(async (input, init) => {
      const response = await previous(input, init), path = new URL(String(input), "https://hub.example.com").pathname;
      if (!/\/environments\/first\/(projects|containers|images)$/.test(path)) return response;
      const body = await response.json();
      body.data = extend(path, body.data);
      if (body.pagination) body.pagination.totalItems = body.data.length;
      return new Response(JSON.stringify(body), { status: response.status, headers: response.headers });
    });
    const images = (await f.adapter.getSecurity()).images.filter((i) => i.hostId === "first");
    const by = (id: string) => images.find((i) => i.id === `first~${id}`);
    expect(by("sha256:user")?.workloads).toEqual([
      { kind: "stack", id: "first~project", hostId: "first", name: "app", running: true },
      { kind: "stack", id: "first~jobs", hostId: "first", name: "jobs", running: false },
      { kind: "container", id: "first~edge-db", hostId: "first", name: "edge-db", project: "edge", service: "db", running: true },
      { kind: "container", id: "first~solo", hostId: "first", name: "solo", running: true },
    ]);
    expect([by("unused")?.workloads, by("system-only")?.workloads, by("system-only")?.usage]).toEqual([[], [], "stopped"]);
  });

  it("keep the same project and image on two hosts as two workloads", async () => {
    const security = await securityFixture().adapter.getSecurity();
    const shared = security.images.filter((i) => i.id?.endsWith("~sha256:user"));
    expect(shared.map((i) => i.workloads)).toEqual([
      [{ kind: "stack", id: "first~project", hostId: "first", name: "app", running: true }],
      [{ kind: "stack", id: "second~project", hostId: "second", name: "app", running: true }],
    ]);
  });
});

const hosts = new Map([["example", { ...HOSTS[0]!, id: "example", name: "Example host" }]]);
const workloads = [
  { kind: "stack" as const, id: "example~p-app", hostId: "example", name: "app", running: true },
  { kind: "container" as const, id: "example~edge-db-1", hostId: "example", name: "edge-db-1", project: "edge", service: "authentik-postgres", running: true },
];
const images: ScannedImage[] = [
  { id: "example~sha256:a", ref: "example:1.0.0", hostId: "example", usage: "running", workloads, status: "completed", counts: { critical: 1, high: 0, medium: 0, low: 0, unknown: 0 }, scannedAt: at },
  { id: "example~sha256:b1c2d3e4f5a6", ref: "postgres@<none>", hostId: "example", usage: "unused", workloads: [], status: "completed", counts: { critical: 0, high: 1, medium: 0, low: 0, unknown: 0 }, scannedAt: at },
  { id: "example~sha256:c", ref: "worker:2", hostId: "example", usage: "running", workloads: [workloads[0]!], status: "completed", counts: { critical: 0, high: 0, medium: 1, low: 0, unknown: 0 }, scannedAt: at },
];
const findings = [
  { id: "CVE-2026-2001", severity: "critical", pkg: "a", installed: "1", fixedIn: "2", image: "example:1.0.0", imageId: "sha256:a", hostId: "example", cvss: 9, title: "" },
  { id: "CVE-2026-2002", severity: "high", pkg: "b", installed: "1", fixedIn: "2", image: "postgres", imageId: "sha256:b1c2d3e4f5a6", hostId: "example", cvss: 7, title: "" },
  { id: "CVE-2026-2003", severity: "medium", pkg: "c", installed: "1", image: "worker:2", imageId: "sha256:c", hostId: "example", cvss: 5, title: "" },
] as Finding[];

describe("per-image list", () => {
  it("shows every workload as a link chip, a foreign Compose container by project and service, and readable untagged images", () => {
    setAppLocale("en-US");
    const security = catalogs["en-US"].security;
    renderWithApp(<OverviewTab images={images} findings={findings} history={[]} stacks={[]} hosts={hosts} animate={false} onFocus={vi.fn()} onImage={vi.fn()} />);
    const rows = [...screen.getByText(security.perImage).parentElement!.querySelectorAll("li")];
    const chips = (li: Element) => [...li.querySelectorAll("a[data-workload]")].map((a) => [a.getAttribute("href"), a.textContent, a.hasAttribute("data-foreign")]);
    expect(chips(rows[0]!)).toEqual([["/stacks/example~p-app", "app", false], ["/containers/example~edge-db-1", "edge · authentik-postgres", true]]);
    const untagged = rows.find((li) => li.textContent!.includes("(untagged)"))!;
    expect(untagged.querySelector(".font-mono")!.textContent).toBe("postgres (untagged) · sha256:b1c2d3e4…");
    expect(chips(untagged)).toEqual([]);
    expect(untagged.textContent!.includes(security.workload.unused)).toBe(true);
    // Chips are links next to, not inside, the row button that scopes the findings.
    expect(rows.every((li) => !li.querySelector("button a"))).toBe(true);
  });
});

describe("URL findings scope", () => {
  it("round-trips image and workload scopes and rejects malformed values", () => {
    for (const scope of [{ kind: "image", hostId: "example", image: "sha256:a" }, { kind: "stack", id: "example~p-app" }, { kind: "container", id: "example~edge-db-1" }] as const)
      expect(parseFindingScope(scopeParam(scope))).toEqual(scope);
    expect(["", "image:", "image:example", "image:~sha256:a", "image:example~", "stack:", "volume:x", ":x"].map(parseFindingScope)).toEqual(Array(8).fill(undefined));
  });

  it("a workload scope covers every image the workload uses, on its host only", () => {
    const other = { ...images[2]!, hostId: "other", id: "other~sha256:c", workloads: [{ ...workloads[0]!, id: "other~p-app", hostId: "other" }] };
    const scope = resolveScope({ kind: "stack", id: "example~p-app" }, [...images, other], findings);
    expect([...scope.keys].sort()).toEqual([JSON.stringify(["example", "sha256:a"]), JSON.stringify(["example", "sha256:c"])]);
    expect(scope.label).toBe("app");
  });

  it("opens directly from a link and keeps the scope across a reload", async () => {
    setAppLocale("en-US");
    const f = securityFixture();
    const href = findingScopeHref({ kind: "stack", id: "first~project" });
    const { router } = renderRoutes([{ path: "/security", element: <SecurityPage /> }], [href], f.adapter);
    const label = await screen.findByText(catalogs["en-US"].security.workload.scope.replace("{name}", "app"));
    expect(label.closest('[data-slot="image-scope"]') !== null).toBe(true);
    const table = () => document.querySelector('[data-slot="security-table"]')!.textContent!;
    expect(table().includes("CVE-2026-0002")).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: catalogs["en-US"].security.imageScope.clear }));
    await waitFor(() => expect(new URLSearchParams(router.state.location.search).has("scope")).toBe(false));
    expect(new URLSearchParams(router.state.location.search).get("tab")).toBe("findings");
  });
});
