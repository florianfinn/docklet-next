// Source: docklet-next/issues/886
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original coverage of the operator-edited hub URL across route switches.

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { tailnetFixture } from "@/features/connections/tailnet.test-support";
import { renderRoutes } from "@/test/render";
import OnboardingPage from "./OnboardingPage";
import { onboardingStore } from "./onboarding-store";

beforeEach(() => { setAppLocale("en-US"); onboardingStore.set(null); });
afterEach(() => { setAppLocale("de"); onboardingStore.set(null); });

const lan = "http://192.0.2.10:3552";
const domain = "https://hub.example.com";
const edited = "http://192.0.2.77:3552";
const field = () => screen.getByLabelText("Hub address for the Edge agent") as HTMLInputElement;
const choose = async (name: RegExp) => { await userEvent.click(screen.getByRole("radio", { name })); };
const type = async (value: string) => { await userEvent.clear(field()); if (value) await userEvent.type(field(), value); };

async function start() {
  const f = tailnetFixture();
  const answer = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init) => {
    if (!String(input).endsWith("/hub/discovery")) return answer(input, init);
    const candidates = [{ id: "domain", url: domain, kind: "domain", source: "configured", reach: "unknown" }, { id: "lan", url: lan, kind: "ip", source: "configured", reach: "unknown" }];
    return new Response(JSON.stringify({ success: true, data: { detectedAt: "2026-11-22T12:00:00Z", agentImage: "registry.example.com/docklet/agent:1.2.3", candidates } }), { headers: { "Content-Type": "application/json" } });
  });
  renderRoutes([{ path: "/hosts/new", element: <OnboardingPage /> }], ["/hosts/new"], f.adapter);
  await userEvent.type(await screen.findByLabelText("Host name in Docklet"), "New agent");
  await waitFor(() => expect((screen.getByRole("radio", { name: /Tailscale Private/ }) as HTMLButtonElement).disabled).toBe(false));
}

it("restores an edited hub URL after Tailscale and keeps it between LAN and domain", async () => {
  await start();
  await type(edited);
  await choose(/Tailscale Private/);
  expect(screen.queryByLabelText("Hub address for the Edge agent") === null).toBe(true);
  await choose(/^LAN address/);
  expect(field().value).toBe(edited);
  await choose(/Public domain/);
  expect(field().value).toBe(edited);
  await choose(/^LAN address/);
  expect(field().value).toBe(edited);
});

it("lets an unedited hub URL follow the route's candidate, also after picking a candidate", async () => {
  await start();
  await choose(/Public domain/);
  expect(field().value).toBe(domain);
  await choose(/Tailscale Private/);
  await choose(/^LAN address/);
  expect(field().value).toBe(lan);
  await type(edited);
  await userEvent.click(screen.getByRole("button", { name: /^http:\/\/192\.0\.2\.10:3552/ }));
  await choose(/Public domain/);
  expect(field().value).toBe(domain);
});

it("keeps the edit in the stored draft across the steps", async () => {
  await start();
  await type(edited);
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(screen.queryByLabelText("Host name in Docklet") === null).toBe(true));
  await userEvent.click(screen.getByRole("button", { name: "Back" }));
  await screen.findByLabelText("Host name in Docklet");
  await choose(/Tailscale Private/);
  await choose(/^LAN address/);
  expect(field().value).toBe(edited);
});

it("restores the edit when the connection type changes after Tailscale", async () => {
  await start();
  await type(edited);
  await choose(/Tailscale Private/);
  await choose(/Direct/);
  await choose(/Edge/);
  expect(field().value).toBe(edited);
});

it("keeps an invalid edit visible with the field error, without blocking the Tailscale route", async () => {
  await start();
  await type("not-a-url");
  await choose(/Tailscale Private/);
  await choose(/Public domain/);
  expect(field().value).toBe("not-a-url");
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  expect(field().getAttribute("aria-invalid")).toBe("true");
  await choose(/Tailscale Private/);
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(screen.queryByLabelText("Host name in Docklet") === null).toBe(true));
});
