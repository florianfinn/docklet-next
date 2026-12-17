// Source: docklet-next/issues/880
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-17
// License: Apache-2.0
// Deviations: Original M62 coverage for the live busy/cancelling command refusal toast (candidate run 2, A5).

import { render } from "@testing-library/react";
import { toast } from "sonner";
import { IntlProvider } from "use-intl";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { runtimeResponseError } from "@/data/http/runtime-mapping";
import { useRuntimeError } from "./use-runtime-error";

afterEach(() => vi.restoreAllMocks());

function Report({ error }: { error: unknown }) {
  useRuntimeError()(error);
  return null;
}

it.each([
  ["en-US", "run.busy", "Target busy", "Another command holds this target or its parent. Nothing new was started."],
  ["de", "run.busy", "Ziel belegt", undefined],
  ["en-US", "run.cancelling", "Still cancelling", undefined],
  ["de", "run.cancelling", "Abbruch läuft noch", undefined],
] as const)("A5 %s %s: the live 409 refusal toast has a short title and the sentence once below it", (locale, code, title, sentence) => {
  const error = vi.spyOn(toast, "error").mockImplementation(() => "");
  // The hub's real 409 envelope for a competing command names the active run.
  render(<IntlProvider locale={locale} messages={catalogs[locale]}><Report error={runtimeResponseError({ success: false, data: { code, activeRunId: "run-1" } }, 409)} /></IntlProvider>);
  const [message, options] = error.mock.calls[0]! as [string, { description?: string; action?: { label: string } }];
  const body = catalogs[locale].activity.runtime[code === "run.busy" ? "busyBody" : "cancellingConflictBody"];
  expect([message, options.description, typeof options.action?.label]).toEqual([title, body, "string"]);
  if (sentence) expect(body).toBe(sentence);
  expect(message === body).toBe(false);
});
