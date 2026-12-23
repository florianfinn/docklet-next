// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original full-screen agent progress of the combined hub and agent update. The version stays on the host line. A stored marker shows the loading screen while the reloaded tab reads its user; the loader cross-fades to the logo. The view opens without a fade and stays up while a reloaded tab still reads the plan in its hub phase; its rows wait for the host list, and a waiting host without a reported version shows only its target (#906).

import { useEffect, useRef } from "react";
import { useTranslations } from "use-intl";
import { useCurrentUser, useHosts } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import { FLEET_CODE_KEYS, FLEET_OUTCOME_KEYS, FLEET_STATE_KEYS, FLEET_TARGET_OUTCOME_KEYS } from "@/data/wire-catalogue-self-update";
import { wireKey } from "@/data/wire-catalogue";
import type { FleetTarget } from "@/domain/fleet-update";
import type { Host } from "@/domain/model";
import { compareProductVersion } from "@/domain/product-version";
import { BrandProgress } from "@/shared/brand/BrandProgress";
import { HostChip } from "@/shared/components/host-chip";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/shared/ui/dialog";
import { useHubUpdate } from "@/shared/components/hub-update/use-hub-update";
import { followFleet, useFollowedFleet, useHasFleetMarker } from "./fleet-follow";
import { useFleetProgress } from "./use-fleet-progress";

/** Version evidence per row: an update only for a reported version below the target, the target once updated, otherwise what the host reports. */
function VersionEvidence({ target, from, version }: { target: FleetTarget; from?: string; version: string }) {
  const t = useTranslations("settings.updates.fleet");
  if (target.state === "settled" && target.outcome === "healthy") return <ToneBadge tone="ok" className="h-5 px-2 font-mono">{version}</ToneBadge>;
  const waiting = target.state === "pending" || target.state === "reserved";
  // A waiting host without a reported version (an Edge agent still reconnecting after the hub restart) shows only its target.
  if (!from && waiting) return <span className="flex items-center gap-1.5 font-mono"><span>→</span><ToneBadge tone="orange" className="h-5 px-2 font-semibold">{version}</ToneBadge></span>;
  if (!from) return <span className="text-muted-foreground">{t("versionUnknown")}</span>;
  const below = (compareProductVersion(from, version) ?? 0) < 0;
  if (waiting && below) {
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
    {/* The version stays on the host line; the state text gets its own line and wraps there. */}
    <span className="flex items-center justify-between gap-3">
      <span className="flex min-w-0 items-center gap-2 text-sm font-medium">{host ? <HostChip host={host} className="text-sm text-foreground" /> : <span>{target.environmentId}</span>}{name && <span className="text-xs font-normal text-muted-foreground">{name}</span>}</span>
      <span className="flex shrink-0 items-center text-xs"><VersionEvidence target={target} from={host?.agentVersion} version={version} /></span>
    </span>
    <span className="text-xs text-muted-foreground">{all(FLEET_STATE_KEYS[target.state])}{outcome && <> · {all(FLEET_TARGET_OUTCOME_KEYS[outcome])}</>}</span>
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
  // The view never ends following on its own: whether a read predates the start cannot be told reliably.
  // A read without the followed plan only says so; the administrator closes the view, or the marker expires.
  // Any answer received so far counts, also when a later read failed and the last answer is still cached.
  const unreported = !!followed && !matching && status !== undefined;
  // The hub update screen owns the view until the hub is done and the page reloaded.
  const hubBusy = !!adapter.hubUpdateSession && hubState.phase !== "idle" && !hubDismissed;
  // Right after the reload from the hub update the user is not read yet; a stored marker keeps the loading screen up meanwhile.
  const booting = useHasFleetMarker() && !followed && user.isPending;
  // A plan still reported in its hub phase after the reload keeps the view; only a hub screen closed by the administrator hands it back.
  const visible = (!!followed || booting) && !hubBusy && !(matching && status?.phase === "hub" && hubDismissed);
  // Until the followed plan is read (a failed read after the hub restart included), keep reading it.
  const waiting = visible && !!followed && !matching, refetch = progress.refetch;
  useEffect(() => {
    if (!waiting) return;
    // A slow read is not cancelled by the next tick; its answer may be the one that reports the plan.
    const timer = setInterval(() => { void refetch({ cancelRefetch: false }); }, 3000);
    return () => clearInterval(timer);
  }, [waiting, refetch]);
  if (!visible) return null;
  // The plan rows wait for the host list too, so they never show bare host IDs without a version.
  const shown = matching && !hosts.isPending;
  const done = shown && !status!.active, version = shown ? status!.targetVersion ?? "" : "";
  // A reload can arrive before the plan leaves its hub phase; the text then matches the hub row.
  const running = status?.phase === "hub" ? "agentsHubFinishingHelp" : "agentsRunningHelp";
  const byId = new Map((hosts.data ?? []).map(h => [h.id, h]));
  const close = () => {
    const prior = previousFocus.current;
    const back = prior?.isConnected && prior !== document.body && !prior.matches(":disabled") ? prior : document.getElementById("main-content");
    followFleet(undefined);
    // The dialog unmounts without a close transition; return focus once it is gone.
    setTimeout(() => back?.focus(), 0);
  };
  // No enter fade: after the reload the view must cover the app's own loading screen from the first frame.
  return <Dialog open modal>
    <DialogContent aria-modal="true" showCloseButton={false} data-fleet-update-overlay="" style={{ animation: "none" }} className="inset-0 top-0 left-0 z-[110] h-svh w-screen max-w-none grid-cols-[minmax(0,1fr)] translate-x-0 translate-y-0 place-content-center justify-items-center overflow-y-auto rounded-none border-0 bg-background p-6 text-center sm:max-w-none" onOpenAutoFocus={() => { previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null; }} onEscapeKeyDown={event => event.preventDefault()} onPointerDownOutside={event => event.preventDefault()} onInteractOutside={event => event.preventDefault()}>
      <BrandProgress done={done} />
      <DialogTitle className="max-w-xl text-2xl">{!shown ? t("agentsLoading") : done ? all(FLEET_OUTCOME_KEYS[status!.outcome!]) : t("agentsRunning", { version })}</DialogTitle>
      <DialogDescription className="max-w-xl">{!shown ? t(unreported ? "agentsUnreportedHelp" : "agentsLoadingHelp") : done ? t("agentsDoneHelp", { version }) : t(running)}</DialogDescription>
      {shown && <ul aria-label={t("targets")} className="flex w-full max-w-xl flex-col divide-y rounded-lg border">
        {status!.hub && <TargetRow target={status!.hub} host={byId.get("0")} name={t("hub")} version={version} />}
        {(status!.agents ?? []).map(target => <TargetRow key={target.environmentId} target={target} host={byId.get(target.environmentId)} version={version} />)}
      </ul>}
      <Button variant={done ? "default" : "outline"} onClick={close}>{t(done ? "finish" : "background")}</Button>
    </DialogContent>
  </Dialog>;
}
