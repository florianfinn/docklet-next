// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal. M64 #853: shared Go and web corpus.

import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, it } from "vitest";
import { editEnvWriteGroup, editEnvWriteLabel, ENV_WRITE_LABEL as label } from "./env-write-label";

// B6.9: the server splice (backend/internal/project/lifecycle_env_label_test.go) reads the same corpus.
type CorpusCase = { name: string; services: string[]; allow: boolean; input: string; output: string | null };
const corpus = JSON.parse(readFileSync(resolve(process.cwd(), "../types/updater/testdata/env-write-label/corpus.json"), "utf8")) as CorpusCase[];
it("covers the shared corpus", () => expect(corpus.length >= 30).toBe(true));
it.each(corpus.map(c => [c.name, c] as const))("agrees with the shared corpus: %s", (_name, c) => {
  expect(editEnvWriteGroup(c.input, c.services, c.allow) ?? null).toBe(c.output);
});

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
