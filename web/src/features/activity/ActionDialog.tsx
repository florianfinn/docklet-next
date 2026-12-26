// Source: approved Docklet design prototype (maintainer's own work)/react-opus/src/features/activity/ActionDialog.tsx
// Revision: ffced14e7fe77d8f283ae8eb095b4165f719ba9069086e5b073930208fda3ca0
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: None; byte-identical L4 snapshot. See web/PROVENANCE.md. #126 guarded command mapping and recovery presentation; #110 observed transitions and identifiable current intents. #126 console count and duration use existing catalogue keys. #126 R1: distinct dialog state keys and truthful permission, admission and retained outcome presentation. M9 D1: show command rejections inline, preserve dialog drafts and clear feedback on edits. M24 S6: recovery evidence in every detail design. List summaries and owned detail reads with bounded recovery (#225, #223). Simple-user management, assigned-stack access and mode-aware self-service.

import { useBulkCheckCounts } from "./bulk-check-counts";
import { runHeading, useRunTarget } from "./use-run-target";
import { useIsUser } from "@/data/use-principal";
import { UpdateRecovery } from "@/shared/components/updates/update-recovery";
import { JobUpdateOutcomes } from "@/shared/components/updates/job-update-outcomes";
import { RUN_DIALOG_FRAME } from "@/shared/components/dialog-layout";
import { cn } from "@/shared/lib/utils";
import { InfoHint } from "@/shared/components/info-hint";
import { useDialogCommand, type DialogCommand } from "@/shared/components/use-dialog-command";
import { History, Layers, ListTree, X } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { useActionRun, useActionRuns } from "@/data/live";
import type { ActionRun } from "@/domain/model";
import { useStore } from "@/shared/lib/store";
import { useUiStyle } from "@/shared/preferences/ui-style-store";
import { Button } from "@/shared/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/shared/ui/dialog";

import { actionDialogStore, closeActionDialog, openActionDialog } from "./action-dialog-store";
import { activityStore, openActivity } from "./activity-store";
import { RunBadge, RunIconTile, StepList, StepTrack } from "./ActionSteps";
import { runTopicColor } from "./activity-topic";
import { elapsedSeconds, isActiveRun, RUN_ICON, RUN_TONE, runPhase, useNow } from "./run-phase";
import { RunErrorBox, RunFacts, RunFocusBody, RunStatusLine } from "./RunFocus";
import { RunLeaveContext } from "./run-leave";
import { RuntimeControls } from "./RuntimeControls";
import { runtimeState } from "./runtime-presentation";
import { ActionDetail } from "./ActionDetail";
import { RunOutput } from "./RunOutput";
import { ServiceProgress } from "./ServiceProgress";
import { deployServicesOf } from "./deploy-services";

/** "Zeitleiste": named segments, key figures, the step timeline beside them on wide screens, and the open raw output. */
function TimelineBody({ run, now, errorCode }: { run: ActionRun; now: number; errorCode?: string }) {
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4">
      <RunStatusLine run={run} className="shrink-0 text-sm" />
      <div className="shrink-0">
        <StepTrack steps={runPhase(run).phases} status={run.status} labels />
      </div>
      <div className="grid shrink-0 gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <StepList run={run} dense />
        <RunFacts run={run} now={now} className="content-start sm:grid-cols-2" />
      </div>
      <ServiceProgress run={run} />
      <RunErrorBox run={run} />
      <UpdateRecovery run={run} />
      <JobUpdateOutcomes run={run} />
      <RunOutput run={run} defaultOpen fill errorCode={errorCode} />
    </div>
  );
}

