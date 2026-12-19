// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 decoder for the typed unreadable stack .env refusal.

import type { components } from "@/api/generated/schema";
import { AdapterOutcomeError } from "./capability";

type Problem = components["schemas"]["ProjectEnvUnreadableProblem"];

/** A stack write or action refused because Docklet (uid, gid) cannot read a file the stack needs (its .env or an env_file). */
export class ProjectEnvUnreadableError extends AdapterOutcomeError {
  readonly uid: number;
  readonly gid: number;
  readonly file: string;
  constructor(uid: number, gid: number, status = 400, file = ".env") {
    super({ kind: "error", code: "project.env-unreadable" satisfies Problem["code"], status });
    this.uid = uid;
    this.gid = gid;
    this.file = file;
  }
}

// Stack-relative or bare file names only (the server's SafeRuntimeFile rule); never a host path.
const safeFile = (value: unknown): value is string => typeof value === "string" && value.length > 0 && value.length <= 255 && !/[\\:\p{Cc}]/u.test(value) && value.split("/").every((part) => part !== "" && part !== "." && part !== "..");

const identity = (value: unknown): value is number => typeof value === "number" && Number.isSafeInteger(value) && value >= 0;

/** The typed refusal from a failed response body, or undefined for any other body. */
export function projectEnvUnreadable(body: unknown, status: number): ProjectEnvUnreadableError | undefined {
  if (body === null || typeof body !== "object" || Array.isArray(body)) return undefined;
  const value = body as Partial<Record<keyof Problem, unknown>>;
  if (value.code !== "project.env-unreadable" || !safeFile(value.file) || !identity(value.uid) || !identity(value.gid)) return undefined;
  return new ProjectEnvUnreadableError(value.uid, value.gid, status, value.file);
}
