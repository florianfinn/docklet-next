// Source: docklet-next/docs/design/images-updates.md
// Revision: 5c1c4dd77cbeb7b5f702e50937bfc64de3c3f9d8
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Original stored-observation and deployment-history consumer for issue #231; M21 reads the pattern-tag checker fixture; #634 build dates.

import { describe, expect, it } from "vitest";
import { mapStack, type ProjectRow } from "./inventory-mapping";
import { mapUpdateInfo } from "./update-mapping";
import { hasUpdate, summarizeUpdates } from "@/domain/updates";
import { checkTimes } from "@/shared/components/updates/update-times";
import type { components } from "@/api/generated/schema";
import patternTags from "./testdata/pattern-tag-updates.json";

import { observation } from "./update-observation.test-support";

const image = { repository: "example", tag: "1.0.0" };
describe("stored update observation", () => {
  it.each(["version", "rebuild", "current", "local", "unknown", "error", "unchecked"] as const)("preserves %s without raw server diagnostics", (state) => {
    const value = mapUpdateInfo({ ...observation(state), code: "registry.authentication-required" }, image, "example:1.0.0", true);
    expect(value).toMatchObject({ state, code: "registry.authentication-required", stale: true });
    expect(JSON.stringify(value)).not.toContain("private raw diagnostic");
  });
  it("refuses mismatched image identity and incomplete version evidence", () => {
    expect(mapUpdateInfo(observation("version"), image, "example:2.0.0").state).toBe("unchecked");
    expect(mapUpdateInfo({ ...observation("version"), latestVersion: "" }, image, "example:1.0.0").state).toBe("unknown");
    expect(() => mapUpdateInfo({ ...observation("current"), checkedAt: "" }, image, "example:1.0.0")).toThrow();
    expect(() => mapUpdateInfo({ ...observation("current"), authRegistry: 42 } as never, image, "example:1.0.0")).toThrow();
  });
  it("labels same-tag rebuilds by build date and never by an echoed tag or digest", () => {
    const latestTag = { repository: "example", tag: "latest", deployed: "2026-11-10T07:00:00Z" };
    const digest = (c: string) => `sha256:${c.repeat(64)}`;
    const unlabelled = { ...observation("rebuild"), imageRef: "example:latest", currentVersion: "latest", latestVersion: "latest", currentDigest: digest("a"), latestDigest: digest("b"), updateType: "digest", platform: "linux/amd64" };
    const dated = mapUpdateInfo({ ...unlabelled, currentCreated: "2026-11-12T08:00:00Z", latestCreated: "2026-11-24T06:00:00Z" }, latestTag, "example:latest");
    expect(dated).toMatchObject({ state: "rebuild", current: { published: "2026-11-12T08:00:00Z" }, latest: { tag: "latest", published: "2026-11-24T06:00:00Z" } });
    expect(dated.state === "rebuild" && dated.latest.version).toBe(undefined);
    // Without build dates the running image keeps its deploy date; the candidate inherits nothing.
    const undated = mapUpdateInfo(unlabelled, latestTag, "example:latest");
    expect(undated.current).toEqual({ repository: "example", tag: "latest", version: "latest", deployed: "2026-11-10T07:00:00Z" });
    expect(undated.state === "rebuild" && undated.latest).toEqual({ repository: "example", tag: "latest" });
    expect(mapUpdateInfo({ ...unlabelled, latestVersion: "1.2.3" }, latestTag, "example:latest")).toMatchObject({ latest: { version: "1.2.3" } });
    expect(() => mapUpdateInfo({ ...unlabelled, latestCreated: "yesterday" }, latestTag, "example:latest")).toThrow();
  });
  it("ignores a rebuild version that only repeats the running one", () => {
    const patterned = { repository: "example", tag: "release-1.0.0" };
    const echoed = { ...observation("rebuild"), imageRef: "example:release-1.0.0", currentVersion: "1.0.0", latestVersion: "1.0.0", latestCreated: "2026-11-24T06:00:00Z", updateType: "digest", platform: "linux/amd64" };
    const tagPolicy = mapUpdateInfo(echoed, patterned, "example:release-1.0.0");
    expect(tagPolicy.state === "rebuild" && tagPolicy.latest).toEqual({ ...patterned, published: "2026-11-24T06:00:00Z" });
    const droppedLabel = mapUpdateInfo({ ...echoed, imageRef: "example:stable", currentVersion: "1.2.3", latestVersion: "1.2.3" }, { repository: "example", tag: "stable" }, "example:stable");
    expect(droppedLabel.state === "rebuild" && droppedLabel.latest.version).toBe(undefined);
    expect(mapUpdateInfo({ ...echoed, latestVersion: "1.0.1" }, patterned, "example:release-1.0.0")).toMatchObject({ latest: { version: "1.0.1" } });
  });
  it("does not call a partially checked stack current", () => {
    expect(summarizeUpdates([{ name: "web", update: mapUpdateInfo(observation("current"), image, "example:1.0.0") }, { name: "db", update: { state: "unchecked", current: image } }]).visual).toBe("unchecked");
  });
});

