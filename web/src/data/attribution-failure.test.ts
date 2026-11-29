// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original attribution refusal and recorded-file mode regression coverage.

import { expect, it } from "vitest";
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
