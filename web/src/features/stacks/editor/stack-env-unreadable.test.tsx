// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 unreadable .env refusal through the HTTP decoder and the stack editor.

import { EditorView } from "@codemirror/view";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import type { DockletAdapter } from "@/data/adapter";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import { createStackAuthoring } from "@/data/http/stack-authoring";
import { renderRoutes } from "@/test/render";
import StackPage from "../detail/StackPage";

const toastError = vi.hoisted(() => vi.fn());
vi.mock("sonner", async (load) => {
  const actual = await load<typeof import("sonner")>();
  return { ...actual, toast: Object.assign(actual.toast, { error: toastError }) };
});
afterEach(() => { simulationStore.reset(); localStorage.clear(); setAppLocale("de"); toastError.mockReset(); });

// BE2.4: the body of project.NewEnvUnreadableProblem reaches the editor save error with uid and gid.
it.each([
  ["en-US", "Docklet (uid 1000, gid 1001) cannot read .env in this stack. Fix its permissions or set PUID/PGID."],
  ["de", "Docklet (UID 1000, GID 1001) kann die .env dieses Stacks nicht lesen. Korrigiere ihre Berechtigungen oder setze PUID/PGID."],
] as const)("names the unreadable .env and the runtime identity on save (%s)", async (locale, text) => {
  setAppLocale(locale);
  simulationStore.set((s) => ({ ...s, latency: "instant", live: false }));
  const base = createDemoAdapter();
  const getCapability: DockletAdapter["getCapability"] = async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true });
  const body = { status: 400, title: "Bad Request", detail: "Docklet cannot read .env in this stack.", code: "project.env-unreadable", file: ".env", uid: 1000, gid: 1001 };
  const fetch = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify(body), { status: 400, headers: { "Content-Type": "application/problem+json" } }));
  const authoring = createStackAuthoring({ baseUrl: "/api", client: { fetch, token: async () => "example" }, capability: getCapability, up: vi.fn(async () => "run"), labels: async () => [], changed: vi.fn(), unauthorized: vi.fn() });
  renderRoutes([{ path: "/stacks/:stackId", element: <StackPage /> }], ["/stacks/media?tab=editor"], { ...base, kind: "http", getStack: async (id) => ({ ...await base.getStack(id), id: "atlas~media" }), getCapability, saveStackFiles: authoring.saveStackFiles });
  const editor = await screen.findByRole("textbox", { name: locale === "de" ? "Inhalt von compose.yaml" : "Content of compose.yaml" });
  const view = EditorView.findFromDOM(editor)!;
  const draft = `${view.state.doc.toString()}\n# retained draft`;
  await act(async () => { view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: draft } }); });
  const save = screen.getByRole("button", { name: locale === "de" ? "Speichern" : "Save" });
  await waitFor(() => expect(save.hasAttribute("disabled")).toBe(false));
  await userEvent.click(save);
  await waitFor(() => expect(toastError).toHaveBeenCalledOnce());
  expect(toastError).toHaveBeenCalledWith(text);
  expect(view.state.doc.toString()).toBe(draft);
});
