// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Original guarded command and notification consumer for issues #126 and #110; translated volume name clash for #224. M20 #264: request problems fall through to the command formatter. M64 #533: a stack action refused by an unreadable .env names it.

import { operationReasonKey } from "@/data/operation-reason";
import { useCallback } from "react";
import { toast } from "sonner";
import { useTranslations } from "use-intl";
import { AdapterOutcomeError } from "@/data/capability";
import { ProjectEnvUnreadableError } from "@/data/project-env-problem";
import { VOLUME_COPY_KEYS } from "@/data/wire-catalogue-backup";
import { REQUEST_CODE_KEYS } from "@/data/wire-catalogue-errors";
import type { CommandFailure } from "@/shared/components/command-failure";
import { openActivity } from "./activity-store";

export function useRuntimeError() {
  const t = useTranslations("activity.runtime");
  const operation = useTranslations("containers.operationReasons");
  return useCallback((error: unknown, report: CommandFailure["error"] = toast.error): boolean => {
    if (!(error instanceof AdapterOutcomeError)) return false;
    if (error instanceof ProjectEnvUnreadableError) { report(t("envUnreadable", { uid: error.uid, gid: error.gid, file: error.file })); return true; }
    const outcome = error.outcome;
    const code = outcome.kind === "conflict" || outcome.kind === "error" ? outcome.code : outcome.kind === "not-available" ? outcome.reasonCode : "unavailable";
    // Request problems and refused volume copies have their own catalogue text in the command formatter.
    if (Object.hasOwn(REQUEST_CODE_KEYS, code) || Object.hasOwn(VOLUME_COPY_KEYS, code)) return false;
    // A named blocking stack has its own text in the command formatter.
    if (outcome.kind === "error" && outcome.code === "runtime.target-unavailable" && outcome.blocker) return false;
    const specific = operationReasonKey(code);
    if (specific) { report(operation(specific)); return true; }
    const id = outcome.kind === "conflict" ? outcome.activeRunId : undefined;
    const action = id ? { label: t("openRun"), onClick: () => openActivity(id) } : undefined;
    // Busy and cancelling refusals: a short title with the explaining sentence once below it.
    const refusal = code === "run.busy" ? "busy" : code === "run.cancelling" ? "cancellingConflict" : undefined;
    if (refusal) { report(t(refusal), { action, description: t(`${refusal}Body`) }); return true; }
    const key = code === "run.request-mismatch" ? "mismatch" :
      code === "runtime.admission-unknown" ? "ambiguous" : code === "runtime.parent-unresolved" ? "parentUnresolved" :
      code === "runtime.target-removed" ? "targetRemoved" : code === "runtime.target-changed" ? "targetChanged" :
      code === "runtime.permissions-unavailable" ? "permissionsUnavailable" : code === "runtime.pre-admission" ? "preAdmission" :
      code === "volume.exists" ? "volumeExists" : code === "runtime.release-invalid" ? "releaseInvalid" : outcome.kind === "error" && outcome.status === 401 ? "signIn" :
      outcome.kind === "error" && outcome.status === 403 ? "denied" : "requestFailed";
    report(t(key), { action });
    return true;
  }, [t, operation]);
}
