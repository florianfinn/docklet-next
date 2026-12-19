// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 rendering proof for the agent detail through the hub proxy.

import { screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { setAppLocale } from "@/app/i18n/locale-store";
import StackPage from "@/features/stacks/detail/StackPage";
import { renderRoutes } from "@/test/render";
import { resourceFixture } from "./resources.test-support";
import produced from "./testdata/stack-root-project-hint";

const host = "example-agent";

afterEach(() => setAppLocale("de"));

function renderAgentStack(oldResponse = false) {
  const fixture = resourceFixture();
  fixture.state.hostIds = [host];
  const fetcher = fixture.fetcher.getMockImplementation()!;
  const detail = structuredClone(produced.detail);
  if (oldResponse) Reflect.deleteProperty(detail.data, "composeProjectHint");
  const headers = { "X-Docklet-Observed-At": "2026-12-18T12:00:00Z" };
  fixture.fetcher.mockImplementation(async (input) => {
    const { pathname } = new URL(String(input), "https://hub.example.com");
    if (pathname === `/api/environments/${host}/projects`) return Response.json(produced.list, { headers });
    if (pathname === `/api/environments/${host}/projects/project`) return Response.json(detail, { headers });
    return fetcher(input);
  });
  return renderRoutes([{ path: "/stacks/:stackId", element: <StackPage /> }], [`/stacks/${host}~project`], fixture.adapter);
}

it.each([
  ["en-US", "Containers in this Compose directory use the project name repo. Docklet uses example-root."],
  ["de", "Container in diesem Compose-Verzeichnis verwenden den Projektnamen repo. Docklet verwendet example-root."],
] as const)("B5.3 renders the proxied agent's project-name hint in %s", async (locale, expected) => {
  setAppLocale(locale);
  const view = renderAgentStack();
  try {
    await screen.findByRole("heading", { name: "example-root" });
    const hint = screen.queryByText((_, node) => node?.tagName === "P" && node.textContent?.startsWith(expected) === true);
    expect(hint?.textContent ?? "").toContain(expected);
    expect(hint?.textContent).toContain("name: example-root");
    expect(hint?.textContent).toContain("COMPOSE_PROJECT_NAME");
    expect(hint?.textContent).toContain(".env");
    // C-3: existing containers must be stopped under the observed name before the stack starts again.
    expect(hint?.textContent).toContain("docker compose -p repo down");
  } finally { view.unmount(); }
});

it("B5.3 omits the hint when an older agent sends no field", async () => {
  setAppLocale("en-US");
  const view = renderAgentStack(true);
  try {
    await screen.findByRole("heading", { name: "example-root" });
    expect(screen.queryByText(/Containers in this Compose directory/) === null).toBe(true);
    expect(screen.queryByText("name: example-root") === null).toBe(true);
  } finally { view.unmount(); }
});
