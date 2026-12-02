// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose guidance command builder.

import type { RebuildCompose } from "./model";

const PROJECT = /^[a-z0-9][a-z0-9_-]{0,62}$/;
const SERVICE = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$/;
// A quote ends the quoted path; control and line-separator characters garble the copied text.
// eslint-disable-next-line no-control-regex
const UNSAFE_PATH = /['\u0000-\u001f\u007f-\u009f\u2028\u2029]/;

export function composeRebuildCommands({ source, project, service, projectPath }: RebuildCompose): string[] {
  if (source !== "build" || !projectPath || UNSAFE_PATH.test(projectPath) || !PROJECT.test(project) || !SERVICE.test(service)) return [];
  const compose = ["docker", "compose", "--project-directory", `'${projectPath}'`, "-p", project];
  return [
    [...compose, "build", "--pull", "--no-cache", "--", service].join(" "),
    [...compose, "up", "-d", "--no-deps", "--", service].join(" "),
  ];
}
