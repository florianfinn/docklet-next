// Source: docklet-next/web/public/app.webmanifest
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original install control regression tests.

import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "use-intl";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { captureInstallPrompt, resetInstallPrompt } from "@/shared/lib/install-prompt";
import { InstallAppCard } from "./InstallAppCard";

afterEach(() => { cleanup(); resetInstallPrompt(); });
const mount = (locale: "en-US" | "de") => render(<IntlProvider locale={locale} messages={catalogs[locale]}><InstallAppCard /></IntlProvider>);
function offer(outcome: "accepted" | "dismissed" | "fails" = "accepted") {
  const event = Object.assign(new Event("beforeinstallprompt", { cancelable: true }), { prompt: vi.fn(async () => { if (outcome === "fails") throw new DOMException("invalid", "InvalidStateError"); return { outcome }; }) });
  act(() => { window.dispatchEvent(event); });
  return event;
}

for (const locale of ["en-US", "de"] as const) {
  const t = catalogs[locale].settings.installApp;
  it(`${locale} keeps the browser offer for the button, prompts once and shows the installed state`, async () => {
    captureInstallPrompt(window); mount(locale);
    expect(screen.getByText(t.manual) !== null).toBe(true);
    expect(screen.queryByRole("button", { name: t.action }) !== null).toBe(false);
    const event = offer();
    expect(event.defaultPrevented).toBe(true);
    await userEvent.click(await screen.findByRole("button", { name: t.action }));
    expect(event.prompt).toHaveBeenCalledTimes(1);
    act(() => { window.dispatchEvent(new Event("appinstalled")); });
    await waitFor(() => expect(screen.getByText(t.installed) !== null).toBe(true));
    expect(screen.queryByRole("button", { name: t.action }) !== null).toBe(false);
  });
  it.each(["dismissed", "fails"] as const)(`${locale} a %s offer falls back to the manual hint until the browser offers again`, async (outcome) => {
    captureInstallPrompt(window); mount(locale);
    offer(outcome);
    await userEvent.click(await screen.findByRole("button", { name: t.action }));
    await waitFor(() => expect(screen.getByText(t.manual) !== null).toBe(true));
    offer();
    expect(await screen.findByRole("button", { name: t.action }) !== null).toBe(true);
  });
}
it("running as the installed app shows the installed state without an offer", () => {
  const media = vi.spyOn(window, "matchMedia").mockImplementation((query: string) => ({ matches: query === "(display-mode: standalone)", media: query, onchange: null, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn() }) as MediaQueryList);
  try { mount("de"); expect(screen.getByText(catalogs.de.settings.installApp.installed) !== null).toBe(true); } finally { media.mockRestore(); }
});
