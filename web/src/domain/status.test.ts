// Source: docklet-next/issues/843
// Revision: b2eaf815a67de020bf83a6496001ce2c4868665d
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original test coverage for Docker exit evidence as projected into stack status.

import { describe, expect, it } from "vitest";
import type { Service, Stack } from "./model";
import { STACK_STATUS_TONE, stackStatus } from "./status";

const image = { repository: "example", tag: "1" };
function service(name: string, state: Service["state"]): Service {
  return { name, state, image, health: "none", ports: [], networks: [], restartPolicy: "", memLimitMb: 0, restarts24h: 0, update: { state: "local", current: image } };
}

const running = service("app", "running");
const stopped = service("worker", "stopped");
const failed = { ...stopped, containerId: "h~worker", condition: { containerId: "h~worker", condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-01-01T00:00:00Z" } } satisfies Service;

describe("stackStatus", () => {
  // Created and exited both map to stopped in inventory. The project status
  // distinguishes them, with or without a matching runtime failure condition.
  it.each([
    { name: "running with created", reportedStatus: "partially running", services: [running, stopped], expected: "partial" },
    { name: "running with no container for the other service", reportedStatus: "partially running", services: [running], expected: "partial" },
    { name: "running with a proven failed exit", reportedStatus: "partially running", services: [running, failed], expected: "down" },
    { name: "running with successful exit", reportedStatus: "running", services: [running, stopped], expected: "running" },
    { name: "running replica omitted from the service projection", reportedStatus: "running", services: [stopped], runtimeOnly: true as const, expected: "running" },
    { name: "tracked stack with a retained pre-stop status", reportedStatus: "running", services: [stopped], expected: "stopped" },
    { name: "tracked stack with a retained partial status after stop", reportedStatus: "partially running", services: [stopped], expected: "stopped" },
    { name: "all exited successfully", reportedStatus: "stopped", services: [stopped, service("app", "stopped")], expected: "stopped" },
  ])("labels $name as $expected", ({ reportedStatus, services, runtimeOnly, expected }) => {
    const stack: Stack = { id: "h~p", hostId: "h", name: "app", labels: [], autoUpdate: { mode: "check" }, reportedStatus, services, runtimeOnly };
    const status = stackStatus(stack, undefined);
    expect(status).toBe(expected);
    if (expected === "partial") expect(STACK_STATUS_TONE[status]).toBe("warn");
  });
});
