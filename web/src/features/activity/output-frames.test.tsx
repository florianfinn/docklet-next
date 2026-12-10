// Source: docklet-next/docs/design/activity-discovery.md
// Revision: 9967b32a4dd337d1765a96b5bb27027a1161190b
// Retrieved: 2026-11-21
// License: Apache-2.0
// Deviations: Original M35 #555 tests: Compose log frames read as lines in every output view.

import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import type { ActionRun, RunOutputLine } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { mapActivityDetail } from "@/data/http/map-dto";
import { renderRun } from "@/data/message-code";
import { collapseOutput, presentOutputText } from "./output-collapse";
import { outputText } from "./run-output-text";
import failureFrames from "./testdata/runtime-failure-frames.json";
import { renderMessage } from "@/data/message-code";
import { IMAGE_ERROR_KEYS } from "@/data/wire-catalogue-errors";
import { RunOutput } from "./RunOutput";

// Frames exactly as the backend writer records them (writer_test.go), for runs stored before and after M35.
const created = "{\"log\":\"Container web-1  Created\"}";
const error = "{\"error\":\"Error response from daemon: conflict\"}";

it("decodes a single-key string log frame only once", () => {
  expect(presentOutputText(created)).toBe("Container web-1  Created");
  expect(presentOutputText("{\"log\":\"line\\n\"}")).toBe("line");
  expect(presentOutputText("{\"log\":\"{\\\"error\\\":\\\"example\\\"}\"}")).toBe("{\"error\":\"example\"}");
  expect(presentOutputText("{\"log\":\"{\\\"log\\\":\\\"inner\\\"}\"}")).toBe("{\"log\":\"inner\"}");
  for (const verbatim of ["{\"log\":\"x\",\"stream\":\"stdout\"}", "{\"log\":42}", "{\"log\":null}", "{\"log\":", "[\"log\"]", "plain text", "{}"])
    expect(presentOutputText(verbatim)).toBe(verbatim);
});

function line(text: string, at = "2026-11-12T12:00:00.000Z"): RunOutputLine { return { at, stream: "stdout", text }; }

it("folding and the plain-text export use the decoded line", () => {
  const output = [line("{\"log\":\" 0123456789ab Downloading\"}", "2026-11-12T12:00:00.000Z"), line("{\"log\":\" 0123456789ab Pull complete\"}", "2026-11-12T12:00:01.000Z"), line(error, "2026-11-12T12:00:02.000Z")];
  const rows = collapseOutput(output);
  expect(rows.map((row) => row.line.text)).toEqual([" 0123456789ab Pull complete", "Error response from daemon: conflict"]);
  const text = outputText({ title: "Deploy", output });
  expect(text.includes("{\"log\"")).toBe(false);
  expect(text.includes(error)).toBe(false);
  expect(text).toContain("Error response from daemon: conflict");
});

it("a stored run shows Compose lines without the frame", () => {
  const at = "2026-11-12T12:00:00Z";
  const run = renderRun(mapActivityDetail({ activity: { id: "example-run", type: "project_deploy", environmentId: "direct", status: "success", startedAt: at, createdAt: at, finishedAt: at }, messages: [], output: [{ timestamp: at, stream: "stdout", text: created }, { timestamp: at, stream: "stderr", text: error }], stepTrace: [], outputTruncated: false } as never), "de") as ActionRun;
  renderWithApp(<RunOutput run={run} defaultOpen />);
  expect(screen.queryByText("Container web-1  Created", { normalizer: (s) => s }) !== null).toBe(true);
  expect(document.body.textContent?.includes("{\"log\"")).toBe(false);
  expect(document.body.textContent?.includes(error)).toBe(false);
  expect(document.body.textContent).toContain("Error response from daemon: conflict");
});

it.each(["en-US", "de"] as const)("%s decodes producer failure frames and falls back for legacy and unknown codes", (locale) => {
  const reason = renderMessage({ code: IMAGE_ERROR_KEYS["update.target-changed"], params: {} }, locale);
  expect(presentOutputText(failureFrames[0]!, locale)).toBe(reason);
  expect(presentOutputText('{"error":"target disappeared","code":"runtime.target-removed"}', locale)).toBe(renderMessage({ code: "runtime.target-removed", params: {} }, locale));
  expect(presentOutputText(failureFrames[1]!, locale)).toBe("synthetic uncoded failure");
  expect(presentOutputText('{"error":"legacy"}', locale)).toBe("legacy");
  expect(presentOutputText('{"error":"future failure","code":"future.code"}', locale)).toBe("future failure");
  for (const text of ['{"error":42}', '{"error":"x","code":42}', '{"error":"x","extra":true}', '{"error":', '{"log":"x","error":"y"}']) expect(presentOutputText(text, locale)).toBe(text);
  expect(outputText({ title: "Failure", output: failureFrames.map((text) => line(text)) }, locale)).toContain(reason);
  expect(outputText({ title: "Failure", output: failureFrames.map((text) => line(text)) }, locale)).not.toContain('{"error":');
});

it.each(["en-US", "de"] as const)("%s preserves parameterised errors and decodes nested error frames only once", locale => {
  const error = 'blocked by service example';
  for (const code of ["runtime.stack-blocker", "activity.message"]) expect(presentOutputText(JSON.stringify({error, code}), locale)).toBe(error);
  const inner = JSON.stringify({log: "inner"});
  expect(presentOutputText(JSON.stringify({error: inner}), locale)).toBe(inner);
  expect(presentOutputText(JSON.stringify({error: inner, code: "future.code"}), locale)).toBe(inner);
});
