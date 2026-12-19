// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 unreadable lifecycle input through the real HTTP decoder and the stack update dialog; delta-1 admission env_file refusal. #880: the baseline read names the input.

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { response } from "@/data/http/runtime-commands.test-support";
import { renderWithApp } from "@/test/render";
import { StackUpdateDialog } from "./stack-update-dialog";

afterEach(() => setAppLocale("de"));

// The refusal body of lifecycleUnreadable (backend/internal/project/lifecycle_external.go).
const refusal = (unreadable: unknown) => ({ success: false, error: { code: "update.snapshot-unavailable", message: "The operation could not be completed.", unreadable } });

it.each([
  ["en-US", { kind: "beside-stack", file: "shared.env" }, "Docklet could not read shared.env beside this stack. Fix its permissions and try again."],
  ["de", { kind: "recorded-input", file: "env/app.env" }, "Docklet konnte die Env-Datei env/app.env dieses Stacks nicht lesen. Korrigiere die Berechtigungen und versuche es erneut."],
  ["en-US", { kind: "recorded-input", file: "/srv/private/app.env" }, "Docklet could not read an env file of this stack. Fix its permissions and try again."],
  ["en-US", { kind: "projects-directory" }, "Docklet could not read the projects directory. Fix its permissions and try again."],
] as const)("names the unreadable input on submit (%s %#)", async (locale, unreadable, text) => {
  setAppLocale(locale);
  const f = updateFixture();
  f.state.hold = (path: string) => path.endsWith("/update") ? Promise.resolve(response(refusal(unreadable), 409)) : undefined;
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: catalogs[locale].common.stackUpdates.update });
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  expect((await screen.findByRole("alert")).textContent).toBe(text);
  expect(document.body.textContent?.includes("/srv/private")).toBe(false);
});

it("keeps the generic snapshot text when the detail is outside the contract", async () => {
  const f = updateFixture();
  f.state.hold = (path: string) => path.endsWith("/update") ? Promise.resolve(response(refusal({ kind: "arbitrary", file: "shared.env" }), 409)) : undefined;
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: catalogs.de.common.stackUpdates.update });
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  expect((await screen.findByRole("alert")).textContent).toContain(catalogs.de.images.errors["update_snapshot-unavailable"]);
});

// M64 A8 (delta 1): an admission refused because a file the stack needs is unreadable names it in the dialog.
const envRefusal = (file: string) => ({ success: false, error: { code: "runtime.target-unavailable", message: "The operation could not be completed.", envUnreadable: { code: "project.env-unreadable", file, uid: 65532, gid: 65532 } } });

it.each([
  ["en-US", "m64-side.env", "Docklet (uid 65532, gid 65532) cannot read m64-side.env, which this stack needs. Fix its permissions or set PUID/PGID."],
  ["de", "config/side.env", "Docklet (UID 65532, GID 65532) kann config/side.env nicht lesen, die dieser Stack braucht. Korrigiere die Berechtigungen oder setze PUID/PGID."],
] as const)("names an unreadable env_file from the admission refusal (%s)", async (locale, file, text) => {
  setAppLocale(locale);
  const f = updateFixture();
  f.state.hold = (path: string) => path.endsWith("/update") ? Promise.resolve(response(envRefusal(file), 409)) : undefined;
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: catalogs[locale].common.stackUpdates.update });
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  expect((await screen.findByRole("alert")).textContent).toBe(text);
});

// #880: the baseline read the dialog makes before a send names the unreadable input too.
it.each([
  ["en-US", { kind: "beside-stack", file: "shared.env" }, "Docklet could not read shared.env beside this stack. Fix its permissions and try again."],
  ["de", { kind: "recorded-input", file: "service.env" }, "Docklet konnte die Env-Datei service.env dieses Stacks nicht lesen. Korrigiere die Berechtigungen und versuche es erneut."],
] as const)("names the unreadable input from the baseline read (%s)", async (locale, unreadable, text) => {
  setAppLocale(locale);
  const f = updateFixture();
  f.state.hold = (path: string) => path.endsWith("/baseline") ? Promise.resolve(response(refusal(unreadable), 409)) : undefined;
  await f.adapter.getCurrentUser();
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  expect((await screen.findByRole("alert")).textContent).toBe(text);
  expect(screen.getByRole("button", { name: catalogs[locale].common.stackUpdates.update }).hasAttribute("disabled")).toBe(true);
});
