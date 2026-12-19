// Source: approved Docklet design prototype (maintainer's own work)/react-opus/src/features/stacks/detail/StackHeader.tsx
// Revision: f25cf36c7495738d1c83aa44c9e20da905b50eb78fe158af11f89d4fe57c0e09
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: M2 production shell: disconnected error handling, development-only demo boundary, neutral product text or responsive layout. Historical import recorded in web/PROVENANCE.md. Acceptance #85: preserve live inventory state, names, host isolation and accurate resource presentation. #126 guarded command mapping and recovery presentation; #110 observed transitions and identifiable current intents. #27 production text, source errors and capability boundaries. M10 #231: preserve progress text, scoped controls and localized timestamps. M14 #313–#317: authoritative origins, scoped runtime operations, retained replacement identities and hub stop-mode UI. Simple-user management, assigned-stack access and mode-aware self-service. M19 #348 #349 #353 #356: live import, bulk actions, Auto Heal cooldown and global search. M24 S6: observed recovery and update UI follow-ups.; M36 #568: record baseline without pulling images. M48 #703: Stop for a failed stack. M53 #743: run-aware lifecycle lock.

import { useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";

import { useRebuildDeploy } from "@/shared/components/updates/use-rebuild-deploy";
import { driftServices } from "@/shared/components/updates/image-drift-request";
import { ConfirmDialog } from "@/shared/components/confirm-dialog";
import { ImageDriftNotice } from "@/shared/components/updates/image-drift";

import { useStackDefinitionHint, useStackNamePeers } from "@/shared/hooks/use-stack-definition-hint";
import { useAdapter } from "@/data/use-adapter";
import { StackBindingNotice } from "@/shared/components/updates/stack-binding-notice";
import { useStackBlockedReason } from "./use-stack-blocked-reason";
import { hasUpdate } from "@/domain/updates";
import { CheckUpdatesButton } from "@/shared/components/updates/check-updates-button";
import { useIsUser } from "@/data/use-principal";
import { useStackCapability } from "@/shared/hooks/use-stack-capability";
import { capabilityQueryKey, useCapability } from "@/data/use-capability";
import { ChevronDown, Copy, FlaskConical, Globe, Info, Layers, Play, RefreshCw, RotateCw, Square, TriangleAlert } from "lucide-react";
import { useTranslations } from "use-intl";
import { useStackStopMode } from "../stop-mode";
import { useStackRunLock } from "../run-lock";

import { formatRelative } from "@/domain/format";
import { queryKeys } from "@/data/query-keys";
import type { Host, Stack, StackDetail } from "@/domain/model";
import { HiddenBadge } from "@/shared/components/hidden-badge";
import { HostChip } from "@/shared/components/host-chip";
import { LabelChips } from "@/shared/components/label-chips";
import { IconTile, ToneBadge } from "@/shared/components/tone";
import { StackUpdateIndicator } from "@/shared/components/updates/update-indicator";
import { useStackUpdateTimes } from "@/shared/components/updates/update-times";
import { useAdapterText } from "@/data/use-adapter-text";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { HelpTarget } from "@/shared/help/help-tooltip";
import { Button } from "@/shared/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuTrigger } from "@/shared/ui/dropdown-menu";
import { UpdateSplitButton } from "@/shared/components/updates/update-split-button";
import { cn } from "@/shared/lib/utils";

import { startPresented } from "@/features/activity/run-presentation";

import { RecordBaseline } from "./RecordBaseline";
import { StackStatusBadge } from "../StackStatusBadge";
import { useStackCommands } from "@/shared/hooks/use-stack-commands";

/**
 * `inline`: the page below already shows deploy runs (Deployments tab), so
 * redeploys and updates started here open neither the action dialog nor a toast.
 */
export function StackHeader({ stack, host, inline = false, editorDirty = false }: { stack: StackDetail; host: Host | undefined; inline?: boolean; editorDirty?: boolean }) {
  const t = useTranslations("stacks.detail");
  const dt = useAdapterText(), adapter = useAdapter();
  const cmd = useStackCommands();
 const definitionHint = useStackDefinitionHint(stack);
 const namePeers = useStackNamePeers(stack);
  const command = useStackCapability(stack.id, stack.hostId);
  const user = useIsUser();
  const redeploy = useCapability("redeployStack", { kind: "stack", id: stack.id });
  const check = useCapability("checkUpdates", { kind: "stack", id: stack.id });
  const present = (start: () => Promise<string | undefined>) => void (inline ? startPresented({ stackId: stack.id }, "inline", start) : start());
  const stopMode = useStackStopMode();
  const stopText = useTranslations("stacks.stopMode");
  const rebuild = useRebuildDeploy(stack, "stack", options => inline ? startPresented({ stackId: stack.id }, "inline", () => cmd.run(stack.id, "redeploy", undefined, options)) : cmd.run(stack.id, "redeploy", undefined, options));
  const busy = !!stack.busyActionId;
  const [confirmFor, setConfirmFor] = useState<string | null>(null);
  const redeployButton = useRef<HTMLButtonElement>(null);
  // Focus fallback when the opener became disabled while its confirmation was open.
  const headerRef = useRef<HTMLElement>(null);
  const client = useQueryClient();
  const redeployBlocked = busy || !redeploy.available || !!stack.inventory?.stale;
  // A drifted stack goes straight to its drift dialog; otherwise the operator confirms the recreate (#863).
  const requestRedeploy = () => (driftServices(stack).length ? present(() => cmd.run(stack.id, "redeploy")) : setConfirmFor(stack.id));
  // Start, Stop and Restart wait for a fresh stack read after each settled run (#743).
  const lock = useStackRunLock(stack.id);
  const locked = busy || lock.locked;
  const lifecycle = (command: "start" | "restart" | "down" | "stop-containers") => () => { if (!lock.blocked()) void cmd.run(stack.id, command); };
  const updateTimes = useStackUpdateTimes(stack);
  const blockedReason = useStackBlockedReason(stack)();
  const allStopped = stack.services.every((s) => s.state === "stopped");
  const updateCount = stack.services.filter((s) => hasUpdate(s.update)).length;
  const offerInstall = updateCount > 0 && !blockedReason;
  const install = useCapability("installStackUpdates", { kind: "stack", id: stack.id });
  // Stop names the hub stop mode and sends that explicit command, so the label always matches
  // the effect; it waits until the mode is read. The arrow menu offers the alternatives.
  const shutDown = stopMode.mode === "down";
  const stopLocked = locked || !command.available || !!stack.inventory?.stale;
  const stopControl = (
    <div className="flex">
      <HelpTarget topic={shutDown ? "action.shutDown" : "action.stop"}>
        <Button size="sm" variant="outline" className="rounded-r-none" disabled={stopLocked || stopMode.unavailable || !stopMode.mode} title={stopMode.unavailable ? stopText("modeUnavailable") : command.reason} onClick={lifecycle(shutDown ? "down" : "stop-containers")}>
          <Square data-icon="inline-start" /> {t(shutDown ? "actions.shutDown" : "actions.stop")}
        </Button>
      </HelpTarget>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="outline" className="rounded-l-none border-l-0 px-2" disabled={locked} aria-label={t("stopMenu")}>
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuGroup>
            {stopMode.alternates.map((alternate) => <DropdownMenuItem key={alternate} disabled={stopLocked} title={command.reason} onSelect={lifecycle(alternate)}><Square /> {stopText(alternate)}</DropdownMenuItem>)}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
  // Stopping a stack with a failed member acknowledges it: grey until its next start.
  const failed = stack.services.some((s) => s.state === "stopped" && s.condition?.condition === "down");
  // A stack stopped with its containers kept can still be shut down from here. Removal is known only from
  // `not-created` (confirmed absence); an unresolved service keeps the offer.
  const retained = stack.services.some((s) => !s.containersRemoved);
  return (
    <header ref={headerRef} tabIndex={-1} className="mb-5 flex flex-col gap-3 outline-none">
      <div className="flex flex-wrap items-start gap-4">
        <IconTile color={host?.color} size="lg">
          <Layers />
        </IconTile>
        <div className="min-w-[min(100%,320px)] flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-semibold tracking-tight">{stack.name}</h1>
            <StackStatusBadge stack={stack} host={host} />
            <LabelChips labels={stack.labels} />
            <StackUpdateIndicator name={stack.name} services={stack.services} times={updateTimes} actions={{ resourceRef: { kind: "stack", id: stack.id }, blockedReason, onUpdate: () => present(() => cmd.installUpdates(stack.id)), onUpdateChecked: () => present(() => cmd.installUpdates(stack.id, undefined, true)), onRecheck: () => void cmd.checkUpdates(stack.id), busy }} />
            <HiddenBadge kind="stacks" id={stack.id} name={stack.name} />
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <HostChip host={host} />
            <span>{t("servicesCount", { count: stack.serviceCount ?? stack.services.length })}</span>
            <span>{t("deployed", { time: stack.lastDeployAt ? formatRelative(stack.lastDeployAt) : t(stack.deployHistoryUnavailable ? "unknownDeploy" : "never") })}</span>
            {stack.url && (
              <ToneBadge tone="info" className="h-5 text-foreground">
                <Globe className="text-info" aria-hidden /> {stack.url.replace(/^https?:\/\//, "")}
              </ToneBadge>
            )}
            {stack.description && <span>· {dt(stack.description)}</span>}
          </div>
        </div>
        <div data-page-actions className="flex flex-wrap items-center gap-2 self-center">
          <CheckUpdatesButton owner={stack.id} disabled={busy || !check.available || !!stack.inventory?.stale} title={check.reason} check={async () => {
            if (adapter.checkStackUpdates) return (await adapter.checkStackUpdates(stack.id)) ?? { hasUpdate: false };
            await cmd.checkUpdates(stack.id); return { hasUpdate: false };
          }} />
          {allStopped ? (
            <>
              <Button size="sm" variant="outline" disabled={locked || !command.available || !!stack.inventory?.stale} title={command.reason} onClick={lifecycle("start")}>
                <Play data-icon="inline-start" /> {t("actions.start")}
              </Button>
              {failed ? stopControl : retained && (
                <HelpTarget topic="action.shutDown">
                  <Button size="sm" variant="outline" disabled={stopLocked} title={command.reason} onClick={lifecycle("down")}>
                    <Square data-icon="inline-start" /> {stopText("down")}
                  </Button>
                </HelpTarget>
              )}
            </>
          ) : (
            <>
              {stopControl}
              <HelpTarget topic="action.restart">
                <Button size="sm" variant="outline" disabled={locked || !command.available || !!stack.inventory?.stale} title={command.reason} onClick={lifecycle("restart")} className="group">
                  <RotateCw data-icon="inline-start" className="spin-on-hover" /> {t("actions.restart")}
                </Button>
              </HelpTarget>
            </>
          )}
          {offerInstall && <UpdateSplitButton size="sm" label={t("actions.installUpdates", { count: updateCount })} disabled={busy || !install.available} title={install.reason} onUpdate={() => present(() => cmd.installUpdates(stack.id))} onChecked={() => present(() => cmd.installUpdates(stack.id, undefined, true))} />}
          <div className="flex">
            <HelpTarget topic="action.redeploy">
              <Button size="sm" variant={offerInstall ? "outline" : "default"} className={cn("group", (import.meta.env.DEV || rebuild.visible) && "rounded-r-none")} ref={redeployButton} disabled={redeployBlocked} title={redeploy.reason} onClick={requestRedeploy}>
                <RefreshCw data-icon="inline-start" className={busy ? "animate-spin" : "spin-on-hover"} /> {t("actions.redeploy")}
              </Button>
            </HelpTarget>
            {(import.meta.env.DEV || rebuild.visible) && <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="sm" variant={offerInstall ? "outline" : "default"} className="rounded-l-none border-l border-primary-foreground/20 px-2" disabled={busy} aria-label={t("redeployMenu")}>
                  <ChevronDown />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuGroup>
                  {rebuild.visible && <DropdownMenuItem disabled={rebuild.disabled} title={rebuild.title} onSelect={rebuild.start}><RefreshCw />{rebuild.label}</DropdownMenuItem>}
                  {import.meta.env.DEV && <DropdownMenuItem onSelect={() => present(() => cmd.run(stack.id, "redeploy", "pull"))}>
                    <FlaskConical /> {t("actions.failDemo")}
                  </DropdownMenuItem>}
                </DropdownMenuGroup>
              </DropdownMenuContent>
            </DropdownMenu>}
          </div>
        </div>
      </div>
      <ConfirmDialog open={confirmFor !== null} onOpenChange={(open) => { if (!open) setConfirmFor(null); }} title={t("redeployConfirm.title", { name: stack.name })} description={t("redeployConfirm.description")} confirmLabel={t("actions.redeploy")}
        returnFocus={() => (redeployButton.current?.disabled ? headerRef.current : redeployButton.current)}
        onConfirm={() => {
          // The closure sees the newest render, the cache may hold a newer read: a stack that became busy, stale, refused or
          // drifted while open is rechecked here (drift by the command's own cache read).
          const cached = client.getQueryData<Stack>(queryKeys.stack(stack.id));
          const refused = client.getQueryData<{ available?: boolean }>(capabilityQueryKey("redeployStack", { kind: "stack", id: stack.id }))?.available === false;
          if (confirmFor !== stack.id || redeployBlocked || refused || (cached && cached.id !== stack.id) || cached?.busyActionId || cached?.inventory?.stale) return;
          present(() => cmd.run(stack.id, "redeploy"));
        }} />
      <ImageDriftNotice stack={stack} />
      {adapter.kind === "http" && <StackBindingNotice key={stack.id} stackId={stack.id} quietOnlyWithUpdates editorDirty={editorDirty} />}
      {adapter.kind !== "http" && !user && <RecordBaseline key={stack.id} stack={stack} host={host} inline={inline} disabled={busy || !command.available || !!stack.inventory?.stale} />}
      {stack.definitionHint === "definition-invalid" && <Alert><TriangleAlert /><AlertDescription>{definitionHint}</AlertDescription></Alert>}
      {namePeers && <Alert><Copy /><AlertDescription>{namePeers}</AlertDescription></Alert>}
      {stack.composeProjectHint ? (
        <Alert role="note">
          <Info />
          <AlertDescription>
            <p>{t.rich("composeProjectHint", { ...stack.composeProjectHint, code: (text) => <code className="break-all">{text}</code> })}</p>
          </AlertDescription>
        </Alert>
      ) : null}
      {host?.status === "offline" && (
        <Alert className="border-orange/30 bg-orange/8 text-orange">
          <TriangleAlert />
          <AlertDescription className="text-orange">{t("hostOffline", { host: host.name })}</AlertDescription>
        </Alert>
      )}
    </header>
  );
}
