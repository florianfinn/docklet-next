// Source: docklet-next/issues/765
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original health wait skip consumer; #783 adapter-specific unavailable reason linked to the control.

import { useId, useState } from "react";
import { useTranslations } from "use-intl";
import { useHosts } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import type { ActionRun } from "@/domain/model";
import { Button } from "@/shared/ui/button";
import { Dialog, DialogContent, DialogTitle, DialogDescription } from "@/shared/ui/dialog";
import { DialogError } from "@/shared/components/dialog-command";
import { useDialogCommand } from "@/shared/components/use-dialog-command";
import { deployServicesOf } from "./deploy-services";
import { HEALTH_SKIP_REFUSALS, runtimePresentation } from "./runtime-presentation";
export function HealthWaitControl({ run, pending }: { run: ActionRun; pending: boolean }) {
  const t = useTranslations("activity.healthSkip");
  const adapter = useAdapter(), hosts = useHosts();
  const [open, setOpen] = useState(false), [sending, setSending] = useState(false);
  const hintId = useId();
  const feedback = useDialogCommand(open, `${run.hostId}:${run.id}`);
  const evidence = runtimePresentation(run);
  const active = run.status === "running" || run.status === "queued";
  const host = hosts.data?.find((row) => row.id === run.hostId);
  const version = host?.componentVersion?.agentContractVersion;
  const oldAgent = run.hostId !== "0" && version !== undefined && version < 30;
  // Only plain deploy/redeploy runs can skip; an update's health wait never offers the control.
  const waiting = (run.kind === "deploy" || run.kind === "redeploy") && deployServicesOf(run)?.services.rows.some((row) => row.health === "running");
  const eligible = active && evidence?.canCancel && (evidence.healthWaitSkippable || oldAgent && waiting);
  const unavailable = oldAgent || !adapter.skipRuntimeHealthWait;
  const send = async () => {
    if (!eligible || unavailable || sending || pending || run.cancelRequested) return;
    const current = feedback.checkpoint();
    setSending(true);
    try {
      await feedback.run(async () => {
        const result = await adapter.skipRuntimeHealthWait!(run.hostId!, run.id);
        if (!current()) return;
        if (result.result === "refused") feedback.reject(t(HEALTH_SKIP_REFUSALS[result.reason!]));
        else feedback.change(false, setOpen);
      });
    } finally { setSending(false); }
  };
  if (!eligible) return null;
  return <>
    <Button size="sm" variant="outline" disabled={pending || sending || run.cancelRequested || unavailable} aria-describedby={unavailable ? hintId : undefined} onClick={() => setOpen(true)}>{t("continue")}</Button>
    {unavailable && <p id={hintId}>{t(oldAgent ? "unsupportedAgent" : "unsupportedHere")}</p>}
    <Dialog open={open} onOpenChange={(value) => feedback.change(value, setOpen)}>
      <DialogContent {...feedback.bindings}>
        <DialogTitle>{t("continue")}</DialogTitle>
        <DialogDescription>{t("consequence")}</DialogDescription>
        <DialogError feedback={feedback} />
        <Button variant="outline" onClick={() => feedback.change(false, setOpen)}>{t("back")}</Button>
        <Button disabled={sending || pending || run.cancelRequested || unavailable} onClick={() => void send()}>{t("confirm")}</Button>
      </DialogContent>
    </Dialog>
  </>;
}

export function HealthWaitWarning({ run }: { run: ActionRun }) {
  const t = useTranslations("activity.healthSkip");
  const warning = runtimePresentation(run)?.healthWaitSkipped;
  if (!warning) return null;
  return <div role="status" className="break-words rounded-lg border p-3 text-xs">
    <p>{t("warning")}</p>
    {(["starting", "notRunningOrCompleted", "awaitingVerification"] as const).map((key) => warning[key].length > 0 && <p key={key}>{t(key, { services: warning[key].join(", ") })}</p>)}
  </div>;
}
