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

const ARCH: Record<string, string> = { x86_64: "amd64", x86: "386", aarch64: "arm64", armhf: "arm" };
const DEFAULT_VARIANT: Record<string, string> = { amd64: "v1", arm64: "v8" };

/** OS/architecture/variant with the canonical aliases the backend admits (platformmatch.Equal); undefined when unknown. */
function platformKey(value: string | undefined): string | undefined {
  const parts = (value ?? "").trim().toLowerCase().split("/");
  if (parts.length < 2 || !parts[0] || !parts[1] || parts[0] === "unknown") return undefined;
  let arch = ARCH[parts[1]] ?? parts[1];
  let variant = parts[2] ?? "";
  if (arch === "armv7l" || arch === "armv6l") { variant = arch.slice(3, 5); arch = "arm"; }
  return `${parts[0]}/${arch}/${variant || DEFAULT_VARIANT[arch] || ""}`;
}

/**
 * Stack checks store their result per Compose service, without a container id, so a
 * Compose container can lack its own observation right after a successful check.
 * The row then shows the stack page's state for its service, marked as the stack's
 * check, when every rule of calm-ui.md S5 holds; otherwise it keeps its own state.
 */
export function serviceUpdateFor(row: ContainerRow, projects: ProjectRow[], image: ImageVersion, stale: boolean): UpdateInfo | undefined {
  try {
    return join(row, projects, image, stale);
  } catch {
    // A malformed optional project observation never removes the container row.
    return undefined;
  }
}

function join(row: ContainerRow, projects: ProjectRow[], image: ImageVersion, stale: boolean): UpdateInfo | undefined {
  // 1. An own observation, also an own error, always wins.
  if (row.updateInfo !== undefined && row.updateInfo !== null) return undefined;
  // 2. Authoritative Compose service container (no one-off run) with exactly one visible owner and no same-name peer.
  if (row.origin !== "compose") return undefined;
  const labels = row.labels ?? {};
  const label = labels["com.docker.compose.project"];
  const service = labels["com.docker.compose.service"];
  if (!label || !service || (labels["com.docker.compose.oneoff"] ?? "").toLowerCase() === "true") return undefined;
  const owners = projects.filter(readableProject).filter((project) => normalizeProjectName(project.composeProjectName || project.name) === label);
  if (owners.length !== 1) return undefined;
  const project = owners[0]!;
  if (project.composeNamePeers?.length) return undefined;
  // 3. Positive membership: the project lists this container under the labelled service.
  if (!Array.isArray(project.runtimeServices) || !project.runtimeServices.some((runtime) => runtime?.containerId === row.id && runtime?.name === service)) return undefined;
  // 4. The same full image reference as the stack page matches, and no known platform contradiction.
  const entry = project.updateInfo?.serviceUpdates?.[service];
  const observed = entry?.updateInfo;
  if (!entry || !observed || typeof row.image !== "string" || !sameImageReference(entry.imageRef, row.image) || !sameImageReference(observed.imageRef, row.image)) return undefined;
  const running = platformKey(row.imagePlatform), checked = platformKey(observed.platform);
  if (running && checked && running !== checked) return undefined;
  // 5. The check ran after this container was created; a later replacement keeps "not checked".
  const checkedAt = Date.parse(observed.checkedAt);
  if (!Number.isFinite(checkedAt) || !(row.created > 0) || checkedAt < row.created * 1000) return undefined;
  const update = mapUpdateInfo(observed, image, row.image, stale);
  return update.state === "unchecked" ? undefined : update;
}
