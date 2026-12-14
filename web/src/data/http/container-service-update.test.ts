// Source: docklet-next/issues/862
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 break-map tests B5.1–B5.8 for the Compose container service-update join.

import { describe, expect, it } from "vitest";

import type { components } from "@/api/generated/schema";
import type { Host } from "@/domain/model";
import { shownUpdate, sortContainers } from "@/features/containers/container-filters";

import { createInventoryReader } from "./inventory";
import { mapContainer, type ContainerRow, type ProjectRow } from "./inventory-mapping";

const CREATED = Date.parse("2026-10-25T00:00:00Z") / 1000;
const inventory = { stale: false };
const DIGEST = "sha256:" + "a".repeat(64), NEWER = "sha256:" + "b".repeat(64);

// Producer shapes: the stack check stores `project::<id>::<service>` with Repository = registry host + repository
// (backend/internal/updater/service_part3.go), so the nested imageRef is canonical while the service entry and the
// container keep the configured spelling. The container list omits updateInfo for such containers.
function stored(state: "current" | "version", platform = "linux/amd64"): components["schemas"]["ImageUpdateInfo"] {
  return { state, imageRef: "docker.io/example/app:1.0.0", authState: "anonymous", checkedAt: "2026-10-26T00:00:00Z", checkTime: "2026-10-26T00:00:00Z",
    currentVersion: "1.0.0", latestVersion: state === "version" ? "1.1.0" : "1.0.0", currentDigest: DIGEST, latestDigest: state === "version" ? NEWER : DIGEST,
    error: "", hasUpdate: state === "version", responseTimeMs: 12, updateType: state === "version" ? "minor" : "", platform };
}
function container(over: Partial<ContainerRow> = {}): ContainerRow {
  return {
    id: "c-web", names: ["/shop-web-1"], state: "running", status: "Up 2 hours", image: "example/app:1.0.0", imageId: "sha256:img", created: CREATED, imagePlatform: "linux/amd64",
    labels: { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" }, origin: "compose", originSource: "detected",
    ...over,
  } as ContainerRow;
}
function project(state: "current" | "version" = "version", over: Partial<ProjectRow> = {}, observed = stored(state)): ProjectRow {
  return {
    id: "p-shop", name: "shop", tags: [], status: "running", isArchived: false, serviceCount: 1, runningCount: 1, path: "/srv/shop",
    createdAt: "2026-10-20T00:00:00Z", updatedAt: "2026-10-20T00:00:00Z",
    runtimeServices: [{ name: "web", image: "example/app:1.0.0", status: "running", containerId: "c-web", containerName: "shop-web-1" }],
    updateInfo: { status: state === "version" ? "has_update" : "up_to_date", hasUpdate: state === "version", imageCount: 1, checkedImageCount: 1, imagesWithUpdates: state === "version" ? 1 : 0, imagesNotPulled: 0, errorCount: 0,
      serviceUpdates: { web: { imageRef: "example/app:1.0.0", updateInfo: observed } } },
    ...over,
  } as ProjectRow;
}
const map = (row: ContainerRow, projects: ProjectRow[]) => mapContainer(row, "h1", projects, inventory);
const joined = (row: ContainerRow, projects: ProjectRow[]) => map(row, projects).serviceUpdate?.state;

/** Reads containers through the real inventory reader from per-host project and container pages. */
async function readContainers(byHost: Record<string, { projects: unknown[]; containers: unknown[] }>) {
  const page = (data: unknown[]) => new Response(JSON.stringify({ success: true, data, pagination: { totalItems: data.length } }), { headers: { "Content-Type": "application/json" } });
  const fetcher = (async (input: RequestInfo | URL) => {
    const path = new URL(String(input), "https://hub.example.com").pathname;
    const [, , , host, kind] = path.split("/");
    const rows = byHost[decodeURIComponent(host ?? "")];
    if (!rows) return new Response("{}", { status: 404 });
    return page(kind === "projects" ? rows.projects : rows.containers);
  }) as typeof fetch;
  const hosts = Object.keys(byHost).map((id) => ({ id, name: id, status: "online" }) as Host);
  const reader = createInventoryReader("/api", fetcher, async () => hosts, async () => {}, () => {}, async () => new Map());
  return reader.listContainers();
}

describe("Compose container shows its stack service's update state (#862)", () => {
  it("B5.1 joins a row without its own observation, also for sorting", () => {
    expect(shownUpdate(map(container(), [project("version")])).state).toBe("version");
    expect(shownUpdate(map(container(), [project("current")])).state).toBe("current");
    const plain = map(container({ id: "c-other", names: ["/other"], labels: {}, origin: "standalone" }), [project("version")]);
    expect(plain.serviceUpdate === undefined).toBe(true);
    expect(sortContainers([plain, map(container(), [project("version")])], new Map(), { key: "update", dir: "desc" }).map((c) => c.name)).toEqual(["shop-web-1", "other"]);
  });

  it("B5.2 an own observation wins, also an own error", () => {
    const own = map(container({ updateInfo: { ...stored("current"), state: "error", imageRef: "example/app:1.0.0" } }), [project("version")]);
    expect([own.serviceUpdate === undefined, shownUpdate(own).state]).toEqual([true, "error"]);
  });

  it("B5.3 needs exactly one visible owner and no same-name peer", () => {
    expect(joined(container(), [project("version"), project("version", { id: "p-shop-2", path: "/srv/shop2" })])).toBe(undefined);
    expect(joined(container(), [project("version", { composeNamePeers: ["shop (archived)"] })])).toBe(undefined);
    expect(joined(container(), [project("version", { name: "other" })])).toBe(undefined);
    expect(joined(container({ origin: "standalone" }), [project("version")])).toBe(undefined);
  });

  it("B5.4 needs positive membership under the labelled service and no one-off run", () => {
    expect(joined(container({ id: "c-replica" }), [project("version")])).toBe(undefined);
    expect(joined(container(), [project("version", { runtimeServices: [{ name: "api", image: "example/app:1.0.0", status: "running", containerId: "c-web" }] })])).toBe(undefined);
    expect(joined(container({ labels: { ...container().labels, "com.docker.compose.oneoff": "True" } }), [project("version")])).toBe(undefined);
  });

  it("B5.5 refuses another digest-pinned reference", () => {
    expect(joined(container({ image: `example/app:1.0.0@${NEWER}` }), [project("version")])).toBe(undefined);
    expect(joined(container({ image: "example/app:2.0.0" }), [project("version")])).toBe(undefined);
  });

  it("B5.5 refuses a known other platform and admits canonical aliases", () => {
    expect(joined(container({ imagePlatform: "linux/arm64" }), [project("version")])).toBe(undefined);
    expect(joined(container({ imagePlatform: "linux/x86_64" }), [project("version")])).toBe("version");
    expect(joined(container({ imagePlatform: "linux/arm64/v8" }), [project("version", {}, stored("version", "linux/arm64"))])).toBe("version");
    // Backend parity (containerd strict normalization, closing review C5): omitted ARM variants and uname/Debian aliases.
    const arm = (running: string, checked: string) => joined(container({ imagePlatform: running }), [project("version", {}, stored("version", checked))]);
    expect([arm("linux/arm", "linux/arm/v7"), arm("linux/armhf", "linux/arm/v7"), arm("linux/armv7l", "linux/arm"), arm("linux/arm64/v8.0", "linux/arm64"), arm("linux/armel", "linux/arm/v6")])
      .toEqual(["version", "version", "version", "version", "version"]);
    expect([arm("linux/arm", "linux/arm/v6"), arm("linux/arm64/v9", "linux/arm64"), arm("linux/386", "linux/amd64")]).toEqual([undefined, undefined, undefined]);
    // The uname alias is case-sensitive before containerd folds case (closing verify V5).
    expect([arm("linux/ARMV7L", "linux/arm/v7"), arm("LINUX/ARM64", "linux/arm64")]).toEqual([undefined, "version"]);
  });

  it("B5.6 refuses an observation older than the container", () => {
    expect(joined(container({ created: Date.parse("2026-10-27T00:00:00Z") / 1000 }), [project("version")])).toBe(undefined);
  });

  it("B5.7 leaves the read rows untouched", () => {
    const row = container(), projects = [project("version")];
    const before = JSON.stringify([row, projects]);
    map(row, projects);
    expect(JSON.stringify([row, projects])).toBe(before);
  });

  it("B5.8 Direct and Edge hosts with a same-name stack never mix", async () => {
    const containers = await readContainers({
      direct: { projects: [project("version")], containers: [container()] },
      edge: { projects: [project("current")], containers: [container()] },
    });
    expect(containers.map((c) => [c.hostId, c.serviceUpdate?.state])).toEqual([["direct", "version"], ["edge", "current"]]);
  });

  it("a malformed project observation keeps the container row unchecked", async () => {
    const broken = project("version", {}, { ...stored("version"), state: "sideways" } as never);
    const containers = await readContainers({ direct: { projects: [broken], containers: [container()] } });
    expect(containers.map((c) => [c.name, c.serviceUpdate === undefined, c.update.state])).toEqual([["shop-web-1", true, "unchecked"]]);
  });
});