it("keeps per-service policy observations separate for a shared image reference", () => {
  const services: NonNullable<ProjectRow["runtimeServices"]> = [{ name: "web", image: "example:1.0.0", status: "running" }, { name: "db", image: "example:1.0.0", status: "running" }];
  const row: ProjectRow = { id: "project", name: "Example", tags: [], status: "running", isArchived: false, serviceCount: 2, runningCount: 2, path: "/srv/example", createdAt: "2026-10-26T00:00:00Z", updatedAt: "2026-10-26T00:00:00Z", runtimeServices: services };
  const updateInfo: ProjectRow["updateInfo"] = { checkedImageCount: 2, errorCount: 0, hasUpdate: true, imageCount: 2, imagesNotPulled: 0, imagesWithUpdates: 1, status: "has_update", updateInfoByRef: { "example:1.0.0": observation("version") }, serviceUpdates: { web: { imageRef: "example:1.0.0", updateInfo: observation("current") }, db: { imageRef: "example:1.0.0", updateInfo: observation("rebuild") } } };
  const mapped = mapStack({ ...row, updateInfo }, "host", [], { stale: false });
  expect(mapped.services.map((service) => service.update.state)).toEqual(["current", "rebuild"]);
  updateInfo.serviceUpdates!.db = { imageRef: "example:2.0.0", updateInfo: observation("version") };
  expect(mapStack({ ...row, updateInfo }, "host", [], { stale: false }).services[1]!.update.state).toBe("unchecked");
});

it("incomplete project counts cannot turn known service observations into all-current", () => {
  const row: ProjectRow = { id: "project", name: "Example", tags: [], status: "running", isArchived: false, serviceCount: 1, runningCount: 1, path: "/srv/example", createdAt: "2026-10-26T00:00:00Z", updatedAt: "2026-10-26T00:00:00Z", runtimeServices: [{ name: "web", image: "example:1.0.0", status: "running" }], updateInfo: { status: "unknown", hasUpdate: false, imageCount: 2, checkedImageCount: 1, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0, serviceUpdates: { web: { imageRef: "example:1.0.0", updateInfo: observation("current") } } } };
  const mapped = mapStack(row, "host", [], { stale: false });
  expect(mapped.services[0]!.update.state).toBe("current"); expect(summarizeUpdates(mapped.services).visual).toBe("unchecked");
  expect(() => mapStack({ ...row, updateInfo: { ...row.updateInfo!, imageCount: "two" } as never }, "host", [], { stale: false })).toThrow();
});


// The hover names missing images from producer counts; other gaps count beside them. Without imageRefs only counts exist.
it("names missing images from producer counts without hiding other gaps", () => {
  const missing = (ref: string) => ({ imageRef: ref, updateInfo: { ...observation("unknown"), imageRef: ref, updateType: "not_pulled" } });
  const runtimeServices: NonNullable<ProjectRow["runtimeServices"]> = [{ name: "web", image: "example:1.0.0", status: "running" }, { name: "a1", image: "example/a:1", status: "running" }, { name: "a2", image: "example/a:1", status: "running" }];
  const updateInfo: ProjectRow["updateInfo"] = { status: "not_pulled", hasUpdate: false, imageCount: 2, checkedImageCount: 2, imagesWithUpdates: 0, imagesNotPulled: 1, notPulledImageRefs: ["example/a:1"], errorCount: 0, serviceUpdates: { web: { imageRef: "example:1.0.0", updateInfo: observation("current") }, a1: missing("example/a:1"), a2: missing("example/a:1") } };
  const row: ProjectRow = { id: "project", name: "Example", tags: [], status: "running", isArchived: false, serviceCount: 3, runningCount: 3, path: "/srv/example", createdAt: "2026-10-26T00:00:00Z", updatedAt: "2026-10-26T00:00:00Z", runtimeServices, updateInfo };
  const times = (info: ProjectRow["updateInfo"], services = runtimeServices) => { const m = mapStack({ ...row, runtimeServices: services, updateInfo: info }, "host", [], { stale: false }); return checkTimes(m.services.map((s) => s.update), m.updateGaps); };
  // Shared missing image a is the only gap: checked neighbours stay checked and a counts once.
  expect(times(updateInfo)).toMatchObject({ unchecked: 0, notPulled: 1 });
  // An unattributed missing image b counts too.
  expect(times({ ...updateInfo, imagesNotPulled: 2, notPulledImageRefs: ["example/a:1", "example/b:1"] })).toMatchObject({ unchecked: 0, notPulled: 2 });
  // Unrecorded or failed images keep the unchecked count beside the missing one.
  expect(times({ ...updateInfo, imageCount: 3 })).toMatchObject({ unchecked: 1, notPulled: 1 });
  expect(times({ ...updateInfo, errorCount: 1 })).toMatchObject({ unchecked: 1, notPulled: 1 });
  // A service without its own observation stays unchecked although its reference counts as checked.
  expect(times(updateInfo, [...runtimeServices, { name: "web2", image: "example:2.0.0", status: "running" }])).toMatchObject({ unchecked: 1, notPulled: 1 });
});

