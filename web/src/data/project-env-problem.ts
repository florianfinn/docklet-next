// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 decoder for the typed unreadable stack .env refusal.

import type { components } from "@/api/generated/schema";
import { AdapterOutcomeError } from "./capability";

type Problem = components["schemas"]["ProjectEnvUnreadableProblem"];

/** A stack write or down refused because Docklet (uid, gid) cannot read the stack .env. */
export class ProjectEnvUnreadableError extends AdapterOutcomeError {
  readonly uid: number;
  readonly gid: number;
  constructor(uid: number, gid: number, status = 400) {
    super({ kind: "error", code: "project.env-unreadable" satisfies Problem["code"], status });
    this.uid = uid;
    this.gid = gid;
  }
}

const identity = (value: unknown): value is number => typeof value === "number" && Number.isSafeInteger(value) && value >= 0;

/** The typed refusal from a failed response body, or undefined for any other body. */
export function projectEnvUnreadable(body: unknown, status: number): ProjectEnvUnreadableError | undefined {
  if (body === null || typeof body !== "object" || Array.isArray(body)) return undefined;
  const value = body as Partial<Record<keyof Problem, unknown>>;
  if (value.code !== "project.env-unreadable" || value.file !== ".env" || !identity(value.uid) || !identity(value.gid)) return undefined;
  return new ProjectEnvUnreadableError(value.uid, value.gid, status);
}
