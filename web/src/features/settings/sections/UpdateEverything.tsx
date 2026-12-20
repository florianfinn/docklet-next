// Source: docklet-next/issues/682
// Revision: 99c1b0b8c4dfe56182c72749e092b08202436fa5
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original combined update web control and progress; a started update is followed full-screen; the confirmation lists each host with its colour and version jump; a current hub offers it only for agents its admission preview names (#797); the offer is a highlighted card above the host cards.

import { useEffect, useRef, useState } from "react";
import { keepPreviousData, useQueries, useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { useCurrentUser, useHosts } from "@/data/queries";
import { identityLifetime } from "@/data/identity-lifetime";
import { selfUpdateQueryKey, useSelfUpdateCheck } from "@/shared/components/updates/use-self-update-check";
import { useFleetProgress } from "@/shared/components/updates/use-fleet-progress";
import { followFleet } from "@/shared/components/updates/fleet-follow";
import { FleetProgressCard } from "@/shared/components/updates/fleet-progress";
import { useImageError } from "@/features/images/use-image-error";
import { QueryError } from "@/shared/components/page";
import { HostChip } from "@/shared/components/host-chip";
import { ToneBadge } from "@/shared/components/tone";
import type { Host } from "@/domain/model";
import { sameProductVersion, type SelfUpdateCheck } from "@/domain/self-update";
import { compareProductVersion } from "@/domain/product-version";
import { Button } from "@/shared/ui/button";
import { AlertDialog, AlertDialogContent, AlertDialogTitle, AlertDialogDescription, AlertDialogHeader, AlertDialogFooter, AlertDialogCancel, AlertDialogAction } from "@/shared/ui/alert-dialog";

const dismissedPlans = new WeakMap<object, { version: number; fleetId: string }>();

export function UpdateEverything() {
  const adapter = useAdapter(), user = useCurrentUser(), hosts = useHosts(), cap = useCapability("selfUpdate", { kind: "hub", id: "0" });
  const progress = useFleetProgress(), { query: hub } = useSelfUpdateCheck("0", { enabled: progress.allowed && cap.available });
  const agents = (hosts.data ?? []).filter(h => h.id !== "0");
  const checks = useQueries({ queries: agents.map(host => ({ queryKey: selfUpdateQueryKey(host.id, host), queryFn: () => adapter.getSelfUpdate(host.id), enabled: progress.allowed && cap.available })) });
  const t = useTranslations("settings.updates.fleet"), single = useTranslations("settings.updates.selfUpdate"), errorText = useImageError();
  const [confirmation, setConfirmation] = useState<{ version: string; hub: boolean }>();
  const [busy, setBusy] = useState(false), [error, setError] = useState<unknown>(), [dismissed, setDismissed] = useState<string | undefined>(() => { const saved = dismissedPlans.get(adapter.subscribeChanges); return saved?.version === progress.version ? saved.fleetId : undefined; });
  const submitting = useRef(false);
  useEffect(() => identityLifetime(adapter).listen(() => { setConfirmation(undefined); setError(undefined); setDismissed(undefined); dismissedPlans.delete(adapter.subscribeChanges); setBusy(false); submitting.current = false; }), [adapter]);
  // The preview is read only once every agent answered; the plan itself re-reads each agent when it runs.
  const agentsRead = hosts.isSuccess && checks.every(q => q.isSuccess || q.isError);
  const state = hub.isSuccess ? hub.data?.eligibility.state : undefined;
  const planned = state === "available" ? hub.data?.eligibility.candidate?.version : state === "current" ? hub.data?.version : undefined;
  // An open confirmation previews exactly the version it submits.
  const previewed = confirmation?.version ?? planned;
  const rows = previewed ? agents.map((host, i) => ({ host, version: checks[i]?.data?.version, status: tooOld(host, previewStatus(checks[i]?.isSuccess ? checks[i]!.data : undefined, previewed)) })) : [];
  // A current hub offers the action only for an agent whose own check reports an available update, that is not known to be too old,
  // and that the hub's admission preview also names (it probes contract compatibility, which the agent check does not).
  // This stays narrower than the hub's admission and than the confirmation, which also shows busy or behind agents the run will try.
  const offered = state === "current" ? agents.flatMap((host, i) => host.status !== "update-required" && checks[i]?.isSuccess && checks[i]!.data?.eligibility.state === "available" ? [{ host, at: checks[i]!.dataUpdatedAt }] : []) : [];
  const candidates = offered.map(c => c.host.id);
  // Each candidate observation (registration and check read) gets its own preview read; until it answers (also while paused offline) the previous answer only keeps the button, disabled.
  const admission = useQuery({ queryKey: ["fleet-preview", planned, offered.map(c => [selfUpdateQueryKey(c.host.id, c.host), c.at])], queryFn: () => adapter.getFleetPreview(), enabled: progress.allowed && cap.available && candidates.length > 0, staleTime: 0, placeholderData: keepPreviousData });
  const admitted = admission.isSuccess && sameProductVersion(admission.data.targetVersion, planned) && candidates.some(id => (admission.data.below ?? []).includes(id));
  const target = state === "available" || admitted ? planned : undefined;
  // A changed hub target or phase needs a fresh confirmation.
  if (confirmation && (confirmation.version !== target || confirmation.hub !== (state === "available"))) setConfirmation(undefined);
  const disabled = busy || !agentsRead || !cap.available || !hub.isSuccess || hub.isFetching || state === "current" && (admission.isPlaceholderData || admission.fetchStatus !== "idle") || !progress.isSuccess || progress.data?.active === true || !!hub.data?.operation && hub.data.operation.phase !== "settled";
  const submit = async () => {
    if (!confirmation || submitting.current || disabled) return;
    const owner = identityLifetime(adapter).version(), version = confirmation.version;
    submitting.current = true; setBusy(true); setError(undefined); setConfirmation(undefined);
    try { const row = await adapter.updateEverything(version); if (owner === identityLifetime(adapter).version()) { followFleet(user.data?.id ? { fleetId: row.fleetId, principalId: user.data.id } : undefined); await progress.refetch(); } }
    // A failed or ambiguous start may still have admitted a plan: read progress once more.
    catch (e) { if (owner === identityLifetime(adapter).version()) { setError(e); void progress.refetch(); } }
    finally { if (owner === identityLifetime(adapter).version()) { submitting.current = false; setBusy(false); } }
  };
  // The fleet action leads the per-host cards as a highlighted card of the same shape.
  return <div className="flex flex-col gap-3 empty:hidden">
    {progress.allowed && target && <div data-slot="fleet-update-offer" className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-primary/40 bg-primary/5 p-4">
      <div className="flex min-w-0 flex-col gap-1"><p className="flex flex-wrap items-center gap-2 font-semibold">{t("title")}<ToneBadge tone="orange" className="h-5 px-2 font-mono text-xs">{target}</ToneBadge></p><p className="text-sm text-muted-foreground">{t(state === "available" ? "offerHub" : "offerAgents", { version: target })}</p></div>
      <Button type="button" disabled={disabled} onClick={() => setConfirmation({ version: target, hub: state === "available" })}>{t("title")}</Button>
    </div>}
    {error !== undefined && <p role="alert">{errorText(error)}</p>}
    {progress.allowed && progress.isError && <QueryError error={progress.error} onRetry={() => void progress.refetch()} />}
    {progress.data?.fleetId && (progress.data.active || dismissed !== progress.data.fleetId) && <FleetProgressCard status={progress.data} hosts={hosts.data} dismiss={() => { const fleetId = progress.data!.fleetId!; dismissedPlans.set(adapter.subscribeChanges, { version: progress.version, fleetId }); setDismissed(fleetId); }} />}
    <AlertDialog open={!!confirmation} onOpenChange={open => { if (!open) setConfirmation(undefined); }}>
      <AlertDialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto"><AlertDialogHeader><AlertDialogTitle>{t("title")}</AlertDialogTitle><AlertDialogDescription>{confirmation && t(confirmation.hub ? "confirmHub" : "confirmCurrent", { version: confirmation.version })}</AlertDialogDescription></AlertDialogHeader>
        {confirmation && <ul aria-label={t("targets")} className="flex flex-col divide-y rounded-lg border">
          {confirmation.hub && <TargetRow host={hosts.data?.find(h => h.id === "0")} name={t("hub")} from={hub.data?.version} to={confirmation.version} status="update" />}
          {[...rows].sort((a, b) => Number(a.status !== "update") - Number(b.status !== "update")).map(row => <TargetRow key={row.host.id} host={row.host} from={row.version} to={confirmation.version} status={row.status} />)}
        </ul>}
        {confirmation && <p className="text-xs text-muted-foreground">{t("skipNote")}</p>}
        <div className="flex flex-col gap-1.5 rounded-lg bg-muted/40 p-3 text-xs text-muted-foreground"><p>{single("noRollback")}</p><p>{single("backupAdvice")} <Link className="font-medium text-foreground underline" to="/hub-backups">{single("backupLink")}</Link></p></div>
        <AlertDialogFooter><AlertDialogCancel>{single("cancel")}</AlertDialogCancel><AlertDialogAction disabled={disabled} onClick={() => void submit()}>{single("confirm")}</AlertDialogAction></AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>;
}

type PreviewStatus = "update" | "current" | "skip" | "unknown";
/** Mirrors the fleet worker: below the target updates (a busy agent is retried), at or above it stays, a local refusal is skipped. */
function previewStatus(check: SelfUpdateCheck | undefined, target: string): PreviewStatus {
  const order = check ? compareProductVersion(check.version, target) : undefined;
  if (order === undefined) return "unknown";
  if (order >= 0) return "current";
  const { state, code } = check!.eligibility;
  if (state === "unavailable" || state === "not-eligible" && code !== "host.busy" && code !== "update.requires-hub-update") return "skip";
  return "update";
}

/** The fleet worker skips an agent below the minimum contract before comparing versions or reading its eligibility. */
const tooOld = (host: Host, status: PreviewStatus): PreviewStatus => host.status === "update-required" && status !== "unknown" ? "skip" : status;

/** One host of the confirmation with its colour and expected version change. */
function TargetRow({ host, name, from, to, status }: { host?: Host; name?: string; from?: string; to: string; status: PreviewStatus }) {
  const t = useTranslations("settings.updates.fleet");
  return <li data-status={status} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-3 py-2">
    <span className="flex min-w-0 items-center gap-2 text-sm font-medium">{host ? <HostChip host={host} className="text-sm text-foreground" /> : null}{name && <span className="text-xs font-normal text-muted-foreground">{name}</span>}</span>
    {status === "update" ? <span className="flex items-center gap-1.5 font-mono text-xs"><ToneBadge tone="gray" className="h-5 px-2">{from ?? "?"}</ToneBadge><span>→</span><ToneBadge tone="orange" className="h-5 px-2 font-semibold">{to}</ToneBadge></span>
      : <span className="flex items-center gap-1.5 text-xs text-muted-foreground">{from && status !== "unknown" && <ToneBadge tone="gray" className="h-5 px-2 font-mono">{from}</ToneBadge>}{t(status === "current" ? "rowCurrent" : status === "skip" ? "rowSkip" : "rowUnknown")}</span>}
  </li>;
}
