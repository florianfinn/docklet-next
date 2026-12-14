// Source: docklet-next/issues/863
// Revision: 241764dc7d651bd224bb700703295dd06344c4fd
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 B6.1 late-drift handoff through the production stack query and the real HTTP adapter.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { hardeningFixture } from "@/data/http/web-hardening.test-support";
import { useStack } from "@/data/queries";
import { queryKeys } from "@/data/query-keys";
import { ImageDriftController } from "@/shared/components/updates/image-drift";
import { renderWithApp } from "@/test/render";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { StackHeader } from "./StackHeader";

const ID = "0~project";
function Page() {
  const stack = useStack(ID);
  const client = useQueryClient();
  // A production-style detail refresh while a modal blocks pointer input elsewhere on the page.
  useEffect(() => {
    const refresh = () => void client.invalidateQueries({ queryKey: queryKeys.stack(ID) });
    window.addEventListener("test:refresh-stack", refresh);
    return () => window.removeEventListener("test:refresh-stack", refresh);
  }, [client]);
  return <>{stack.data && <StackHeader stack={stack.data} host={undefined} />}<ImageDriftController /></>;
}

/** The hub fixture with redeploy admitted; `drift` makes the project detail report a different running image for web. */
function fixture() {
  const f = hardeningFixture();
  f.inventory.state.hostIds = ["0"];
  const original = f.fetcher.getMockImplementation()!;
  const state = { drift: false };
  f.fetcher.mockImplementation(async (input, init) => {
    const url = new URL(String(input), "https://hub.example.com");
    const result = await original(input, init);
    if (url.pathname.endsWith("/capabilities")) {
      const body = await result.json();
      body.data.push({ operationId: "redeployStack", available: true, resourceRef: { kind: url.searchParams.get("kind") ?? "hub", id: url.searchParams.get("id") ?? "0" } });
      return Response.json(body, { headers: result.headers });
    }
    if (!state.drift || !result.ok || !/\/projects(\/project)?$/.test(url.pathname)) return result;
    // Like the hub, the project list and the plain detail carry the same stored service observation.
    const body = await result.json();
    const drifted = (row: Record<string, unknown>) => ({ ...row, updateInfo: { status: "up_to_date", hasUpdate: false, imageCount: 1, checkedImageCount: 0, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0,
      serviceUpdates: { web: { imageRef: "example:1.0.0", runningImageRefs: ["example:0.9.0"] } } } });
    body.data = Array.isArray(body.data) ? body.data.map(drifted) : drifted(body.data);
    return Response.json(body, { headers: result.headers });
  });
  return { ...f, drift: state };
}

it("B6.1 drift from a production detail refresh while the confirmation is open hands over to one drift dialog and sends no redeploy (closing verify V4)", async () => {
  const f = fixture();
  const view = renderWithApp(<Page />, f.adapter);
  try {
    const button = await screen.findByRole("button", { name: /^Pull & Redeploy$/ });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(button);
    const confirm = await screen.findByRole("alertdialog");
    // The detail refetch delivers the drift while the generic confirmation stays open.
    f.drift.drift = true;
    act(() => { window.dispatchEvent(new Event("test:refresh-stack")); });
    // The refreshed detail renders the header's drift notice for web.
    await waitFor(() => expect(document.body.textContent?.includes(`${catalogs.de.stacks.imageDrift.title}: web`)).toBe(true));
    await userEvent.click(within(confirm).getByRole("button", { name: /^Pull & Redeploy$/ }));
    const drift = () => screen.queryByRole("alertdialog", { name: catalogs.de.stacks.imageDrift.title });
    await waitFor(() => expect(drift() !== null).toBe(true));
    await waitFor(() => expect(drift()!.contains(document.activeElement)).toBe(true));
    expect([screen.getAllByRole("alertdialog").length, f.calls.filter((call) => call.startsWith("POST ") && call.endsWith("/redeploy")).length]).toEqual([1, 0]);
  } finally { view.unmount(); }
});
