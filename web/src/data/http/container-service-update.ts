// Source: docklet-next/issues/862
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 join of a Compose container to its stack service's update observation (docs/design/calm-ui.md S5).

import { sameImageReference } from "@/domain/docker-reference";
import type { ImageVersion, UpdateInfo } from "@/domain/model";

import type { ContainerRow, ProjectRow } from "./inventory-mapping";
import { normalizeProjectName, readableProject } from "./project-ownership";
import { mapUpdateInfo } from "./update-mapping";

/**
 * Stack checks store their result per Compose service, without a container id, so a
 * Compose container can lack its own observation right after a successful check.
 * The container then shows its service's observation, but only when every rule of
 * calm-ui.md S5 holds; otherwise it keeps its own (unchecked) state.
 */
export function serviceUpdateFor(row: ContainerRow, projects: ProjectRow[], image: ImageVersion, stale: boolean): UpdateInfo | undefined {
  // 1. An own observation, also an own error, always wins.
  if (row.updateInfo !== undefined && row.updateInfo !== null) return undefined;
  // 2. Authoritative Compose origin with exactly one owner by effective project name (no tie-break).
  if (row.origin !== "compose") return undefined;
  const labels = row.labels ?? {};
  const label = labels["com.docker.compose.project"];
  const service = labels["com.docker.compose.service"];
  if (!label || !service) return undefined;
  const owners = projects.filter(readableProject).filter((project) => normalizeProjectName(project.composeProjectName || project.name) === label);
  if (owners.length !== 1) return undefined;
  const project = owners[0]!;
  // 3. Positive membership: the project lists this container under the labelled service.
  if (!Array.isArray(project.runtimeServices) || !project.runtimeServices.some((runtime) => runtime?.containerId === row.id && runtime?.name === service)) return undefined;
  // 4. Same full image reference (digest syntax included) and no platform contradiction.
  const entry = project.updateInfo?.serviceUpdates?.[service];
  const observed = entry?.updateInfo;
  if (!entry || !observed || typeof row.image !== "string" || !sameImageReference(entry.imageRef, row.image) || !sameImageReference(observed.imageRef, row.image)) return undefined;
  const platform = row.imagePlatform && row.imagePlatform !== "unknown" ? row.imagePlatform : undefined;
  if (platform && observed.platform && observed.platform !== platform) return undefined;
  // 5. The check ran after this container was created; a later replacement keeps "not checked".
  const checkedAt = Date.parse(observed.checkedAt);
  if (!Number.isFinite(checkedAt) || !(row.created > 0) || checkedAt < row.created * 1000) return undefined;
  const update = mapUpdateInfo(observed, image, row.image, stale);
  return update.state === "unchecked" ? undefined : update;
}
