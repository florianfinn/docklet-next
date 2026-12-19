// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 decoder tests for the typed unreadable stack .env refusal.

import { describe, expect, it, vi } from "vitest";
import { AdapterOutcomeError } from "./capability";
import { createStackAuthoring } from "./http/stack-authoring";
import { createWorkspaceTransport, WorkspaceError } from "./http/workspace";
import { ProjectEnvUnreadableError, projectEnvUnreadable } from "./project-env-problem";

// The body of project.NewEnvUnreadableProblem (types/project/env_problem.go).
const producer = { status: 400, title: "Bad Request", detail: "Docklet cannot read .env in this stack.", code: "project.env-unreadable", file: ".env", uid: 1000, gid: 1001 };
const reply = (body: unknown) => vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify(body), { status: 400, headers: { "Content-Type": "application/problem+json" } }));
const capability = async (operationId: string, resourceRef: { kind: string; id: string }) => ({ operationId, resourceRef, available: true });

describe("unreadable stack .env refusal", () => {
  it("carries uid and gid from an editor save", async () => {
    const authoring = createStackAuthoring({ baseUrl: "/api", client: { fetch: reply(producer), token: async () => "t" }, capability, up: vi.fn(), labels: async () => [], changed: vi.fn(), unauthorized: vi.fn() });
    const error = await authoring.saveStackFiles("h1~p1", "services: {}\n", "").catch((e: unknown) => e);
    expect(error instanceof ProjectEnvUnreadableError).toBe(true);
    expect([(error as ProjectEnvUnreadableError).uid, (error as ProjectEnvUnreadableError).gid]).toEqual([1000, 1001]);
    expect((error as ProjectEnvUnreadableError).outcome).toEqual({ kind: "error", code: "project.env-unreadable", status: 400 });
  });

  it("carries uid and gid from a workspace apply", async () => {
    const transport = createWorkspaceTransport({ baseUrl: "/api", client: { fetch: reply(producer) as typeof fetch, token: async () => "t" }, capability });
    const error = await transport.update("stack", "h1~p1", "tree-one", [{ kind: "create-file", path: "/notes.txt", content: "x" }]).catch((e: unknown) => e);
    expect(error instanceof ProjectEnvUnreadableError).toBe(true);
    expect((error as ProjectEnvUnreadableError).uid).toBe(1000);
  });

  it.each([
    { ...producer, file: "/srv/example/.env" },
    { ...producer, file: "../side.env" },
    { ...producer, uid: -1 },
    { ...producer, gid: "1001" },
    { ...producer, code: "project.other" },
  ])("keeps the generic mapping for a body outside the contract (%#)", async (body) => {
    const authoring = createStackAuthoring({ baseUrl: "/api", client: { fetch: reply(body), token: async () => "t" }, capability, up: vi.fn(), labels: async () => [], changed: vi.fn(), unauthorized: vi.fn() });
    const saved = await authoring.saveStackFiles("h1~p1", "services: {}\n", "").catch((e: unknown) => e);
    expect(saved instanceof ProjectEnvUnreadableError).toBe(false);
    expect(saved instanceof AdapterOutcomeError).toBe(true);
    const transport = createWorkspaceTransport({ baseUrl: "/api", client: { fetch: reply(body) as typeof fetch, token: async () => "t" }, capability });
    const applied = await transport.update("stack", "h1~p1", "tree-one", [{ kind: "create-file", path: "/notes.txt", content: "x" }]).catch((e: unknown) => e);
    expect(applied instanceof WorkspaceError).toBe(true);
  });

  // M64 A8: a runtime refusal may name another file the stack needs (an env_file), stack-relative or bare.
  it("names an unreadable env_file from the runtime refusal", () => {
    const named = projectEnvUnreadable({ ...producer, file: "config/side.env" }, 409);
    expect(named instanceof ProjectEnvUnreadableError).toBe(true);
    expect(named?.file).toBe("config/side.env");
    expect(projectEnvUnreadable({ ...producer, file: "m64-side.env" }, 409)?.file).toBe("m64-side.env");
  });
});
