// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original full-screen agent progress of the combined hub and agent update.

import { useEffect, useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { useCurrentUser, useHosts } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import { FLEET_CODE_KEYS, FLEET_OUTCOME_KEYS, FLEET_STATE_KEYS, FLEET_TARGET_OUTCOME_KEYS } from "@/data/wire-catalogue-self-update";
import { wireKey } from "@/data/wire-catalogue";
import type { FleetTarget } from "@/domain/fleet-update";
import type { Host } from "@/domain/model";
import { compareProductVersion } from "@/domain/product-version";
import { BrandLoader } from "@/shared/brand/BrandLoader";
import { BrandLogo } from "@/shared/brand/BrandLogo";
import { HostChip } from "@/shared/components/host-chip";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/shared/ui/dialog";
import { useHubUpdate } from "@/shared/components/hub-update/use-hub-update";
import { followFleet, useFollowedFleet } from "./fleet-follow";
import { useFleetProgress } from "./use-fleet-progress";

/** Version evidence per row: an update only for a reported version below the target, the target once updated, otherwise what the host reports. */
function VersionEvidence({ target, from, version }: { target: FleetTarget; from?: string; version: string }) {
  const t = useTranslations("settings.updates.fleet");
  if (target.state === "settled" && target.outcome === "healthy") return <ToneBadge tone="ok" className="h-5 px-2 font-mono">{version}</ToneBadge>;
  if (!from) return <span className="text-muted-foreground">{t("versionUnknown")}</span>;
  const below = (compareProductVersion(from, version) ?? 0) < 0;
  if ((target.state === "pending" || target.state === "reserved") && below) {
    return <span className="flex items-center gap-1.5 font-mono"><ToneBadge tone="gray" className="h-5 px-2">{from}</ToneBadge><span>→</span><ToneBadge tone="orange" className="h-5 px-2 font-semibold">{version}</ToneBadge></span>;
  }
  return <ToneBadge tone="gray" className="h-5 px-2 font-mono">{from}</ToneBadge>;
}

function TargetRow({ target, host, name, version }: { target: FleetTarget; host?: Host; name?: string; version: string }) {
  const all = useTranslations();
  const code = wireKey(FLEET_CODE_KEYS, target.code);
  // A skipped target carries the same outcome; the state already says so.
  const outcome = target.outcome && !(target.state === "skipped" && target.outcome === "skipped") ? target.outcome : undefined;
  return <li data-fleet-target={target.environmentId} data-state={target.state} className="flex flex-col gap-1 px-3 py-2 text-left">
    <span className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <span className="flex min-w-0 items-center gap-2 text-sm font-medium">{host ? <HostChip host={host} className="text-sm text-foreground" /> : <span>{target.environmentId}</span>}{name && <span className="text-xs font-normal text-muted-foreground">{name}</span>}</span>
      <span className="flex items-center gap-1.5 text-xs">
        <VersionEvidence target={target} from={host?.agentVersion} version={version} />
        <span className="text-muted-foreground">{all(FLEET_STATE_KEYS[target.state])}{outcome && <> · {all(FLEET_TARGET_OUTCOME_KEYS[outcome])}</>}</span>
      </span>
    </span>
    {code && <span className="text-xs text-muted-foreground">{all(code)}</span>}
  </li>;
}

/** Follows the agents of a combined update this tab started, after the hub update and its reload, until all are settled. */
export function FleetUpdateOverlay() {
  const adapter = useAdapter(), user = useCurrentUser(), progress = useFleetProgress(), hosts = useHosts();
  const followed = useFollowedFleet(progress.allowed ? user.data?.id : undefined);
  const { state: hubState, dismissed: hubDismissed } = useHubUpdate();
  const t = useTranslations("settings.updates.fleet"), all = useTranslations();
  const previousFocus = useRef<HTMLElement | null>(null);
  // The marker is bound to its administrator; identity events also fire for the same one after a reload, so they do not clear it.
  const status = progress.data, matching = !!followed && status?.fleetId === followed.fleetId;
  // The hub keeps one plan: a read of another plan, or of none, completed after following began means the followed one is gone.
  // Freshness follows request order, not the clock: only a read that completes after this view saw the marker counts;
  // a read already in flight at that moment may predate the start and is skipped too.
  // Each completed read changes dataUpdatedAt (whatever its value); counting changes orders reads without trusting the clock.
  const [reads, setReads] = useState({ at: progress.dataUpdatedAt, count: 0 });
  if (progress.dataUpdatedAt !== reads.at) setReads({ at: progress.dataUpdatedAt, count: reads.count + 1 });
  // A marker present at mount (after the reload) predates every read of this view; one set later may race a read in flight.
  const [initialFleet] = useState(followed?.fleetId);
  const [baseline, setBaseline] = useState<{ fleetId: string; count: number }>();
  if (followed && baseline?.fleetId !== followed.fleetId) setBaseline({ fleetId: followed.fleetId, count: reads.count + (progress.isFetching && followed.fleetId !== initialFleet ? 1 : 0) });
  const fresh = !!baseline && baseline.fleetId === followed?.fleetId && reads.count > baseline.count;
  const superseded = !!followed && fresh && progress.isSuccess && !progress.isFetching && !matching;
  useEffect(() => { if (superseded) followFleet(undefined); }, [superseded]);
  // The hub update screen owns the view until the hub is done and the page reloaded.
  const hubBusy = !!adapter.hubUpdateSession && hubState.phase !== "idle" && !hubDismissed;
  const visible = !!followed && !superseded && !hubBusy && !(matching && status?.phase === "hub");
  // Until the followed plan is read (a failed read after the hub restart included), keep reading it.
  const waiting = visible && !matching, refetch = progress.refetch;
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => { void refetch(); }, 3000);
    return () => clearInterval(timer);
  }, [waiting, refetch]);
  if (!visible) return null;
  const done = matching && !status!.active, version = matching ? status!.targetVersion ?? "" : "";
  const byId = new Map((hosts.data ?? []).map(h => [h.id, h]));
  const close = () => {
    const prior = previousFocus.current;
    const back = prior?.isConnected && prior !== document.body && !prior.matches(":disabled") ? prior : document.getElementById("main-content");
    followFleet(undefined);
    // The dialog unmounts without a close transition; return focus once it is gone.
    setTimeout(() => back?.focus(), 0);
  };
  return <Dialog open modal>
    <DialogContent aria-modal="true" showCloseButton={false} data-fleet-update-overlay="" className="inset-0 top-0 left-0 z-[110] h-svh w-screen max-w-none grid-cols-[minmax(0,1fr)] translate-x-0 translate-y-0 place-content-center justify-items-center overflow-y-auto rounded-none border-0 bg-background p-6 text-center sm:max-w-none" onOpenAutoFocus={() => { previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null; }} onEscapeKeyDown={event => event.preventDefault()} onPointerDownOutside={event => event.preventDefault()} onInteractOutside={event => event.preventDefault()}>
      {done ? <BrandLogo size={48} motion={false} /> : <BrandLoader size={48} />}
      <DialogTitle className="max-w-xl text-2xl">{!matching ? t("agentsLoading") : done ? all(FLEET_OUTCOME_KEYS[status!.outcome!]) : t("agentsRunning", { version })}</DialogTitle>
      <DialogDescription className="max-w-xl">{!matching ? t("agentsLoadingHelp") : done ? t("agentsDoneHelp", { version }) : t("agentsRunningHelp")}</DialogDescription>
      {matching && <ul aria-label={t("targets")} className="flex w-full max-w-xl flex-col divide-y rounded-lg border">
        {status!.hub && <TargetRow target={status!.hub} host={byId.get("0")} name={t("hub")} version={version} />}
        {(status!.agents ?? []).map(target => <TargetRow key={target.environmentId} target={target} host={byId.get(target.environmentId)} version={version} />)}
      </ul>}
      <Button variant={done ? "default" : "outline"} onClick={close}>{t(done ? "finish" : "background")}</Button>
    </DialogContent>
  </Dialog>;
}
