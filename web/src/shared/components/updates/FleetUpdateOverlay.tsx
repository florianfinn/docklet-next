// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original full-screen agent progress of the combined hub and agent update.

import { useTranslations } from "use-intl";
import { useHosts } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import { FLEET_CODE_KEYS, FLEET_OUTCOME_KEYS, FLEET_STATE_KEYS, FLEET_TARGET_OUTCOME_KEYS } from "@/data/wire-catalogue-self-update";
import { wireKey } from "@/data/wire-catalogue";
import type { FleetTarget } from "@/domain/fleet-update";
import type { Host } from "@/domain/model";
import { BrandLoader } from "@/shared/brand/BrandLoader";
import { BrandLogo } from "@/shared/brand/BrandLogo";
import { HostChip } from "@/shared/components/host-chip";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/shared/ui/dialog";
import { useHubUpdate } from "@/shared/components/hub-update/use-hub-update";
import { followFleet, useFollowedFleet } from "./fleet-follow";
import { useFleetProgress } from "./use-fleet-progress";

function TargetRow({ target, host, name, version }: { target: FleetTarget; host?: Host; name?: string; version: string }) {
  const all = useTranslations();
  const code = wireKey(FLEET_CODE_KEYS, target.code);
  // A skipped target carries the same outcome; the state already says so.
  const outcome = target.outcome && !(target.state === "skipped" && target.outcome === "skipped") ? target.outcome : undefined;
  const from = host?.agentVersion, moving = target.state === "pending" || target.state === "reserved";
  return <li data-fleet-target={target.environmentId} data-state={target.state} className="flex flex-col gap-1 px-3 py-2 text-left">
    <span className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <span className="flex min-w-0 items-center gap-2 text-sm font-medium">{host ? <HostChip host={host} className="text-sm text-foreground" /> : <span>{target.environmentId}</span>}{name && <span className="text-xs font-normal text-muted-foreground">{name}</span>}</span>
      <span className="flex items-center gap-1.5 text-xs">
        {moving && from && from !== version ? <span className="flex items-center gap-1.5 font-mono"><ToneBadge tone="gray" className="h-5 px-2">{from}</ToneBadge><span>→</span><ToneBadge tone="orange" className="h-5 px-2 font-semibold">{version}</ToneBadge></span> : null}
        <span className="text-muted-foreground">{all(FLEET_STATE_KEYS[target.state])}{outcome && <> · {all(FLEET_TARGET_OUTCOME_KEYS[outcome])}</>}</span>
      </span>
    </span>
    {code && <span className="text-xs text-muted-foreground">{all(code)}</span>}
  </li>;
}

/** Follows the agents of a combined update this tab started, after the hub update and its reload, until all are settled. */
export function FleetUpdateOverlay() {
  const adapter = useAdapter(), followed = useFollowedFleet(), progress = useFleetProgress(), hosts = useHosts();
  const { state: hubState, dismissed: hubDismissed } = useHubUpdate();
  const t = useTranslations("settings.updates.fleet"), all = useTranslations();
  const status = progress.data;
  // The hub update screen owns the view until the hub is done and the page reloaded.
  const hubBusy = !!adapter.hubUpdateSession && hubState.phase !== "idle" && !hubDismissed;
  if (!followed || !status?.fleetId || status.fleetId !== followed || hubBusy || status.phase === "hub") return null;
  const done = !status.active, version = status.targetVersion ?? "";
  const byId = new Map((hosts.data ?? []).map(h => [h.id, h]));
  return <Dialog open modal>
    <DialogContent aria-modal="true" showCloseButton={false} data-fleet-update-overlay="" className="inset-0 top-0 left-0 z-[110] h-svh w-screen max-w-none grid-cols-[minmax(0,1fr)] translate-x-0 translate-y-0 place-content-center justify-items-center overflow-y-auto rounded-none border-0 bg-background p-6 text-center sm:max-w-none" onEscapeKeyDown={event => event.preventDefault()} onPointerDownOutside={event => event.preventDefault()} onInteractOutside={event => event.preventDefault()}>
      {done ? <BrandLogo size={48} motion={false} /> : <BrandLoader size={48} />}
      <DialogTitle className="max-w-xl text-2xl">{done ? all(FLEET_OUTCOME_KEYS[status.outcome!]) : t("agentsRunning", { version })}</DialogTitle>
      <DialogDescription className="max-w-xl">{done ? t("agentsDoneHelp", { version }) : t("agentsRunningHelp")}</DialogDescription>
      <ul aria-label={t("targets")} className="flex w-full max-w-xl flex-col divide-y rounded-lg border">
        {status.hub && <TargetRow target={status.hub} host={byId.get("0")} name={t("hub")} version={version} />}
        {(status.agents ?? []).map(target => <TargetRow key={target.environmentId} target={target} host={byId.get(target.environmentId)} version={version} />)}
      </ul>
      <Button variant={done ? "default" : "outline"} onClick={() => followFleet(undefined)}>{t(done ? "finish" : "background")}</Button>
    </DialogContent>
  </Dialog>;
}
