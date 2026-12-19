// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 tests for the unreadable lifecycle detail and the self-update run text.

import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { runtimeResponseError } from "./http/runtime-mapping";
import { mapActivityDetail } from "./http/map-dto";
import { LifecycleUnreadableError } from "./lifecycle-unreadable";
import { renderRun } from "./message-code";
import { selfUpdateCodeKey } from "@/domain/self-update";

afterEach(() => setAppLocale("de"));
const body = (code: string, unreadable: unknown) => ({ success: false, error: { code, message: "The operation could not be completed.", unreadable } });

it("decodes the detail only for update.snapshot-unavailable with a known kind and a safe file", () => {
  const safe = runtimeResponseError(body("update.snapshot-unavailable", { kind: "beside-stack", file: "shared.env" }), 409);
  expect(safe instanceof LifecycleUnreadableError && safe.unreadable).toEqual({ kind: "beside-stack", file: "shared.env" });
  expect(safe.outcome).toEqual({ kind: "error", code: "update.snapshot-unavailable", status: 409 });
  for (const file of ["/srv/private/app.env", "../shared.env", "a\\b", "x:y"]) {
    const unsafe = runtimeResponseError(body("update.snapshot-unavailable", { kind: "recorded-input", file }), 409);
    expect(unsafe instanceof LifecycleUnreadableError && unsafe.unreadable).toEqual({ kind: "recorded-input" });
  }
  expect(runtimeResponseError(body("update.snapshot-unavailable", { kind: "arbitrary" }), 409) instanceof LifecycleUnreadableError).toBe(false);
  expect(runtimeResponseError(body("update.target-changed", { kind: "beside-stack", file: "shared.env" }), 409) instanceof LifecycleUnreadableError).toBe(false);
});

// BE1.7 consumer: the settled self-update run keeps its code and shows its text.
it.each(["en-US", "de"] as const)("renders a settled update.self-file-unreadable run (%s)", (locale) => {
  setAppLocale(locale);
  const at = "2026-12-19T00:00:00Z";
  const run = mapActivityDetail({ activity: { id: "example", type: "system_upgrade", environmentId: "0", status: "failed", messageCode: "update.self-file-unreadable", startedAt: at, createdAt: at, endedAt: at }, messages: [], output: [], stepTrace: [], outputTruncated: false });
  expect(renderRun(run, locale).error).toBe(catalogs[locale].images.errors["update_self-file-unreadable"]);
});

// The settings card resolves the settled operation code through selfUpdateCodeKey.
it("resolves the self-update operation code for the settings card", () => {
  expect(selfUpdateCodeKey("update.self-file-unreadable")).toBe("images.errors.update_self-file-unreadable");
});
