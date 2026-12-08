// Source: docklet-next/issues/807
// Revision: ce76f788b01dac4b76510afb0e16cdf8cd17509c
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original M55 #807 URL-backed findings scope for images and workloads.

import { splitInventoryId } from "@/data/http/inventory-mapping";
import type { Finding, ScannedImage } from "@/domain/model";
import { workloadKey, type SecurityWorkload } from "@/domain/security-workloads";

/**
 * Findings narrowed to one scanned image or to every image of one workload. The URL carries it as
 * `/security?tab=findings&scope=image:<hostId>~<scan image id>` or `scope=stack:<id>` / `scope=container:<id>`
 * (host-scoped inventory ids), so links from any page and reloads keep it.
 */
export type FindingScope = { kind: "image"; hostId: string; image: string } | { kind: "stack" | "container"; id: string };

/** Scan identity of an image on its host: the raw Docker image id, or the reference where a producer has none. */
export function imageIdentity(image: Pick<ScannedImage, "id" | "ref">): string | undefined {
  if (!image.id) return image.ref;
  try { return splitInventoryId(image.id)[1]; } catch { return undefined; }
}
export const findingIdentity = (f: Pick<Finding, "imageId" | "image">) => f.imageId ?? f.image;
export const identityKey = (hostId: string, identity: string) => JSON.stringify([hostId, identity]);

export function scopeParam(scope: FindingScope): string {
  return scope.kind === "image" ? `image:${scope.hostId}~${scope.image}` : `${scope.kind}:${scope.id}`;
}

export function parseFindingScope(value: string | null): FindingScope | undefined {
  const colon = value?.indexOf(":") ?? -1;
  if (!value || colon < 1) return undefined;
  const kind = value.slice(0, colon), rest = value.slice(colon + 1);
  if (kind === "stack" || kind === "container") return rest ? { kind, id: rest } : undefined;
  if (kind !== "image") return undefined;
  const tilde = rest.indexOf("~");
  return tilde > 0 && tilde < rest.length - 1 ? { kind, hostId: rest.slice(0, tilde), image: rest.slice(tilde + 1) } : undefined;
}

export function findingScopeHref(scope: FindingScope): string {
  return `/security?${new URLSearchParams({ tab: "findings", scope: scopeParam(scope) })}`;
}

export function imageScopeOf(image: Pick<ScannedImage, "id" | "ref" | "hostId">): FindingScope | undefined {
  const identity = imageIdentity(image);
  return identity ? { kind: "image", hostId: image.hostId, image: identity } : undefined;
}

export function workloadScopeOf(workload: Pick<SecurityWorkload, "kind" | "id">): FindingScope {
  return { kind: workload.kind, id: workload.id };
}

export interface ResolvedScope { keys: Set<string>; label: string; hostId?: string; workload?: SecurityWorkload }

/** The image identities a scope covers; a workload covers every image it uses, running or not. */
export function resolveScope(scope: FindingScope, images: readonly ScannedImage[], findings: readonly Finding[]): ResolvedScope {
  if (scope.kind === "image") {
    const named = findings.find((f) => f.hostId === scope.hostId && findingIdentity(f) === scope.image)?.image
      ?? images.find((i) => i.hostId === scope.hostId && imageIdentity(i) === scope.image)?.ref ?? scope.image;
    return { keys: new Set([identityKey(scope.hostId, scope.image)]), label: named.split("/").pop() ?? named, hostId: scope.hostId };
  }
  const key = workloadKey(scope);
  const keys = new Set<string>();
  let workload: SecurityWorkload | undefined;
  for (const image of images) {
    const match = image.workloads?.find((w) => workloadKey(w) === key);
    const identity = imageIdentity(image);
    if (!match || !identity) continue;
    workload ??= match;
    keys.add(identityKey(image.hostId, identity));
  }
  return { keys, label: workload?.name ?? scope.id, hostId: workload?.hostId, workload };
}
