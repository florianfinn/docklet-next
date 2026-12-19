// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 decoder for the unreadable lifecycle input detail.

import type { components } from "@/api/generated/schema";
import { AdapterOutcomeError } from "./capability";

export type LifecycleUnreadable = components["schemas"]["ImageUnreadable"];

/** update.snapshot-unavailable naming the input Docklet could not read. */
export class LifecycleUnreadableError extends AdapterOutcomeError {
  readonly unreadable: LifecycleUnreadable;
  constructor(unreadable: LifecycleUnreadable, status?: number) {
    super({ kind: "error", code: "update.snapshot-unavailable", status });
    this.unreadable = unreadable;
  }
}

const KINDS: readonly LifecycleUnreadable["kind"][] = ["projects-directory", "beside-stack", "recorded-input"];
// Mirrors imageDTO.SafeRuntimeFile: a relative path of plain segments.
const safeFile = (value: string) => value.length <= 255 && !/[\\:\p{Cc}]/u.test(value) && value.split("/").every((part) => part !== "" && part !== "." && part !== "..");

/** The typed refusal from a failed body's error object, or undefined for any other body. */
export function lifecycleUnreadable(code: unknown, detail: unknown, status?: number): LifecycleUnreadableError | undefined {
  if (code !== "update.snapshot-unavailable" || detail === null || typeof detail !== "object" || Array.isArray(detail)) return undefined;
  const value = detail as { kind?: unknown; file?: unknown };
  const kind = KINDS.find((candidate) => candidate === value.kind);
  if (!kind) return undefined;
  const file = typeof value.file === "string" && kind !== "projects-directory" && safeFile(value.file) ? value.file : undefined;
  return new LifecycleUnreadableError(file ? { kind, file } : { kind }, status);
}
