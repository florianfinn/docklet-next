// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original scope of the reads after a container event.

import { act, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import type { Topic } from "./adapter";
import { useContainers, useImages, useStacks } from "./queries";
import { useCapability } from "./use-capability";

function Open() {
  const stacks = useStacks(), containers = useContainers(), images = useImages();
  useCapability("runContainerCommand", { kind: "container", id: "example" });
  return <p>{[stacks, containers, images].filter((q) => q.isSuccess).length}</p>;
}

it("a container event reads stacks and containers again, not images and capability descriptors", async () => {
  let notify: (topics: Topic[]) => void = () => {};
  const demo = createDemoAdapter();
  const adapter = {
    ...demo,
    subscribeChanges: (listener: (topics: Topic[]) => void) => { notify = listener; return () => {}; },
    listStacks: vi.fn(async () => []), listContainers: vi.fn(async () => []), listImages: vi.fn(async () => []),
    getCapability: vi.fn(demo.getCapability),
  };
  renderWithApp(<Open />, adapter);
  const counts = () => [adapter.listStacks, adapter.listContainers, adapter.listImages, adapter.getCapability].map((read) => read.mock.calls.length);
  await waitFor(() => expect(counts()).toEqual([1, 1, 1, 1]));
  act(() => notify(["runtime"]));
  await waitFor(() => expect(counts()).toEqual([2, 2, 1, 1]));
  act(() => notify(["containers"]));
  await waitFor(() => expect(counts()).toEqual([2, 3, 2, 2]));
});