/** "Konsole": a compact progress strip on top, the raw output fills the rest. */
function ConsoleBody({ run, now, errorCode }: { run: ActionRun; now: number; errorCode?: string }) {
  const t = useTranslations("activity.toast");
  const dialog = useTranslations("activity.dialog");
  const target = useRunTarget(run);
  const bulk = useBulkCheckCounts(run);
  const phases = runPhase(run).phases;
  const done = phases.filter((s) => s.state === "done").length;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex shrink-0 items-center gap-3">
        <RunStatusLine run={run} className="min-w-0 flex-1 text-sm" />
        {/* With service rows the strip shows elapsed time and target, like the other designs. */}
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums" data-slot="dialog-facts" data-compact={deployServicesOf(run) ? true : undefined}>
          {deployServicesOf(run)
            ? dialog("compactFacts", { seconds: elapsedSeconds(run, now), target })
            : <>{bulk ?? (run.outcomeState === "unknown" ? "–" : t("stepsDone", { done, total: phases.length }))} · {t("seconds", { seconds: elapsedSeconds(run, now) })}</>}
        </span>
      </div>
      <div className="shrink-0">
        <StepTrack steps={runPhase(run).phases} status={run.status} labels thin />
      </div>
      <ServiceProgress run={run} />
      <RunErrorBox run={run} />
      <UpdateRecovery run={run} />
      <JobUpdateOutcomes run={run} />
      <RunOutput run={run} defaultOpen fill errorCode={errorCode} />
    </div>
  );
}

const BODIES = { timeline: TimelineBody, console: ConsoleBody };

function WaitingOffer({ waiting }: { waiting: string[] }) {
  const t = useTranslations("activity.dialog");
  const runs = useActionRuns();
  const offered = waiting.map((id) => runs.find((r) => r.id === id)).filter((r): r is ActionRun => !!r);
  const next = offered.at(-1);
  if (!next) return null;
  return (
    <div className="flex shrink-0 items-center gap-2 border-b bg-primary/8 px-4 py-2 text-xs" data-slot="dialog-waiting">
      <Layers className="size-3.5 shrink-0 text-primary-text" aria-hidden />
      <span className="min-w-0 flex-1 truncate">{t("waiting", { count: offered.length, title: next.title })}</span>
      <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => openActionDialog(next.id)}>
        {t("showWaiting")}
      </Button>
    </div>
  );
}

/**
 * Focus after closing. While the action centre is open, focus goes into it,
 * because any focus move outside closes that non-modal sheet. Otherwise an
 * auto-opened dialog may outlive the element that had focus; then focus goes
 * to the main content.
 */
function restoreFocus(event: Event, opener: Element | null): void {
  if (activityStore.get().open) {
    event.preventDefault();
    const sheet = document.querySelector<HTMLElement>('[data-layer="activity"]');
    const target = opener instanceof HTMLElement && opener.isConnected && sheet?.contains(opener) ? opener : sheet;
    requestAnimationFrame(() => target?.focus({ preventScroll: true }));
    return;
  }
  requestAnimationFrame(() => document.activeElement === document.body && document.getElementById("main-content")?.focus({ preventScroll: true }));
}

/**
 * Centred dialog for major actions. Its size follows the viewport and stays
 * the same through all phases; only output the reader opened (or a design that
 * always shows it) grows it, where the output is the one scroll area. It stays open after
 * the action settled until it is closed, and closing never stops the action.
 * A new major action is offered here instead of replacing the shown run.
 */
export function ActionDialog() {
  const { runId, waiting } = useStore(actionDialogStore, (s) => s);
  const run = useActionRun(runId);
  const feedback = useDialogCommand(!!run, run?.id);
  return (
    <Dialog open={!!run} onOpenChange={(open) => !open && feedback.change(false, closeActionDialog)}>
      {run && <ActionDialogContent run={run} waiting={waiting} feedback={feedback} />}
    </Dialog>
  );
}

