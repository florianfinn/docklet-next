// Source: docklet-next/docs/design/image-versions-and-variable-updates.md
// Revision: fe164fe9fa4926915063cc6f0b0c9848c71ef21a
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original bilingual effective strategy and old-agent omission tests.

import { render } from "@testing-library/react";
import { IntlProvider } from "use-intl";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { updateEligibility } from "@/data/http/update-binding";
import { ServiceUpdateStrategies } from "./stack-update-dialog";

it.each(["en-US", "de"] as const)("shows the executor strategy and source in %s", locale => {
  const services = updateEligibility({ services: [
    { service: "app", eligible: true, strategy: "tag", policySource: "default" },
    { service: "worker", eligible: true, strategy: "digest", policySource: "label" },
    { service: "older-agent", eligible: true },
  ] }).services;
  const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><ServiceUpdateStrategies services={services} selection="*" /></IntlProvider>);
  const text = view.container.textContent ?? "";
  expect(text).toContain(locale === "de" ? "Automatische Richtlinien installieren nur neue Builds" : "Automatic policies install rebuilds only");
  expect(text).toContain(locale === "de" ? "Explizites Label" : "Explicit label");
  expect(text).toContain(locale === "de" ? "Nur neue Builds" : "Rebuilds only");
  expect(text.includes("older-agent")).toBe(false);
  view.unmount();
});
