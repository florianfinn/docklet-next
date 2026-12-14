// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { expect, it } from "vitest";
import { editEnvWriteLabel, ENV_WRITE_LABEL as label, variableUsers } from "./env-write-label";

it.each(["\n", "\r\n"])("edits only map/list label lines and preserves %j", eol => {
  const lines = (s: string) => s.replaceAll("\n", eol);
  for (const [before, after] of [
    ['services:\n  app:\n    image: ${IMAGE}\n', `services:\n  app:\n    labels:\n      ${label}: "true"\n    image: \${IMAGE}\n`],
    ['services:\n  app:\n    labels:\n      example: keep # comment\n', `services:\n  app:\n    labels:\n      ${label}: "true"\n      example: keep # comment\n`],
    ['services:\n  app:\n    labels:\n      - example=keep\n', `services:\n  app:\n    labels:\n      - ${label}=true\n      - example=keep\n`],
  ]) {
    expect(editEnvWriteLabel(lines(before!), "app", true)).toBe(lines(after!));
    expect(editEnvWriteLabel(lines(after!), "app", false)).toBe(lines(before!));
    expect(editEnvWriteLabel(lines(after!), "app", true)).toBe(lines(after!));
  }
});
it.each([
  'services: { app: { image: "${IMAGE}" } }',
  'services:\n  app: &base\n    image: ${IMAGE}\n',
  'services:\n  app:\n    <<: *base\n',
  'services:\n  app:\n    labels: { example: keep }\n',
  'services:\n  app:\n    extends: base\n',
  'include: other.yaml\nservices:\n  app:\n    image: ${IMAGE}\n',
  'services:\n\tapp:\n    image: ${IMAGE}\n',
  'services:\n  app:\n    image: ${IMAGE}\n---\nservices: {}\n',
])("refuses ambiguous layouts without changing bytes: %s", text => expect(editEnvWriteLabel(text, "app", true)).toBeUndefined());
it("replaces a false label value without reformatting the file", () => {
 const text = `services:\n  app:\n    labels:\n      ${label}: false # keep\n`;
 expect(editEnvWriteLabel(text, "app", true)).toBe(text.replace('false', '"true"'));
});
it("refuses a multiline label value instead of deleting neighbouring fields", () => {
 expect(editEnvWriteLabel(`services:\n  app:\n    labels:\n      ${label}: |\n        true\n    image: example.com/app:1\n`, "app", false)).toBeUndefined();
});

// S4 review R3: an empty label value is not edited into invalid YAML; the snippet covers it.
it("refuses an empty label value instead of producing an implicit-key error", () => {
 expect(editEnvWriteLabel(`services:\n  app:\n    image: x\n    labels:\n      ${label}:\n`, "app", true)).toBeUndefined();
});

it("lists every Compose user of a variable or nothing when the source is not decisive", () => {
  const compose = "services:\n  app:\n    image: example.com/app:${TAG}\n  tools:\n    profiles: [tools]\n    image: example.com/tools:$TAG\n  other:\n    image: example.com/other:${TAG2}\n";
  expect(variableUsers(compose, "TAG")).toEqual(["app", "tools"]);
  expect(variableUsers("%YAML 1.1\n---\nservices:\n  app:\n    image: example.com/app:${TAG}\n", "TAG")).toBe(undefined);
  expect(variableUsers("services:\n  app:\n    image: example.com/app:${OTHER:-${TAG}}\n", "TAG")).toBe(undefined);
  expect(variableUsers("services:\n  app: &app\n    image: example.com/app:${TAG}\n", "TAG")).toBe(undefined);
  expect(variableUsers(`include:\n  - extra.yaml\n${compose}`, "TAG")).toBe(undefined);
  expect(variableUsers("services:\n  app:\n    extends: base\n", "TAG")).toBe(undefined);
  expect(variableUsers("services:\n  <<:\n    tools:\n      image: example.com/tools:${TAG}\n  app:\n    image: example.com/app:${TAG}\n", "TAG")).toBe(undefined);
});
