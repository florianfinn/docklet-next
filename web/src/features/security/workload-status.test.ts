// Source: docklet-next/issues/806
// Revision: 5503182fade1cbc4891bf62c30a595e1e157d2d5
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original actionable workload coverage and ranking regression cases.

import { describe, expect, it } from "vitest";
import type { Finding, ScannedImage } from "@/domain/model";
import type { SecurityWorkload } from "@/domain/security-workloads";
import { workloadStatus } from "./workload-status";

const w = (id = "app", hostId = "first", running = true): SecurityWorkload => ({ kind: "stack", id: `${hostId}~${id}`, name: id, hostId, running });
const image = (id = "image", workloads = [w()], extra: Partial<ScannedImage> = {}): ScannedImage => ({ id: `first~${id}`, ref: `example/${id}:1`, hostId: "first", usage: "running", scannedAt: "2026-12-08T00:00:00Z", counts: { critical: 0, high: 0, medium: 0, low: 0 }, workloads, ...extra });
const finding = (extra: Partial<Finding> = {}): Finding => ({ id: "CVE-2026-1001", imageId: "image", image: "example/image:1", hostId: "first", pkg: "pkg", installed: "1", fixedIn: "2", severity: "critical", cvss: 9, title: "Finding", ...extra });

describe("running workload status", () => {
  it("excludes retained unavailable host data", () => {
    expect(workloadStatus([image("image", [w()], { unavailable: true })], [finding()])).toMatchObject({ total: 0, segments: { urgent: 0 } });
  });
  it("requires a fix even for known exploitation and ignores low and unknown", () => {
    for (const f of [finding({ fixedIn: undefined }), finding({ fixedIn: "", knownExploited: true }), finding({ severity: "low" }), finding({ severity: "unknown" })]) {
      expect(workloadStatus([image()], [f])).toMatchObject({ total: 1, segments: { urgent: 0, none: 1 }, ranked: [] });
    }
    expect(workloadStatus([image()], [finding({ severity: "low", knownExploited: true })]).segments.urgent).toBe(1);
  });
  it("uses running members, excludes stopped workloads and stopped member images", () => {
    const result = workloadStatus([image("image", [w("stopped", "first", false), w("mixed", "first", false)]), image("other", [w("mixed")])], [finding()]);
    expect(result.total).toBe(1);
    expect(result.segments).toEqual({ urgent: 0, high: 0, medium: 0, none: 1 });
  });
  it.each(["pending", "scanning", "failed", "completed"] as const)("uses completed scan timestamp during %s and marks coverage gaps", (status) => {
    expect(workloadStatus([image("image", [w()], { status, scannedAt: "" })], [finding()])).toMatchObject({ total: 0, unscanned: 1 });
    const result = workloadStatus([image("image", [w()], { status }), image("other", [w()], { status, scannedAt: "" })], [finding()]);
    expect(result).toMatchObject({ total: 1, partlyScanned: 1, segments: { urgent: 1 } });
    expect(result.ranked[0]?.partlyScanned).toBe(true);
  });
  it("deduplicates replicas and repeated occurrences but counts distinct image/package/installed occurrences", () => {
    const result = workloadStatus([image("image", [w(), w()]), image("other", [w()])], [finding(), finding(), finding({ pkg: "other" }), finding({ installed: "0" }), finding({ imageId: "other", severity: "medium" }), finding({ id: "CVE-2026-1002", severity: "high" })]);
    expect(result.total).toBe(1);
    expect(result.ranked[0]).toMatchObject({ tier: "urgent", counts: { urgent: 3, high: 1, medium: 1 } });
  });
  it("keeps same-named stacks and raw images distinct across hosts", () => {
    const result = workloadStatus([image(), image("image", [w("app", "second")], { id: "second~image", hostId: "second" })], [finding(), finding({ hostId: "second", severity: "high" })]);
    expect(result.total).toBe(2);
    expect(result.ranked.map((r) => [r.workload.id, r.tier])).toEqual([["first~app", "urgent"], ["second~app", "high"]]);
  });
  it("ranks KEV first, then tier count, host, workload name and id", () => {
    const cases = [
      { id: "critical", severity: "critical", count: 3 },
      { id: "kev", severity: "medium", count: 1, knownExploited: true },
      { id: "high-two", severity: "high", count: 2 },
      { id: "high-one", severity: "high", count: 1 },
      { id: "medium", severity: "medium", count: 4 },
    ] as const;
    const images = cases.map((c) => image(c.id, [w(c.id)]));
    const findings = cases.flatMap((c) => Array.from({ length: c.count }, (_, n) => finding({ imageId: c.id, pkg: `pkg${n}`, severity: c.severity, knownExploited: "knownExploited" in c })));
    expect(workloadStatus(images, findings).ranked.map((r) => r.workload.name)).toEqual(["kev", "critical", "high-two", "high-one", "medium"]);
    const ties = [w("b"), w("a"), { ...w("z", "second"), name: "a" }, { ...w("c"), name: "a" }];
    expect(workloadStatus([image("image", ties.filter((w) => w.hostId === "first")), image("image", ties.filter((w) => w.hostId === "second"), { id: "second~image", hostId: "second" })], [finding(), finding({ hostId: "second" })]).ranked.map((r) => r.workload.id)).toEqual(["first~a", "first~c", "first~b", "second~z"]);
  });
  it("breaks foreign Compose ties by container name rather than its project label", () => {
    const containers: SecurityWorkload[] = [
      { ...w("z"), kind: "container", name: "Zed", project: "aaa" },
      { ...w("a"), kind: "container", name: "Alpha", project: "zzz" },
    ];
    expect(workloadStatus([image("image", containers)], [finding()]).ranked.map((r) => r.workload.name)).toEqual(["Alpha", "Zed"]);
  });
  it("has an honest zero denominator and segment sum", () => {
    const empty = workloadStatus([], []);
    expect(empty.total).toBe(0);
    const result = workloadStatus([image("image", [w(), w("clean")])], [finding()]);
    expect(Object.values(result.segments).reduce((a, b) => a + b, 0)).toBe(result.total);
  });
});
