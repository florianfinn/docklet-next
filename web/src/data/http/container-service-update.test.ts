// Source: docklet-next/issues/862
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 break-map tests B5.1–B5.8 for the Compose container service-update join.

import { describe, expect, it } from "vitest";

import type { Host } from "@/domain/model";
import { shownUpdate, sortContainers } from "@/features/containers/container-filters";

import { mapContainer, type ContainerRow, type ProjectRow } from "./inventory-mapping";
import { observation } from "./update-observation.test-support";

const CREATED = Date.parse("2026-10-25T00:00:00Z") / 1000;
const inventory = { stale: false };

// Shapes follow the producers: the container list omits updateInfo for a Compose container whose stack
// check stored `project::<id>::<service>` without a container id; the project list carries the service record.
function container(over: Partial<ContainerRow> = {}): ContainerRow {
  return {
    id: "c-web", names: ["/shop-web-1"], state: "running", status: "Up 2 hours", image: "example:1.0.0", imageId: "sha256:img", created: CREATED,
    labels: { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" }, origin: "compose", originSource: "detected",
    ...over,
  } as ContainerRow;
}
function project(state: "current" | "version" = "version", over: Partial<ProjectRow> = {}): ProjectRow {
  return {
    id: "p-shop", name: "shop", tags: [], status: "running", isArchived: false, serviceCount: 1, runningCount: 1, path: "/srv/shop",
    createdAt: "2026-10-20T00:00:00Z", updatedAt: "2026-10-20T00:00:00Z",
    runtimeServices: [{ name: "web", image: "example:1.0.0", status: "running", containerId: "c-web", containerName: "shop-web-1" }],
    updateInfo: { status: state === "version" ? "has_update" : "up_to_date", hasUpdate: state === "version", imageCount: 1, checkedImageCount: 1, imagesWithUpdates: state === "version" ? 1 : 0, imagesNotPulled: 0, errorCount: 0,
      serviceUpdates: { web: { imageRef: "example:1.0.0", updateInfo: { ...observation(state), platform: "linux/amd64" } } } },
    ...over,
  } as ProjectRow;
}
const map = (row: ContainerRow, projects: ProjectRow[]) => mapContainer(row, "h1", projects, inventory);

describe("Compose container shows its stack service's update state (#862)", () => {
  it("B5.1 joins a row without its own observation, also for sorting", () => {
    expect(shownUpdate(map(container(), [project("version")])).state).toBe("version");
    expect(shownUpdate(map(container(), [project("current")])).state).toBe("current");
    const joined = map(container(), [project("version")]);
    const plain = map(container({ id: "c-other", names: ["/other"], labels: {}, origin: "standalone" }), [project("version")]);
    expect(plain.serviceUpdate === undefined).toBe(true);
    const hosts = new Map<string, Host>();
    expect(sortContainers([plain, joined], hosts, { key: "update", dir: "desc" }).map((c) => c.name)).toEqual(["shop-web-1", "other"]);
  });

  it("B5.2 an own observation wins, also an own error", () => {
    const own = map(container({ updateInfo: observation("error") }), [project("version")]);
    expect(own.serviceUpdate === undefined).toBe(true);
    expect(shownUpdate(own).state).toBe("error");
  });

  it("B5.3 needs exactly one owner by project name", () => {
    expect(map(container(), [project("version"), project("version", { id: "p-shop-2", path: "/srv/shop2" })]).serviceUpdate === undefined).toBe(true);
    expect(map(container(), [project("version", { name: "other" })]).serviceUpdate === undefined).toBe(true);
    expect(map(container({ origin: "standalone" }), [project("version")]).serviceUpdate === undefined).toBe(true);
  });

  it("B5.4 needs positive membership under the labelled service", () => {
    expect(map(container({ id: "c-replica" }), [project("version")]).serviceUpdate === undefined).toBe(true);
    const renamed = project("version", { runtimeServices: [{ name: "api", image: "example:1.0.0", status: "running", containerId: "c-web" }] });
    expect(map(container(), [renamed]).serviceUpdate === undefined).toBe(true);
  });

  it("B5.5 refuses a different reference or platform", () => {
    expect(map(container({ image: "example:1.0.0@sha256:" + "a".repeat(64) }), [project("version")]).serviceUpdate === undefined).toBe(true);
    expect(map(container({ image: "example:2.0.0" }), [project("version")]).serviceUpdate === undefined).toBe(true);
    expect(map(container({ imagePlatform: "linux/arm64" }), [project("version")]).serviceUpdate === undefined).toBe(true);
    expect(map(container({ imagePlatform: "linux/amd64" }), [project("version")]).serviceUpdate?.state).toBe("version");
  });

  it("B5.6 refuses an observation older than the container", () => {
    const later = Date.parse("2026-10-27T00:00:00Z") / 1000;
    expect(map(container({ created: later }), [project("version")]).serviceUpdate === undefined).toBe(true);
  });

  it("B5.7 leaves the read rows untouched", () => {
    const row = container();
    const projects = [project("version")];
    const before = JSON.stringify([row, projects]);
    Object.freeze(row); Object.freeze(projects);
    map(row, projects);
    expect(JSON.stringify([row, projects])).toBe(before);
  });

  it("B5.8 behaves the same for Direct- and Edge-reported rows", () => {
    for (const host of ["direct-host", "edge-host"]) {
      const mapped = mapContainer(container(), host, [project("version")], inventory);
      expect(mapped.serviceUpdate?.state).toBe("version");
      expect(mapped.stackId).toBe(`${host}~p-shop`);
    }
  });
});
