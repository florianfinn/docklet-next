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
 * OS/architecture/variant normalized like the backend's strict match (platformmatch.Equal: uname ARM aliases, then
 * containerd platforms.Normalize at the pinned module version); undefined when unknown.
 */
function platformKey(value: string | undefined): string | undefined {
  const raw = (value ?? "").trim().split("/");
  // The uname aliases apply case-sensitively before containerd folds case, as in platformmatch.Normalize.
  if (raw[1] === "armv7l" || raw[1] === "armv6l") raw.splice(1, 2, "arm", raw[1].slice(3, 5));
  const parts = raw.map((part) => part.toLowerCase());
  if (parts.length < 2 || !parts[0] || !parts[1] || parts[0] === "unknown") return undefined;
  const os = parts[0] === "macos" ? "darwin" : parts[0];
  let arch = parts[1], variant = parts[2] ?? "";
  switch (arch) {
    case "i386": arch = "386"; variant = ""; break;
    case "x86_64": case "x86-64": case "amd64": arch = "amd64"; if (variant === "v1") variant = ""; break;
    case "aarch64": case "arm64":
      arch = "arm64";
      if (["8", "v8", "v8.0"].includes(variant)) variant = "";
      else if (["9", "9.0", "v9.0"].includes(variant)) variant = "v9";
      break;
    case "armhf": arch = "arm"; variant = "v7"; break;
    case "armel": arch = "arm"; variant = "v6"; break;
    case "arm": if (variant === "" || variant === "7") variant = "v7"; else if (["5", "6", "8"].includes(variant)) variant = `v${variant}`; break;
  }
  return `${os}/${arch}/${variant}`;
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
