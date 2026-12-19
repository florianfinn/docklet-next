// Source: docklet-next/issues/533
// Revision: 0d33ae7214e30b00fd553588901c7c2a3ea3a50a
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 producer-shaped project rows for the drift-unavailable and truncated drift web consumers.

import type { components } from "@/api/generated/schema";
import { mapStack, type ProjectRow } from "@/data/http/inventory-mapping";
import type { CodedStackDetail } from "@/data/message-code";

type UpdateInfo = components["schemas"]["ProjectUpdateInfo"];
type ServiceUpdate = components["schemas"]["ProjectServiceUpdateInfo"];

export const UNAVAILABLE_DIGEST = "3f".repeat(32);
export const FULL_SET_DIGEST = "8c".repeat(32);
export const TRUNCATED_REFS = ["example.com/app:1", "example.com/app:2", "example.com/app:3", "example.com/app:4"];

// The project detail of backend/internal/project/service_mutations.go after attachImageDrift:
// a failed observation sets updateInfo.driftUnavailable; drift rows replace the service's updateInfo.
export function projectRow(updateInfo: Partial<UpdateInfo> = {}): ProjectRow {
  return {
    id: "project", name: "project", path: "/projects/project", status: "running", isArchived: false, runningCount: 1, serviceCount: 1, tags: [],
    createdAt: "2026-12-19T08:00:00Z", updatedAt: "2026-12-19T08:00:00Z",
    runtimeServices: [{ name: "app", image: "example.com/app:1", status: "running", containerId: "c1", containerName: "project-app-1" }],
    updateInfo: { status: "unknown", hasUpdate: false, imageCount: 1, checkedImageCount: 0, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0, serviceUpdates: { app: { imageRef: "example.com/app:${TAG}" } }, ...updateInfo },
  };
}

export const unavailable = (reason: "compose-file" | "baseline" | "containers", file?: string): Partial<UpdateInfo> => ({ driftUnavailable: { reason, digest: UNAVAILABLE_DIGEST, ...(file === undefined ? {} : { file }) } });
export const truncatedRow = (digest: boolean): Partial<UpdateInfo> => ({ serviceUpdates: { app: { imageRef: "example.com/app:${TAG}", runningImageRefs: TRUNCATED_REFS, runningImageRefsTruncated: true, ...(digest ? { runningImageRefsDigest: FULL_SET_DIGEST } : {}) } satisfies ServiceUpdate } });

/** The stack the HTTP inventory reader returns for host `direct` (see data/http/inventory.ts getStack). */
export function producedStack(updateInfo: Partial<UpdateInfo> = {}): CodedStackDetail {
  return { ...mapStack(projectRow(updateInfo), "direct", [], { stale: false }), compose: "", env: "", deployments: [], restorePoints: [] };
}
