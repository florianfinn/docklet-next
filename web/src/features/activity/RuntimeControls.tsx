// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Original guarded command and notification consumer for issues #126 and #110.

import { HealthWaitControl, HealthWaitWarning } from "./HealthWaitControl";
import { DialogError } from "@/shared/components/dialog-command";
import type { DialogCommand } from "@/shared/components/use-dialog-command";
import { captureCommandFailure } from "@/shared/components/command-failure";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { isCancelledError } from "@tanstack/react-query";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import type { ActionRun } from "@/domain/model";
import { Button } from "@/shared/ui/button";
import { Input } from "@/shared/ui/input";
import { Checkbox } from "@/shared/ui/checkbox";
import { Label } from "@/shared/ui/label";
import { runtimePresentation, runtimeState } from "./runtime-presentation";
import { isActiveRun } from "./run-phase";
import { useRuntimeError } from "./use-runtime-error";

/** The acknowledgment records operator-controlled facts; the server rechecks authority. */
export function RuntimeControls({ run, feedback, statusBlock }: { run: ActionRun; feedback?: DialogCommand; statusBlock?: (cancel: ReactNode) => ReactNode }) {
  const adapter = useAdapter();
  const t = useTranslations("activity.runtime");
  const reportError = useRuntimeError();
  const [pending, setPending] = useState(false);
  const [reason, setReason] = useState("");
  const [acknowledged, setAcknowledged] = useState(false);
  const epoch = useRef(0);
  const host = run.hostId, id = run.id, runtime = run.outcomeState !== undefined;
  useEffect(() => {
    const current = epoch;
    const version = ++current.current;
    if (runtime && host) void adapter.getRuntimeRun?.(host, id).catch(() => undefined);
    return () => { if (current.current === version) ++current.current; };
  }, [adapter, host, id, runtime]);
  if (!runtime || !host) return statusBlock?.(null) ?? null;
  const state = runtimeState(run), evidence = runtimePresentation(run);
  const active = isActiveRun(run);
  const execute = async (action: () => Promise<unknown> | undefined) => {
    if (pending) return;
    const version = epoch.current;
    setPending(true);
    const perform = async () => {
      const failure = captureCommandFailure(adapter);
      try { await action(); }
      catch (error) { if ((epoch.current === version || failure.closed()) && !isCancelledError(error)) { if (!reportError(error, failure.error) && feedback) throw error; } }
      finally { if (epoch.current === version) setPending(false); }
    };
    if (feedback) await feedback.run(perform);
    else await perform();
  };
  const cancel = active && evidence?.canCancel && <Button size="sm" variant="outline" disabled={pending || run.cancelRequested} onClick={() => void execute(() => adapter.cancelRuntimeRun?.(host, id))}>{t(statusBlock ? "cancelFocus" : "cancel")}</Button>;
  // Runs are followed live; a manual read only helps while evidence is missing.
  const refresh = run.outcomeState === "unknown" || evidence?.permissionsUnavailable;
  return <>{statusBlock?.(cancel)}<section {...feedback?.bindings} className="flex min-w-0 flex-col gap-2 rounded-lg border p-3 text-xs has-[>div:empty:only-child]:hidden" aria-label={t("controls")}>
    {evidence?.permissionsUnavailable && <p>{t("permissionsUnavailable")}</p>}
    {state && ((state !== "busy" && state !== "cancellingConflict") || run.error !== t(`${state}Body`)) && <p role="status">{t(`${state}Body`)}</p>}
    {active && run.cancelRequested && state !== "cancelling" && <p>{t("cancellingBody")}</p>}
    {run.status === "cancelled" && <p>{t("cancelledBody")}</p>}
    {run.peerAudit && <p className="break-words">{run.peerAudit}</p>}
    {evidence?.releaseReason && <p className="break-words">{t("releaseReason", { reason: evidence.releaseReason })}</p>}
    {evidence?.lateResult && <p>{t("lateEvidence")}</p>}
    <HealthWaitWarning run={run} />
    <div className="flex flex-wrap gap-2 empty:hidden">
      {refresh && <Button size="sm" variant="outline" disabled={pending} onClick={() => void execute(() => adapter.getRuntimeRun?.(host, id))}>{t("refresh")}</Button>}
      {!statusBlock && cancel}
      <HealthWaitControl key={`${host}:${id}`} run={run} pending={pending} />
    </div>
    {state === "unknown" && active && evidence?.canRelease && <div className="flex flex-col gap-2">
      <Label htmlFor={`release-reason-${id}`}>{t("reason")}</Label>
      <Input id={`release-reason-${id}`} value={reason} maxLength={2048} onChange={(event) => setReason(event.target.value)} disabled={pending} />
      <Label className="items-start leading-relaxed"><Checkbox checked={acknowledged} onCheckedChange={(value) => setAcknowledged(value === true)} disabled={pending} />{t("acknowledge")}</Label>
      <Button size="sm" variant="outline" disabled={pending || !acknowledged || !reason.trim()} onClick={() => void execute(() => adapter.releaseRuntimeRun?.(host, id, { acknowledgeRisk: true, reason }))}>{t("release")}</Button>
    </div>}
    {feedback && <DialogError feedback={feedback} />}
  </section></>;
}
