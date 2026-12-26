// Source: docklet-next/issues/724
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original runtime-only project reader regressions with production-shaped project rows.

import { expect, it, vi } from "vitest";

import type { Host } from "@/domain/model";
import { createInventoryReader } from "./inventory";

const host = { id: "direct", status: "online" } as Host;
const runtime = { name: "web", containerId: "abc123", containerName: "edge-web-1", image: "example.com/web:1.0", status: "running" };
const rows = [
  { id: "compose:edge", name: "edge", status: "running", isDiscovered: true, serviceCount: 1, runningCount: 1, runtimeServices: [runtime] },
  { id: "tracked-uuid", name: "tracked", status: "running", serviceCount: 1, runningCount: 1, runtimeServices: [runtime] },
  { id: "compose:broken", status: "running", isDiscovered: true },
  { id: "compose:a~b", name: "tilde", status: "running", isDiscovered: true, runtimeServices: [runtime] },
];

function reader(response: () => Response) {
  const urls: string[] = [];
  const onState = vi.fn();
  const fetcher: typeof fetch = async (input) => { urls.push(String(input)); return response(); };
  return { urls, onState, read: createInventoryReader("/api", fetcher, async () => [host], async () => {}, onState, async () => new Map()) };
}

it("reads the host's updates view and keeps only well-formed runtime-only rows", async () => {
  const r = reader(() => Response.json({ success: true, data: rows, pagination: { totalItems: rows.length } }));
  const stacks = await r.read.listRuntimeOnlyStacks!("direct");
  expect(r.urls.length).toBe(1);
  const url = new URL(r.urls[0]!, "https://hub.example.com");
  expect(url.pathname).toBe("/api/environments/direct/projects");
  expect(url.searchParams.get("updates")).toBe("has_update");
  // Tracked rows, a row without a name and an ID with the reserved separator are not runtime-only stacks.
  expect(stacks.map((s) => [s.id, s.name, s.runtimeOnly])).toEqual([["direct~compose:edge", "edge", true]]);
  expect(stacks[0]!.services.map((s) => [s.name, s.containerId])).toEqual([["web", "direct~abc123"]]);
  expect(r.onState).not.toHaveBeenCalled();
});

it("fails on its own without touching the host's shared inventory state", async () => {
  const r = reader(() => Response.json({ success: false, code: "agent.unavailable" }, { status: 503 }));
  await expect(r.read.listRuntimeOnlyStacks!("direct")).rejects.toThrow();
  expect(r.onState).not.toHaveBeenCalled();
});

it("drops a discovered row whose ID is not its Compose name or whose services are malformed, keeping valid siblings", async () => {
  const bad = [
    { id: "tracked-uuid", name: "renamed", status: "running", isDiscovered: true, runtimeServices: [runtime] },
    { id: "compose:objects", name: "objects", status: "running", isDiscovered: true, runtimeServices: [{ ...runtime, name: { text: "web" } }] },
    { id: "compose:ids", name: "ids", status: "running", isDiscovered: true, runtimeServices: [{ ...runtime, containerId: 7 }] },
    { id: "compose:names", name: "names", status: "running", isDiscovered: true, runtimeServices: [{ ...runtime, containerName: 7 }] },
    rows[0],
  ];
  const r = reader(() => Response.json({ success: true, data: bad, pagination: { totalItems: bad.length } }));
  const stacks = await r.read.listRuntimeOnlyStacks!("direct");
  expect(stacks.map((s) => s.id)).toEqual(["direct~compose:edge"]);
});

it("carries the project's count of images with updates for the runtime-only chip", async () => {
  const counted = [{ ...rows[0], updateInfo: { status: "has_update", hasUpdate: true, imageCount: 2, checkedImageCount: 1, imagesWithUpdates: 1, errorCount: 0, imagesNotPulled: 0 } }];
  const r = reader(() => Response.json({ success: true, data: counted, pagination: { totalItems: 1 } }));
  const stacks = await r.read.listRuntimeOnlyStacks!("direct");
  expect(stacks.map((s) => s.projectPending)).toEqual([1]);
});

it("reads an image reference without a tag as latest, but a digest alone as no tag", async () => {
  const images = { untagged: "example/app", port: "registry.example.com:5000/app", tagged: "example/app:2", digest: `example/app@sha256:${"a".repeat(64)}` };
  const row = { ...rows[0], runtimeServices: Object.entries(images).map(([name, image]) => ({ ...runtime, name, image })) };
  const r = reader(() => Response.json({ success: true, data: [row], pagination: { totalItems: 1 } }));
  const [stack] = await r.read.listRuntimeOnlyStacks!("direct");
  expect(Object.fromEntries(stack!.services.map((s) => [s.name, s.image.tag]))).toEqual({ untagged: "latest", port: "latest", tagged: "2", digest: "" });
  expect(stack!.services[1]!.image.repository).toBe("registry.example.com:5000/app");
});
