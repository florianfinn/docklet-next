// Source: docklet-next/issues/533
// Revision: 0d33ae7214e30b00fd553588901c7c2a3ea3a50a
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 drift-unavailable consent in the interactive stack update dialog through the real HTTP update route (BW1.10).

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { updateFixture, revision } from "@/data/http/stack-updates.test-support";
import { response } from "@/data/http/runtime-commands.test-support";
import { renderWithApp } from "@/test/render";
import { StackUpdateDialog } from "./stack-update-dialog";
import { UNAVAILABLE_DIGEST, producedStack, unavailable } from "./drift-unavailable.test-support";

afterEach(() => setAppLocale("de"));

const updateBodies = (f: ReturnType<typeof updateFixture>) => f.writes().filter((call) => call.path.endsWith("/update")).map((call) => JSON.parse(String(call.init.body)));

it.each(["en-US", "de"] as const)("%s the update needs the drift-unavailable consent and sends its digest", async (locale) => {
  setAppLocale(locale);
  const f = updateFixture(), text = catalogs[locale].common.stackUpdates;
  vi.spyOn(f.adapter, "getStack").mockResolvedValue({ ...producedStack(unavailable("compose-file", "compose.yaml")), id: "direct~project" });
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const consent = await screen.findByRole("checkbox", { name: text.driftUnavailable.acknowledge });
  expect(screen.getByRole("status").textContent).toBe(text.driftUnavailable["compose-file"].replace("{file}", "compose.yaml"));
  const send = screen.getByRole("button", { name: text.update });
  await waitFor(() => expect(f.calls.some((call) => call.path.endsWith("/baseline"))).toBe(true));
  expect(send.hasAttribute("disabled")).toBe(true);
  await userEvent.click(consent);
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  await waitFor(() => expect(updateBodies(f)).toEqual([{ expectedRevision: revision, driftUnavailableAccepted: UNAVAILABLE_DIGEST }]));
});

it("a drift-unavailable refusal re-reads the stack, which then asks for the consent", async () => {
  setAppLocale("en-US");
  const f = updateFixture(), text = catalogs["en-US"].common.stackUpdates;
  const read = vi.spyOn(f.adapter, "getStack").mockResolvedValueOnce({ ...producedStack(), id: "direct~project" }).mockResolvedValue({ ...producedStack(unavailable("containers")), id: "direct~project" });
  // The refusal body of imageDTO.Failure("compose.drift-unavailable", 503) (backend/internal/project/image_drift.go).
  f.state.hold = (path: string) => path.endsWith("/update") ? Promise.resolve(response({ success: false, error: { code: "compose.drift-unavailable", message: "The operation could not be completed." } }, 503)) : undefined;
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: text.update });
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  expect(screen.queryByRole("checkbox", { name: text.driftUnavailable.acknowledge }) === null).toBe(true);
  await userEvent.click(send);
  expect((await screen.findByRole("alert")).textContent).toBe(catalogs["en-US"].runMessages.driftUnavailable);
  expect(await screen.findByRole("checkbox", { name: text.driftUnavailable.acknowledge }) !== null).toBe(true);
  expect(read).toHaveBeenCalledTimes(2);
  expect(updateBodies(f)).toEqual([{ expectedRevision: revision }]);
});
