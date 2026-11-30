// Source: docklet-next/issues/737
// Revision: c8ea171bd44540b317a7f47f21256dcb2f88ac33
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original pure presentation helpers for the advisory detail. M51 #737: readability redesign.

import type { Severity } from "@/domain/model";
import type { AdvisoryOccurrence, AdvisoryRead } from "@/data/vulnerability-advisory";

const RANK: Record<Severity, number> = { critical: 4, high: 3, medium: 2, low: 1, unknown: 0 };

export function severityKey(value: string | undefined): Severity {
  const key = value?.toLowerCase();
  return key && key in RANK ? (key as Severity) : "unknown";
}

/** Highest severity over every occurrence in the read; the fallback applies when there is none. */
export function highestSeverity(occurrences: readonly AdvisoryOccurrence[], fallback?: string): Severity {
  return occurrences.reduce<Severity>((worst, o) => (RANK[severityKey(o.severity)] > RANK[worst] ? severityKey(o.severity) : worst), severityKey(fallback));
}

/** A CVSS version is shown only with a positive score or a vector; scanners report 0 for "no score". */
export function cvssShown(score?: number, vector?: string): boolean {
  return (score !== undefined && score > 0) || !!vector;
}

/** Upstream text keeps single line breaks; runs of blank lines become paragraph breaks. */
export function paragraphs(text: string): string[] {
  return text.split(/\r?\n[ \t]*(?:\r?\n[ \t]*)+/).map((p) => p.trim()).filter(Boolean);
}

/** Image references without digests; the digest stays available as the full value. */
export function imageLabel(o: Pick<AdvisoryOccurrence, "imageRefs" | "imageId">): string {
  const refs = [...new Set(o.imageRefs.map((ref) => ref.split("@")[0]!).filter(Boolean))];
  return refs.length ? refs.join(", ") : shortImageId(o.imageId);
}

export function shortImageId(id: string): string {
  const match = /^sha256:([0-9a-f]{12})[0-9a-f]*$/i.exec(id);
  return match ? match[1]! : id;
}

export interface ReferenceGroup { host: string; links: { href: string; label: string }[] }

/** HTTP(S) references grouped by host in first-seen order; other values stay plain text. */
export function groupReferences(references: readonly string[]): { groups: ReferenceGroup[]; plain: string[] } {
  const groups = new Map<string, ReferenceGroup>(), plain: string[] = [];
  for (const ref of references) {
    let url: URL | undefined;
    try { url = new URL(ref); } catch { url = undefined; }
    if (!url || !["http:", "https:"].includes(url.protocol)) { plain.push(ref); continue; }
    const host = url.hostname.replace(/^www\./, "");
    const group = groups.get(host) ?? { host, links: [] };
    group.links.push({ href: url.href, label: `${url.pathname}${url.search}${url.hash}` || "/" });
    groups.set(host, group);
  }
  return { groups: [...groups.values()], plain };
}

export interface AdvisorySummary { images: number; containers: number; containersKnown: boolean; fixed: string[]; unfixed: boolean }

/** Counts over every host; unknown hosts or unavailable usage make the container count a lower bound. */
export function summarize(data: AdvisoryRead): AdvisorySummary {
  const images = new Set<string>(), containers = new Set<string>(), fixed = new Set<string>();
  let containersKnown = true, unfixed = false;
  for (const h of data.hosts) {
    if (!h.detail || h.code || h.detail.usage.state !== "ok") containersKnown = false;
    for (const o of h.detail?.occurrences ?? []) {
      images.add(`${h.hostId}\u0000${o.imageId}`);
      for (const c of o.containers) containers.add(`${h.hostId}\u0000${c.id}`);
      if (o.fixedVersion) fixed.add(o.fixedVersion); else unfixed = true;
    }
  }
  return { images: images.size, containers: containers.size, containersKnown, fixed: [...fixed], unfixed };
}