function ActionDialogContent({ run, waiting, feedback }: { run: ActionRun; waiting: string[]; feedback: DialogCommand }) {
  const user = useIsUser();
  const close = () => { feedback.dismiss(); closeActionDialog(); };
  const leave = () => { close(); activityStore.set((s) => ({ ...s, open: false })); };
  const t = useTranslations("activity");
  const design = useUiStyle("actionDialogDesign");
  const now = useNow(isActiveRun(run));
  const focus = design === "focus";
  const target = useRunTarget(run, focus);
  const heading = runHeading(run.title, target);
  const Body = focus ? undefined : BODIES[design];
  const Icon = RUN_ICON[run.status];
  // Captured before the dialog takes focus.
  const [opener] = useState(() => document.activeElement);

  return (
    <DialogContent
      data-layer="action-dialog"
      data-design={design}
      data-status={run.status}
      data-tone={RUN_TONE[run.status]}
      showCloseButton={false}
      onCloseAutoFocus={(event) => restoreFocus(event, opener)}
      className={cn(
        RUN_DIALOG_FRAME, "action-dialog gap-0 p-0",
        "has-[[data-slot=run-output][data-expanded]]:h-[calc(100dvh-1rem)] sm:has-[[data-slot=run-output][data-expanded]]:h-[min(60rem,calc(100dvh-2rem))] sm:has-[[data-slot=run-output][data-expanded]]:max-w-[min(64rem,calc(100vw-4rem))] 2xl:has-[[data-slot=run-output][data-expanded]]:max-w-[min(76rem,calc(100vw-4rem))]",
        !focus && "h-[calc(100dvh-1rem)] sm:h-[min(60rem,calc(100dvh-2rem))] sm:max-w-[min(64rem,calc(100vw-4rem))] 2xl:max-w-[min(76rem,calc(100vw-4rem))]",
      )}
    >
      <header className="flex shrink-0 items-start gap-3 border-b p-4 pr-3">
        {!focus && <RunIconTile status={run.status} size="md">
          <Icon className={run.status === "running" ? "animate-spin" : "animate-pop-in"} />
        </RunIconTile>}
        <div className="min-w-0 flex-1">
          <DialogTitle className="text-base leading-snug [overflow-wrap:anywhere]">
            {focus ? <><span style={{ color: runTopicColor(run.kind, run.sourceOperation) }}>{heading.action}</span>{heading.target && <span className="font-normal text-muted-foreground"> · {heading.target}</span>}</> : run.title}
          </DialogTitle>
          <DialogDescription className={focus ? "sr-only" : "truncate text-xs"}>
            {focus ? heading.action : run.title}{target ? ` · ${target}` : ""}
          </DialogDescription>
        </div>
        {!focus && <RunBadge status={run.status} className="mt-1 shrink-0">
          {runtimeState(run) ? t(`runtime.${runtimeState(run)!}`) : t(`status.${run.status}`)}
        </RunBadge>}
        <Button size="icon" variant="ghost" className="size-8 shrink-0" onClick={close} aria-label={t("dialog.close")}>
          <X />
        </Button>
      </header>
      <WaitingOffer waiting={waiting} />
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto p-4 sm:p-5" data-slot="dialog-body">
        <RunLeaveContext.Provider value={leave}><ActionDetail run={run}>{(detail, _, errorCode) => {
          if (!Body) return <RunFocusBody key={detail.id} run={detail} now={now} fill feedback={feedback} errorCode={errorCode} />;
          const visible = detail.outcomeState === "unknown" ? { ...detail, steps: [], progress: 0 } : detail;
          return <>
            <RuntimeControls key={`controls-${detail.id}`} run={detail} feedback={feedback} />
            <Body key={`body-${detail.id}`} run={visible} now={now} errorCode={errorCode} />
          </>;
        }}</ActionDetail></RunLeaveContext.Provider>
      </div>
      <footer className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-t px-4 py-3">
        <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
          {!user && run.status === "failed" && run.restorePointId && run.stackId && (
            <Button asChild size="sm" variant="outline">
              <Link to={`/stacks/${run.stackId}?tab=deployments`} onClick={close}>
                <History data-icon="inline-start" />
                {t("openRestore")}
              </Link>
            </Button>
          )}
          {!user && <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              close();
              openActivity(run.id);
            }}
          >
            <ListTree data-icon="inline-start" />
            {t("dialog.openCentre")}
          </Button>}
          <InfoHint title={t("dialog.closeShort")}>{t(user ? "dialog.closeHintUser" : "dialog.closeHint")}</InfoHint>
          <Button size="sm" variant="secondary" onClick={close}>
            {t("dialog.closeShort")}
          </Button>
        </div>
      </footer>
    </DialogContent>
  );
}
