// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { render } from "@testing-library/react";
import { IntlProvider } from "use-intl";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { imageBinding } from "@/data/http/update-binding";
import type { UpdateInfo } from "@/domain/model";
import { BindingRefusal } from "./binding-refusal";
const version: UpdateInfo = { state: "version", current: { repository: "registry.example.com:5000/Keep/App", tag: "1.0.0" }, latest: { repository: "registry.example.com:5000/Keep/App", tag: "1.1.0" }, level: "minor", checkedAt: "2026-12-12T00:00:00Z", registry: "example" };
it.each(["en-US", "de"] as const)("renders producer-shaped variable hints in %s", locale => {
 for (const shape of ["tag", "whole"] as const) for (const path of [undefined, ".env"]) {
  const binding = imageBinding({ scope: "service", reason: "variable-reference", service: "app", variable: "APP_IMAGE", shape, ...(path ? { path } : {}) });
  const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={binding} update={version} /></IntlProvider>);
  const text = view.container.textContent!;
  expect(text).toContain("APP_IMAGE"); expect(text).toContain("1.1.0");
  expect(text.includes("registry.example.com:5000/Keep/App:1.1.0")).toBe(shape === "whole");
  expect(text.includes(".env")).toBe(!!path); view.unmount();
 }
 const binding = imageBinding({ scope: "service", reason: "variable-reference", service: "app", variable: "TAG", shape: "tag" });
 const rebuild = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={binding} update={{ ...version, state: "rebuild" }} /></IntlProvider>);
 expect(rebuild.container.textContent).toContain("Pull & Redeploy"); expect(rebuild.container.textContent!.includes("TAG")).toBe(false); rebuild.unmount();
 for (const reason of ["variable-shape", "variable-external", "variable-shared"] as const) {
  // S4 review R1: a same-tag rebuild is Pull & Redeploy for every variable reason.
  const same = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={imageBinding({ scope: "service", service: "app", reason, variable: "TAG" })} update={{ ...version, state: "rebuild" }} /></IntlProvider>);
  expect(same.container.textContent).toContain("Pull & Redeploy"); same.unmount();
  const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={imageBinding({ scope: "service", service: "app", reason, variable: "TAG" })} update={version} /></IntlProvider>);
  expect(view.container.textContent).toContain("app"); expect(view.container.textContent).toContain("1.1.0"); expect(view.container.textContent!.includes("TAG")).toBe(false); view.unmount();
 }
 const old = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={imageBinding({ scope: "service", reason: "variable-reference", service: "app", variable: "TAG" })} update={version} /></IntlProvider>);
 expect(old.container.textContent).toContain(locale === "de" ? "Update nicht angeboten" : "Update not offered"); old.unmount();
});
it("availability counts include a manually refused service alongside an applicable one", async () => {
 const { summarizeUpdates } = await import("@/domain/updates");
 const services = [{ name: "manual", update: version }, { name: "eligible", update: version }];
 expect(summarizeUpdates(services).pending).toBe(2);
});
