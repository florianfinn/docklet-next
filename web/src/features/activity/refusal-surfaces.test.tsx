// Source: docklet-next/issues/880
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 producer-shaped refusal surface regressions.

import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { replacementRefusal } from "@/data/http/replacement-refusal.test-support";
import { mapRuntime, type RuntimeDetail } from "@/data/http/runtime-mapping";
import { renderRun } from "@/data/message-code";
import { uiStyleStore } from "@/shared/preferences/ui-style-store";
import { renderWithApp } from "@/test/render";
import { ActionDialog } from "./ActionDialog";
import { ActionToastView } from "./ActionToastView";
import { ActivityCenter } from "./ActivityCenter";
import { actionDialogStore, openActionDialog } from "./action-dialog-store";
import { activityStore, openActivity } from "./activity-store";
import { RunFocusBody } from "./RunFocus";

afterEach(() => { cleanup(); actionDialogStore.reset(); activityStore.reset(); uiStyleStore.reset(); setAppLocale("de"); });

it.each(["en-US", "de"] as const)("B4.1 %s refusal surfaces show a short status and one full sentence", async (locale) => {
  setAppLocale(locale);
  for (const [code, key] of [["run.busy", "busy"], ["run.cancelling", "cancellingConflict"]] as const) {
    // The checked-in DTO is captured and verified by runtime_replacement_admission_test.go.
    const wire = structuredClone(replacementRefusal.data) as unknown as RuntimeDetail;
    wire.activity.messageCode = code; wire.activity.error = code; wire.activity.latestMessage = code;
    const coded = mapRuntime(wire.activity, "direct", wire.activity.id, wire);
    const run = renderRun(coded, locale);
    const body = catalogs[locale].activity.runtime[`${key}Body`];
    const headline = catalogs[locale].activity.runtime[key];
    expect(run.error).toBe(body);
    const adapter = createDemoAdapter();
    adapter.listActions = async () => [coded];
    adapter.subscribeActions = (push) => { push([coded]); return () => {}; };
    adapter.observeActionDetail = (_, __, push) => { push({ status: "ready", run: coded }); return () => {}; };
    const once = (text: string | null | undefined) => {
      expect(text).toContain(headline);
      expect(text?.split(body).length, text ?? "missing").toBe(2);
    };
    for (const design of ["bar", "edge", "compact"] as const) {
      const view = renderWithApp(<ActionToastView run={run} design={design} detail="full" now={Date.parse(run.startedAt)} major onClose={() => {}} onOpen={() => {}} />, adapter);
      if (design === "compact") expect(view.container.textContent?.split(body).length).toBe(2);
      else once(view.container.textContent);
      view.unmount();
    }
    const focus = renderWithApp(<RunFocusBody run={run} now={Date.parse(run.startedAt)} />, adapter);
    once(focus.container.textContent); focus.unmount();
    openActivity(run.id);
    const center = renderWithApp(<ActivityCenter />, adapter);
    await waitFor(() => {
      const row = document.getElementById(`run-${run.id}`);
      expect(row?.querySelector('[role="img"]')?.getAttribute("aria-label")).toBe(headline);
      expect(row?.textContent?.split(body).length).toBe(2);
    });
    center.unmount(); activityStore.reset();
    for (const design of ["focus", "timeline", "console"] as const) {
      uiStyleStore.set((s) => ({ ...s, actionDialogDesign: design }));
      openActionDialog(run.id);
      const dialog = renderWithApp(<ActionDialog />, adapter);
      once((await screen.findByRole("dialog")).textContent);
      dialog.unmount(); actionDialogStore.reset();
    }
  }
});
