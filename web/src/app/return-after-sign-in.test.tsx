// Source: docklet-next/issues/483
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 tests for the return target after local sign-in.

import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Outlet, useLocation } from "react-router";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { AdapterOutcomeError } from "@/data/capability";
import type { CurrentUser } from "@/data/api";
import { queryKeys } from "@/data/query-keys";
import { renderRoutes } from "@/test/render";

import { AuthGate } from "./AuthGate";
import ProductLoginPage from "@/features/auth/login/ProductLoginPage";
import { returnTarget } from "@/features/auth/login/return-target";

afterEach(() => vi.restoreAllMocks());

const denied = () => new AdapterOutcomeError({ kind: "error", code: "http.error", status: 401 });

let client: QueryClient | undefined;
function Here() {
  const l = useLocation();
  const queryClient = useQueryClient();
  useEffect(() => { client = queryClient; }, [queryClient]);
  return <p data-testid="here">{l.pathname + l.search + l.hash}</p>;
}

/** Local mode: signed out until the form signs in; `user` is what the hub returns afterwards. */
function setup(start: string, user: Partial<CurrentUser> = {}, mode: "local" | "none" | "proxy" = "local") {
  const adapter = createDemoAdapter();
  let signedIn = false;
  const signed = { id: "u1", username: "admin", requiresPasswordChange: false, isAdmin: true, assignments: [], ...user } as CurrentUser;
  adapter.getAuthMode = vi.fn(async () => mode);
  adapter.getCurrentUser = vi.fn(async () => { if (!signedIn) throw denied(); return signed; });
  adapter.login = vi.fn(async () => { signedIn = true; return signed; });
  const rendered = renderRoutes([
    { path: "/login", element: <ProductLoginPage /> },
    { path: "/setup", element: <p data-testid="setup">setup</p> },
    { element: <AuthGate />, children: [{ element: <Outlet />, children: [{ path: "*", element: <Here /> }] }] },
  ], [start], adapter);
  return { ...rendered, adapter };
}

async function submit() {
  fireEvent.change(await screen.findByLabelText("Benutzername"), { target: { value: "admin" } });
  fireEvent.change(screen.getByLabelText("Passwort"), { target: { value: "secret" } });
  fireEvent.click(screen.getByRole("button", { name: "Anmelden" }));
}

describe("return after local sign-in (#483)", () => {
  it("B1.1 returns to the requested path with query and hash", async () => {
    const { router } = setup("/containers/h1~web?tab=logs#line-3");
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    await submit();
    expect((await screen.findByTestId("here")).textContent).toBe("/containers/h1~web?tab=logs#line-3");
  });

  it("B1.5 opening the sign-in page directly continues to the dashboard", async () => {
    const { router } = setup("/login");
    await submit();
    await waitFor(() => expect(router.state.location.pathname).toBe("/dashboard"));
  });

  it("B1.6 a simple user returns to the requested stack page", async () => {
    const { router } = setup("/stacks/s1?tab=logs", { isAdmin: false, assignments: [] });
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    await submit();
    expect((await screen.findByTestId("here")).textContent).toBe("/stacks/s1?tab=logs");
  });

  it("B1.6 a session that expires on a page returns there after signing in again", async () => {
    const { router, adapter } = setup("/dashboard");
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    await submit();
    await screen.findByTestId("here");
    await act(async () => { await router.navigate("/stacks/s1?tab=deployments"); });
    adapter.getCurrentUser = vi.fn(async () => { throw denied(); });
    // The HTTP adapter's identity reset clears the signed-in user when a read answers 401 (AdapterProvider).
    act(() => { client!.setQueryData(queryKeys.currentUser, null); window.dispatchEvent(new Event("docklet:unauthorized")); });
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    adapter.getCurrentUser = vi.fn(async () => ({ id: "u1", username: "admin", requiresPasswordChange: false, isAdmin: true, assignments: [] }) as CurrentUser);
    await submit();
    expect((await screen.findByTestId("here")).textContent).toBe("/stacks/s1?tab=deployments");
  });

  it("B1.2 a foreign target in router state falls back to the dashboard", async () => {
    const { router } = setup("/login");
    await act(async () => { await router.navigate("/login", { state: { from: "//example.com/x" } }); });
    await submit();
    await waitFor(() => expect(router.state.location.pathname).toBe("/dashboard"));
  });

  it("B1.2 a network path left after resolving dot segments falls back to the dashboard (S1-R1)", async () => {
    const { router } = setup("/login");
    await act(async () => { await router.navigate("/login", { state: { from: "/a/..//example.com/x" } }); });
    await submit();
    await waitFor(() => expect(router.state.location.pathname).toBe("/dashboard"));
  });

  it("B1.3 a sign-in target behind dot segments falls back to the dashboard", async () => {
    const { router } = setup("/login");
    await act(async () => { await router.navigate("/login", { state: { from: "/a/../login?x" } }); });
    await submit();
    await waitFor(() => expect(router.state.location.pathname).toBe("/dashboard"));
  });

  it("a pending password change still ends on setup", async () => {
    const { router } = setup("/containers/h1~web?tab=logs", { requiresPasswordChange: true });
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    await submit();
    expect(await screen.findByTestId("setup")).not.toBe(null);
  });
});

describe("returnTarget", () => {
  it.each([
    ["/containers/h1~web?tab=logs#x", "/containers/h1~web?tab=logs#x"],
    ["/stacks/s1", "/stacks/s1"],
    ["/", "/"],
  ])("keeps the in-app target %s", (value, expected) => expect(returnTarget(value)).toBe(expected));

  it.each([
    ["//example.com/x"], ["/\\example.com"], ["https://example.com/"], ["/x\u0000y"], ["/x\ny"], [""], ["dashboard"],
    ["/login"], ["/login/"], ["/login?next=/x"], ["/a/../login"], ["/./setup"], ["/setup"], ["/%2e%2e/login"],
    ["/a/..//example.com/x"], ["/LOGIN"], ["/%6cogin"], ["/SETUP"], ["/%73etup"], ["/%E0%A4%A"],
  ])("rejects %j", (value) => expect(returnTarget(value)).toBe("/dashboard"));

  it.each([[undefined], [null], [42], [{ pathname: "/x" }]])("rejects the non-string %j", (value) => expect(returnTarget(value)).toBe("/dashboard"));
});
