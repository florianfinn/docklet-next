// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose guidance command regressions.

import { expect, it } from "vitest";
import { composeRebuildCommands } from "./rebuild-advice";

const build = { source: "build" as const, projectPath: "/srv/projects/example app", project: "example", service: "web.Api" };

it("builds the agreed quoted Compose commands", () => {
  expect(composeRebuildCommands(build)).toEqual([
    "docker compose --project-directory '/srv/projects/example app' -p example build --pull --no-cache -- web.Api",
    "docker compose --project-directory '/srv/projects/example app' -p example up -d --no-deps -- web.Api",
  ]);
});

it.each([
  { projectPath: undefined }, { projectPath: "" }, { projectPath: "/srv/example's app" },
  { projectPath: "/srv/example\napp" }, { projectPath: "/srv/example\rapp" },
  { projectPath: "/srv/example\tapp" }, { projectPath: "/srv/example\u001bapp" }, { projectPath: "/srv/example\u0085app" }, { projectPath: "/srv/example\u2028app" },
  { project: "-example" }, { project: "Example" }, { project: "a".repeat(64) }, { project: "example\n" },
  { service: "-web" }, { service: "web app" }, { service: "a".repeat(256) }, { service: "web\n" },
  { source: "image" as const }, { source: "external" as const },
])("omits commands for invalid or ineligible fields %o", (fields) => {
  expect(composeRebuildCommands({ ...build, ...fields })).toEqual([]);
});
