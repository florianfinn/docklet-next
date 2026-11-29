// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original attribution refusal and recorded-file mode regression coverage.

import { expect, it } from "vitest";
import { mapActivityDetail } from "./http/map-dto";
import { renderRun } from "./message-code";
import { IMAGE_ERROR_KEYS } from "./wire-catalogue-errors";
import { MESSAGE_CODE_KEYS } from "./wire-catalogue-messages";
import { UPDATE_REASON_KEYS } from "./wire-catalogue-update";
import { en, de } from "./wire-catalogue-render.test-support";

it("renders the durable attribution refusal and waiter problem in both locales", () => {
  const code = "compose.env-attribution-unavailable";
  const key = IMAGE_ERROR_KEYS[code];
  expect(MESSAGE_CODE_KEYS[code]).toBe(key);
  expect(UPDATE_REASON_KEYS[code]).toBe(key);
  expect(en(key)).toBe("Docklet could not read this stack's containers to find the env files it was started with. Nothing was changed; try again.");
  expect(de(key)).toBe("Docklet konnte die Container dieses Stacks nicht lesen, um die beim Start verwendeten Env-Dateien zu ermitteln. Es wurde nichts geändert; versuche es erneut.");
});


it("renders the durable refusal through the activity DTO consumer", () => {
  const run = mapActivityDetail({ activity: { id: "example", type: "project_update", environmentId: "example", status: "failed", startedAt: "2026-11-29T12:00:00Z", createdAt: "2026-11-29T12:00:00Z", error: "raw-docker-sentinel", imageLifecycle: { runId: "example", verified: false, volumeDataIncluded: false, code: "compose.env-attribution-unavailable", httpStatus: 503 } }, messages: [], output: [], stepTrace: [], outputTruncated: false });
  expect(renderRun(run, "en-US").error).toBe(en("runMessages.envAttributionUnavailable"));
  expect(renderRun(run, "de").error).toBe(de("runMessages.envAttributionUnavailable"));
  expect(renderRun(run, "de").error).not.toContain("raw-docker-sentinel");
});
