// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Synthetic HTTP fixtures following the Go inventory and container details producers.

import type { components } from "@/api/generated/schema";
import { updateFixture } from "./stack-updates.test-support";
import { observation } from "./update-observation.test-support";
import { envelope, response } from "./runtime-commands.test-support";
import type { ContainerRow, ProjectRow } from "./inventory-mapping";

type Schema = components["schemas"];
export const imageId = `sha256:${"a".repeat(64)}`;
export const advice = {
  imageId,
  findingCount: 3,
  highestSeverity: "CRITICAL",
  knownExploited: true,
  scannedAt: "2026-11-25T10:00:00.112233445Z",
  imageCreated: "2026-11-24T08:30:00Z",
} satisfies Schema["ImageRebuildAdvice"];
export const build = { source: "build", project: "example", service: "web.Api", projectPath: "/srv/projects/example app" } satisfies Schema["ImageRebuildCompose"];
const imageRef = "example:1.0.0";
export const local = { ...observation("local"), currentVersion: "", latestVersion: "", currentDigest: "", latestDigest: "", error: "", updateType: "", rebuildAdvice: advice };
const container: ContainerRow = {
  id: "web", names: ["/web"], image: imageRef, imageId, imagePlatform: "linux/amd64", command: "serve",
  state: "running", status: "Up", created: 0, ports: [], mounts: [], hostConfig: {}, networkSettings: { networks: {} },
  autoUpdateEnabled: false, origin: "compose", originSource: "detected", updateInfo: local,
  labels: { "com.docker.compose.project": "example", "com.docker.compose.service": "web.Api" },
};
const project: ProjectRow = {
  id: "project", name: "example", status: "running", isArchived: false, runningCount: 1, serviceCount: 1,
  path: "/srv/projects/example", createdAt: advice.imageCreated, updatedAt: advice.imageCreated, tags: [],
  runtimeServices: [{ name: "web.Api", image: imageRef, status: "running", containerId: container.id }],
  updateInfo: {
    status: "up_to_date", hasUpdate: false, imageCount: 1, checkedImageCount: 1, imagesWithUpdates: 0, imagesNotPulled: 0,
    errorCount: 0, serviceUpdates: { "web.Api": { imageRef, updateInfo: local } },
  },
};
const image: Schema["ImageSummary"] = {
  id: imageId, repo: "example", tag: "1.0.0", repoTags: [imageRef], repoDigests: [], created: Date.parse(advice.imageCreated) / 1000,
  size: 1024, virtualSize: 1024, labels: {}, usageState: "known", protectionReasons: [], inUse: true, usedBy: [], updateInfo: local,
};
const detail: Schema["ContainerDetails"] = {
  id: container.id, name: "web", image: imageRef, imageId, imagePlatform: "linux/amd64", created: advice.imageCreated,
  state: { status: "running", running: true }, config: {}, hostConfig: { autoRemove: false }, networkSettings: { networks: {} },
  ports: [], mounts: [], autoUpdateEnabled: false, origin: "compose", originSource: "detected",
  updateInfo: { ...local, rebuildAdvice: { ...advice, compose: build } },
};
function json(data: unknown, stale: boolean, paginated = false) {
  return new Response(JSON.stringify({
    success: true, data, ...(paginated ? { pagination: { totalItems: (data as unknown[]).length } } : {}),
  }), { headers: {
    "Content-Type": "application/json", "X-Docklet-Observed-At": advice.scannedAt,
    ...(stale ? { "X-Docklet-Host-Reason": "agent.unavailable" } : {}),
  } });
}

export function rebuildFixture() {
  const f = updateFixture(["listStacks", "listContainers", "listImages", "getSecurity", "pullImage"]);
  const state = {
    containers: [container, { ...container, id: "standalone", names: ["/standalone"], origin: "standalone", labels: {} } satisfies ContainerRow],
    projects: [project], images: [image], detail: structuredClone(detail), staleInventory: false, staleDetail: false, detailFails: false,
  };
  f.state.hold = (path) => {
    if (path.endsWith("/projects")) return Promise.resolve(json(path.includes("/direct/") ? state.projects : [], state.staleInventory, true));
    if (path.endsWith("/containers")) return Promise.resolve(json(path.includes("/direct/") ? state.containers : [], state.staleInventory, true));
    if (path.endsWith("/images")) return Promise.resolve(json(path.includes("/direct/") ? state.images : [], state.staleInventory, true));
    if (path.endsWith("/containers/web")) {
      return Promise.resolve(state.detailFails ? response({ code: "agent.unavailable" }, 502) : json(state.detail, state.staleDetail));
    }
    if (path.endsWith("/policies/container/standalone")) return Promise.resolve(envelope({ ...f.state.policy, targetKind: "container", targetName: "standalone", targetId: "standalone" }));
    if (path.endsWith("/containers/standalone")) return Promise.resolve(json({ ...state.detail, id: "standalone", updateInfo: local }, false));
    return undefined;
  };
  return { ...f, inventory: state };
}
