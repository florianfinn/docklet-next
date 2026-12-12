// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original total bilingual binding render proof.

import { render } from "@testing-library/react";
import { IntlProvider } from "use-intl";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { IMAGE_BINDING_KEYS } from "@/data/wire-catalogue-update";
import type { ImageBinding } from "@/data/http/update-binding";
import { BindingRefusal } from "./binding-refusal";
it.each(["en-US", "de"] as const)("renders every binding reason in %s with service and variable detail", (locale) => {
  for (const reason of Object.keys(IMAGE_BINDING_KEYS) as ImageBinding["reason"][]) {
    const binding: ImageBinding = { scope: "service", service: "example-service", reason, ...(reason === "variable-reference" ? { variable: "SERVICE_IMAGE" } : {}) };
    const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={binding} /></IntlProvider>);
    const text = view.container.textContent ?? "";
    expect(text.includes("images.errors.")).toBe(false);
    expect(text).toContain(locale === "de" ? "Update nicht angeboten:" : "Update not offered:");
    expect(text).toContain("example-service");
    if (reason === "variable-reference") expect(text).toContain("SERVICE_IMAGE");
    view.unmount();
  }
});
it.each(["en-US", "de"] as const)("names the outside-project input in %s and keeps the generic text without it (#735)", (locale) => {
  const named = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={{ scope: "project", reason: "outside-project", path: "../shared/app.env" }} /></IntlProvider>);
  const namedText = named.container.textContent ?? "";
  expect(namedText.includes("../shared/app.env")).toBe(true);
  named.unmount();
  const plain = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={{ scope: "project", reason: "outside-project" }} /></IntlProvider>);
  const text = plain.container.textContent ?? "";
  expect(text.includes("../shared/app.env") || text.includes("{path}") || text === namedText).toBe(false);
  plain.unmount();
});

// M60 S2-R1/R2: an owned interpolation file is not an outside input, and the variable
// reasons name their service exactly once.
it.each(["en-US", "de"] as const)("keeps owned .env bindings off the outside-project text and names the service once in %s", (locale) => {
  const outside = (catalogs[locale].images.errors["binding_outside-project-named"] as string).split("{path}")[0]!;
  for (const reason of ["variable-reference", "variable-shape", "variable-external", "variable-shared"] as const) {
    const binding: ImageBinding = { scope: "service", service: "example-service", reason, variable: "APP_TAG", ...(reason === "variable-reference" ? { path: ".env", shape: "tag" } : {}) };
    const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><BindingRefusal binding={binding} /></IntlProvider>);
    const text = view.container.textContent ?? "";
    expect(text.includes(outside)).toBe(false);
    expect(text.split("example-service").length - 1).toBe(1);
    view.unmount();
  }
});

// A build service that can be rebuilt keeps its refusal reason next to the action (#817).
it.each(["en-US", "de"] as const)("keeps the built-locally reason beside Rebuild and deploy in %s", async (locale) => {
  const { renderWithApp } = await import("@/test/render");
  const { setAppLocale } = await import("@/app/i18n/locale-store");
  const { createDemoAdapter } = await import("@/data/demo/demo-adapter");
  setAppLocale(locale);
  const adapter = createDemoAdapter();
  const stack = { ...await adapter.getStack("media"), hasBuildDirective: true };
  const view = renderWithApp(<BindingRefusal binding={{ scope: "service", service: "example-service", reason: "build-service" }} stack={stack} />, adapter);
  const text = view.container.textContent ?? "";
  expect(text.includes(locale === "de" ? "Update nicht angeboten:" : "Update not offered:")).toBe(true);
  expect(text.includes("example-service")).toBe(true);
  expect(text.includes(locale === "de" ? "Neu bauen und bereitstellen" : "Rebuild and deploy")).toBe(true);
  view.unmount();
  setAppLocale("de");
});
