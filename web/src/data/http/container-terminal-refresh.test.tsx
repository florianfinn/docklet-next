// Source: docklet-next/issues/880
// Revision: 98177ab6da1e2f1d9b34e319b515b3700b0fd60b
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original #880 follow-up: a container run observed going terminal refreshes the container list.

import { act, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";
import { useContainers } from "@/data/queries";
import { renderWithApp } from "@/test/render";
import { snapshot } from "./runtime-commands.test-support";
import { hardeningFixture } from "./web-hardening.test-support";

function Probe() {
  const containers = useContainers();
  const web = containers.data?.find((c) => c.id === "0~web");
  return <output>{web ? web.state : "loading"}</output>;
}
const listReads = (f: ReturnType<typeof hardeningFixture>) => f.fetcher.mock.calls.filter(([input]) => String(input).split("?")[0]?.endsWith("/environments/0/containers")).length;

// The hub-local producer publishes {type:"activity", activityId, activity}; the activity names its environment
// (activity/service_projection.go publishActivityInternal).
it("a terminal container run refreshes the container list without a reload", async () => {
  const f = hardeningFixture(); f.inventory.state.hostIds = ["0"];
  f.state.run = snapshot("0", { type: "container_stop", resourceType: "container", resourceId: "web", resourceName: "web" });
  renderWithApp(<Probe />, f.adapter);
  await screen.findByText("running", { selector: "output" });
  const before = listReads(f);
  f.state.stopped = true;
  f.state.run = { ...f.state.run, status: "success", endedAt: "2026-12-19T00:00:01Z" };
  act(() => { f.source.onmessage?.({ data: JSON.stringify({ channel: "activities", timestamp: f.state.run.endedAt, activity: { type: "activity", activityId: f.state.run.id, activity: f.state.run } }), lastEventId: "" } as MessageEvent); });
  await waitFor(() => expect(listReads(f)).toBeGreaterThan(before));
  await screen.findByText("stopped", { selector: "output" });
});