describe("check gaps by image reference", () => {
  const states = { web: "current", db: "current", vpn: "error" } as const;
  /** Shape of buildUpdateInfoSummary: every reference listed, only recorded results in the map. */
  const stack = (services: Record<string, Parameters<typeof observation>[0] | undefined>, extra: Record<string, Parameters<typeof observation>[0] | undefined> = {}, notPulled: string[] = []) => {
    const ref = (name: string) => `example/${name}:1`;
    const result = (name: string, state: Parameters<typeof observation>[0]) => ({ ...observation(state), imageRef: ref(name) });
    const all = Object.entries({ ...services, ...extra });
    const recorded = all.flatMap(([name, state]) => state ? [[ref(name), result(name, state)] as const] : []);
    const updateInfo: ProjectRow["updateInfo"] = { status: "error", hasUpdate: false, imageRefs: all.map(([name]) => ref(name)), imageCount: all.length,
      checkedImageCount: recorded.filter(([, { state }]) => state !== "unknown" && state !== "unchecked").length, errorCount: recorded.filter(([, { state }]) => state === "error").length,
      imagesWithUpdates: 0, imagesNotPulled: notPulled.length, notPulledImageRefs: notPulled.map(ref), updateInfoByRef: Object.fromEntries(recorded),
      serviceUpdates: Object.fromEntries(Object.entries(services).map(([name, state]) => [name, { imageRef: ref(name), ...(state ? { updateInfo: result(name, state) } : {}) }])) };
    const names = Object.keys(services);
    const row: ProjectRow = { id: "project", name: "Example", tags: [], status: "running", isArchived: false, serviceCount: names.length, runningCount: names.length, path: "/srv/example", createdAt: "2026-10-26T00:00:00Z", updatedAt: "2026-10-26T00:00:00Z", runtimeServices: names.map((name) => ({ name, image: ref(name), status: "running" })), updateInfo };
    const mapped = mapStack(row, "host", [], { stale: false });
    return { unchecked: checkTimes(mapped.services.map((s) => s.update), mapped.updateGaps).unchecked, incomplete: mapped.services.some((s) => s.update.incomplete), visual: summarizeUpdates(mapped.services).visual };
  };
  it("one failed check leaves its checked neighbours checked", () => {
    expect(stack(states)).toEqual({ unchecked: 0, incomplete: false, visual: "error" });
  });
  it("counts each image without a result once", () => {
    expect(stack({ ...states, a: undefined, b: "unknown" })).toMatchObject({ unchecked: 2, incomplete: false });
    expect(stack({ web: "current", a: undefined })).toEqual({ unchecked: 1, incomplete: false, visual: "unchecked" });
  });
  it("keeps the stack incomplete for a gap no service shows", () => {
    for (const gap of [undefined, "unknown", "error"] as const) expect(stack({ web: "current" }, { job: gap })).toEqual({ unchecked: 1, incomplete: true, visual: "unchecked" });
  });
  it("lets a drifted service stand for the image its definition names", () => {
    const row = { id: "drift", name: "drift", status: "running", runtimeServices: [{ name: "app", image: "example/app:2", status: "running" }], updateInfo: { status: "unknown", hasUpdate: false, imageRefs: ["example/app:1"], imageCount: 1, checkedImageCount: 0, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0, serviceUpdates: { app: { imageRef: "example/app:1", runningImageRefs: ["example/app:2"] } } } } as unknown as ProjectRow;
    const mapped = mapStack(row, "host", [], { stale: false });
    expect([checkTimes(mapped.services.map((s) => s.update), mapped.updateGaps).unchecked, !!mapped.services[0]!.update.incomplete]).toEqual([1, false]);
  });
  it("names an absent image only as absent", () => {
    // The producer reports an absent image as unknown, so it is also missing from checkedImageCount.
    expect(stack({ web: "current", job: "unknown" }, {}, ["job"])).toMatchObject({ unchecked: 0, incomplete: false });
    expect(stack({ web: "current" }, { job: "unknown" }, ["job"])).toEqual({ unchecked: 0, incomplete: true, visual: "unchecked" });
  });
});

