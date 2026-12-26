import type { ContainerInfo, ImageVersion, Service, Stack, Tone, UpdateInfo, UpdateLevel } from "./model";
import { isSystemWorkload } from "./system";

export type UpdateVisual = "current" | "major" | "minor" | "patch" | "rebuild" | "error" | "local" | "unknown" | "unchecked";

/**
 * Collapses an update result into the visual category. Version levels come only
 * from release versions; a new image state for the same tag stays "rebuild"
 * and never implies bug or security fixes.
 */
export function updateVisual(update: UpdateInfo): UpdateVisual {
  switch (update.state) {
    case "version":
      return update.level;
    case "rebuild":
      return "rebuild";
    case "current":
      return "current";
    case "unknown":
      return "unknown";
    case "error":
      return "error";
    case "local":
      return "local";
    default:
      return "unchecked";
  }
}

export type UpdateChipVisual = UpdateVisual | "local-advice";

export function updateChipVisual(update: UpdateInfo): UpdateChipVisual {
  return update.state === "local" && update.rebuildAdvice ? "local-advice" : updateVisual(update);
}

export const UPDATE_TONE: Record<UpdateChipVisual, Tone> = {
  current: "ok",
  major: "orange",
  minor: "warn",
  patch: "warn",
  rebuild: "cyan",
  error: "err",
  "local-advice": "warn",
  local: "gray",
  unchecked: "gray",
  unknown: "gray",
};

const PRIORITY: Record<UpdateChipVisual, number> = {
  error: 7,
  major: 6,
  minor: 5,
  patch: 4,
  rebuild: 3,
  "local-advice": 2,
  unchecked: 1,
  unknown: 1,
  local: 1,
  current: 0,
};

export function hasUpdate(update: UpdateInfo): boolean {
  return update.state === "version" || update.state === "rebuild";
}

/** One pending update from a current host answer and no image drift to confirm: the versions on show are the whole decision. */
export function startsDirectly(stack: Pick<Stack, "services" | "driftUnavailable">): boolean {
  return !stack.driftUnavailable && !stack.services.some(({ update }) => update.runningImageRefs?.length || hasUpdate(update) && update.stale) && summarizeUpdates(stack.services).pending === 1;
}

/** What a surface shows of its pending updates: service, image and versions. Two reads with equal text show the same decision. */
export function shownUpdates(services: Pick<Service, "name" | "update">[]): string {
  return JSON.stringify(services.flatMap(({ name, update }) => update.state === "version" || update.state === "rebuild"
    ? [[name, update.state, ...[update.current, update.latest].flatMap((image) => [image.repository, image.tag, image.version ?? "", image.published ?? ""])]]
    : []).sort(([a], [b]) => a! < b! ? -1 : 1));
}

export interface UpdateSummary {
  pending: number;
  visual: UpdateChipVisual;
  errors: number;
  items: { service: string; update: UpdateInfo }[];
}

export function summarizeUpdates(services: Pick<Service, "name" | "update">[]): UpdateSummary {
  let visual: UpdateChipVisual = services.length ? "current" : "unchecked";
  let pending = 0;
  let errors = 0;
  for (const s of services) {
    const observed = updateChipVisual(s.update);
    const v = s.update.incomplete && observed === "current" ? "unchecked" : observed;
    if (hasUpdate(s.update)) pending++;
    if (v === "error") errors++;
    if (PRIORITY[v] > PRIORITY[visual]) visual = v;
  }
  return { pending, visual, errors, items: services.map((s) => ({ service: s.name, update: s.update })) };
}

/** Runtime-only rows count pending image references as the hub does: its project-level count
 * replaces the per-service count, which neither attributes unobserved replicas nor dedupes shared images. */
export function withProjectPending(summary: UpdateSummary, projectPending?: number): UpdateSummary {
  if (!projectPending) return summary;
  return { ...summary, pending: projectPending, visual: PRIORITY[summary.visual] < PRIORITY.rebuild ? "rebuild" : summary.visual };
}

/** Display label for an image state: release version first, tag second. */
export function versionLabel(image: ImageVersion): string {
  // A tag that differs from its version only by a leading "v" names the same version once.
  if (image.tag && image.version && image.version !== image.tag && image.tag.replace(/^v/, "") !== image.version) return `${image.tag} · ${image.version}`;
  return image.version ?? image.tag;
}

export function levelFromVersions(current: string, latest: string): UpdateLevel {
  const a = current.replace(/^v/, "").split(/[.-]/).map((x) => Number.parseInt(x, 10));
  const b = latest.replace(/^v/, "").split(/[.-]/).map((x) => Number.parseInt(x, 10));
  if ((b[0] ?? 0) !== (a[0] ?? 0)) return "major";
  if ((b[1] ?? 0) !== (a[1] ?? 0)) return "minor";
  return "patch";
}

export function imageRef(image: ImageVersion): string {
  return `${image.repository}:${image.tag}`;
}

/**
 * Mirrors the hub's update eligibility (updater/policy_targets.go): only a confirmed
 * standalone container outside the system workload accepts update, restore and policy gestures.
 */
export function containerUpdatesManaged(c: Pick<ContainerInfo, "origin" | "originSource" | "redeployDisabled" | "dockerLabels">): boolean {
  return c.origin === "standalone" && c.originSource !== "unconfirmed" && !c.redeployDisabled && !isSystemWorkload(c);
}