it("version observations accept release build metadata without changing update level", () => {
  expect(mapUpdateInfo({ ...observation("version"), currentVersion: "v1.0.0+current.7", latestVersion: "1.1.0+candidate.9" }, image, "example:1.0.0")).toMatchObject({ state: "version", level: "minor", latest: { version: "1.1.0+candidate.9" } });
  for (const currentVersion of ["01.0.0+build", "1.0.0-rc.1+build", "9007199254740992.0.0+build"]) expect(mapUpdateInfo({ ...observation("version"), currentVersion }, image, "example:1.0.0").state).toBe("unknown");
});

// The backend checker test produces this fixture from real tag-policy selections.
type PatternTagCase = { name: string; currentTag: string; update: Pick<components["schemas"]["ImageUpdateInfo"], "state" | "hasUpdate" | "updateType" | "currentVersion" | "latestVersion"> };
it.each(patternTags as PatternTagCase[])("shows the $name tag-policy selection as a version update", ({ currentTag, update }) => {
  const reference = `registry.example.com/app:${currentTag}`;
  const mapped = mapUpdateInfo({ ...observation("version"), ...update, imageRef: reference }, { repository: "registry.example.com/app", tag: currentTag }, reference);
  expect(mapped).toMatchObject({ state: "version", level: "minor", current: { version: "1.0.0" }, latest: { version: "1.1.0" } });
  expect(hasUpdate(mapped)).toBe(true);
  expect(summarizeUpdates([{ name: "app", update: mapped }]).pending).toBe(1);
});

it("an envelope without a result never falls back to the reference entry of another platform (#647)", () => {
  const row: ProjectRow = { id: "project", name: "Example", tags: [], status: "running", isArchived: false, serviceCount: 2, runningCount: 2, path: "/srv/example", createdAt: "2026-10-26T00:00:00Z", updatedAt: "2026-10-26T00:00:00Z", runtimeServices: [{ name: "web", image: "example:1.0.0", status: "running" }, { name: "worker", image: "example:1.0.0", status: "created" }], updateInfo: { status: "unknown", hasUpdate: false, imageCount: 1, checkedImageCount: 0, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0, updateInfoByRef: { "example:1.0.0": observation("current") }, serviceUpdates: { web: { imageRef: "example:1.0.0", updateInfo: observation("current") }, worker: { imageRef: "example:1.0.0" } } } };
  const mapped = mapStack(row, "host", [], { stale: false });
  expect(mapped.services.map((service) => service.update.state)).toEqual(["current", "unchecked"]);
});

it("maps running drift refs instead of a mismatched configured local check",()=>{
 const row={id:"drift",name:"drift",status:"running",runtimeServices:[{name:"app",image:"example.com/external:2",status:"running",redeployDisabled:false}],updateInfo:{status:"unknown",hasUpdate:false,imageCount:0,checkedImageCount:0,imagesWithUpdates:0,imagesNotPulled:0,errorCount:0,serviceUpdates:{app:{imageRef:"example.com/definition:1",runningImageRefs:["example.com/external:2"],runningImageRefsTruncated:true}}}} as unknown as ProjectRow;
 const stack=mapStack(row,"0",[],{stale:false});
 expect(stack.services[0]!.update).toMatchObject({state:"unchecked",runningImageRefs:["example.com/external:2"],runningImageRefsTruncated:true,definitionImage:"example.com/definition:1"});
 expect(hasUpdate(stack.services[0]!.update)).toBe(false);
 expect(stack.services[0]!.update.definitionBuildHint).toBeUndefined();
});

it("maps the definition image build hint of a drifted service (#855)",()=>{
 const row={id:"drift",name:"drift",status:"running",runtimeServices:[{name:"app",image:"example.com/external:2",status:"running",redeployDisabled:false}],updateInfo:{status:"unknown",hasUpdate:false,imageCount:0,checkedImageCount:0,imagesWithUpdates:0,imagesNotPulled:0,errorCount:0,serviceUpdates:{app:{imageRef:"app:latest",runningImageRefs:["example.com/external:2"],definitionBuildHint:true}}}} as unknown as ProjectRow;
 expect(mapStack(row,"0",[],{stale:false}).services[0]!.update).toMatchObject({runningImageRefs:["example.com/external:2"],definitionImage:"app:latest",definitionBuildHint:true});
});
