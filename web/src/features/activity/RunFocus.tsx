import type { ReactNode } from "react";
import type { DialogCommand } from "@/shared/components/use-dialog-command";
import { InfoHint } from "@/shared/components/info-hint";
import type { AppLocale } from "@/domain/locale";
import { presentOutputText } from "./output-collapse";
import { useBulkCheckCounts } from "./bulk-check-counts";
import { useRunTarget } from "./use-run-target";
import { useScanCounts } from "./scan-counts";
import { useDeployProgress } from "./deploy-progress";
import { useRepositoryCheckText } from "./repository-check-presentation";
import { JobUpdateOutcomes } from "@/shared/components/updates/job-update-outcomes";
import { summaryStepsAvailable } from "./summary-presentation";
import { UpdateRecovery } from "@/shared/components/updates/update-recovery";
import { DeployRecovery } from "@/shared/components/updates/deploy-recovery";
import { useLocale, useTranslations } from "use-intl";

import { withPercent } from "@/domain/locale";
import type { ActionRun } from "@/domain/model";
import { cn } from "@/shared/lib/utils";

import { StepTrack } from "./ActionSteps";
import { elapsedSeconds, RUN_TONE, runPhase } from "./run-phase";
import { runtimeState } from "./runtime-presentation";
import { ActionDetail } from "./ActionDetail";
import { RunOutput } from "./RunOutput";
import { deployServicesOf, serviceSegments, serviceSummary } from "./deploy-services";
import { RunHealthFailures } from "./RunHealthFailures";
import { RuntimeControls } from "./RuntimeControls";
import { ServiceProgress } from "./ServiceProgress";

export function RunStatusLine({ run, className, focus = false }: { run: ActionRun; className?: string; focus?: boolean }) {
  const t = useTranslations("activity");
  const { index, step, phases, outcome } = runPhase(run);
  const state = runtimeState(run);
  const deploy = useDeployProgress(run), check = useRepositoryCheckText(run, String);
  // A running repository check without a reached stage names no step count either.
  const bulk = useBulkCheckCounts(run);
  const progress = bulk ?? deploy ?? check ?? (run.kind === "repository-check" && run.status === "running" ? t("status.running") : undefined);
  const actionRunning = focus && run.status === "running" && (run.kind === "deploy" || run.kind === "redeploy")
    ? t("dialog.actionRunning", { action: t(`runKind.${run.kind}`) }) : undefined;
  const text = state ? t(`runtime.${state}`) : actionRunning ?? progress ?? ( run.status === "running" && step ? t("phase", { current: index + 1, total: phases.length, label: step.label }) : run.status === "failed" && step?.state === "error" && step.label.trim() ? t("failedAt", { label: step.label }) : outcome ? t(`jobStep.${outcome}`) : run.status === "succeeded" ? t("dialog.result.succeeded") : t(`status.${run.status}`));
  return (
    <p role="status" aria-live="polite" data-tone={RUN_TONE[run.status]} className={cn("font-medium text-(--tone)", !focus && "truncate", className)}>
      {text}
    </p>
  );
}

/** Key figures; target and services wrap instead of being cut off, so every affected service stays readable. */
export function RunFacts({ run, now, className }: { run: ActionRun; now: number; className?: string }) {
  const t = useTranslations("activity.dialog");
  const deploy = useDeployProgress(run), check = useRepositoryCheckText(run, String);
  const target = useRunTarget(run), scan = useScanCounts(run);
  const { phases } = runPhase(run);
  const done = phases.filter((s) => s.state === "done").length;
  // A repository check has no fixed stage count, so its cell shows the stage or result, never a ratio.
  const bulk = useBulkCheckCounts(run);
  // Service rows already show progress and affected services; elapsed time and target share one line.
  if (deployServicesOf(run)) return <p className="shrink-0 truncate text-xs text-muted-foreground tabular-nums" data-slot="dialog-facts" data-compact>{t("compactFacts", { seconds: elapsedSeconds(run, now), target })}</p>;
  const progress = bulk ?? scan ?? deploy ?? (run.kind === "repository-check" ? check ?? "–" : undefined);
  const items = [
    ["progress", t("progress"), progress ?? (run.outcomeState === "unknown" || phases.length === 0 || !summaryStepsAvailable(run) ? "–" : `${done}/${phases.length} · ${withPercent(run.progress)}`)],
    ["elapsed", t("elapsed"), `${elapsedSeconds(run, now)} s`],
    ["target", t("target"), target],
    ...(!bulk ? [["services", t("services"), run.services.join(", ") || t("none")]] as const : []),
  ] as const;
  return (
    <dl className={cn("grid grid-cols-2 gap-x-4 gap-y-2 text-xs sm:grid-cols-[auto_auto_minmax(0,1fr)_minmax(0,2fr)]", className)} data-slot="dialog-facts">
      {items.map(([key, label, value]) => (
        <div key={key} className="min-w-0" data-fact={key}>
          <dt className="text-muted-foreground">{label}</dt>
          <dd className={cn("font-medium [overflow-wrap:anywhere]", key === "elapsed" && "whitespace-nowrap tabular-nums", key === "progress" && "tabular-nums")}>{value}</dd>
        </div>
      ))}
    </dl>
  );
}

export function RunErrorBox({ run, focus = false }: { run: ActionRun; focus?: boolean }) {
  const locale = useLocale() as AppLocale;
  const t = useTranslations("activity");
  if (run.status !== "failed") return null;
  const diagnosis = run.output.filter((l) => l.level === "error").slice(-2);
  return (
    <div className="shrink-0 rounded-xl border border-destructive/35 bg-destructive/8 p-3 text-xs" data-slot="dialog-error">
      <div className="flex items-start gap-1.5">
        <p className="min-w-0 font-medium text-destructive [overflow-wrap:anywhere]">{run.error ?? t("toast.unknownError")}</p>
        {focus && run.restorePointId && <InfoHint title={t("restorePoint")}>{t("restoreHint")}</InfoHint>}
      </div>
      <RunHealthFailures run={run} />
      {diagnosis.length > 0 && <pre className="mt-2 rounded-lg bg-code p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-destructive/90 [overflow-wrap:anywhere]">{diagnosis.map((l) => presentOutputText(l.text, locale)).join("\n")}</pre>}
      {!focus && run.restorePointId && <p className="mt-1.5 text-muted-foreground">{t("restoreHint")}</p>}
    </div>
  );
}

const FINISHED_SERVICES = new Set(["healthy", "ready", "completed", "running", "healthSkipped"]);

function RunStatusBlock({ run, now, cancel, meta }: { run: ActionRun; now: number; cancel?: ReactNode; meta?: ReactNode }) {
  const t = useTranslations("activity.dialog");
  const { step, index, phases } = runPhase(run);
  const steps = run.outcomeState === "unknown" ? [] : phases;
  const projection = deployServicesOf(run);
  const services = projection?.services;
  const deploy = useDeployProgress(run);
  const finished = projection && services && !services.truncated
    ? services.rows.filter((row) => FINISHED_SERVICES.has(serviceSummary(row, serviceSegments(row, run, projection.prepared, services.plan), run).kind)).length
    : undefined;
  const current = index >= 0 ? index + 1 : steps.findLastIndex((phase) => phase.state !== "pending") + 1;
  return (
    <section className="flex shrink-0 flex-col gap-2.5" data-slot="run-status-block">
      <div className="min-w-0">
        {/* The headline row keeps the button's height, and the facts keep the full width, when "cancel" goes. */}
        <div className="flex min-h-8 flex-wrap items-start justify-between gap-2">
          <div className="flex min-w-0 flex-1 items-start gap-1">
            <RunStatusLine run={run} focus className="text-base" />
            {services && deploy && run.status === "running" && (run.kind === "deploy" || run.kind === "redeploy") && <InfoHint title={t("progress")}>{deploy}</InfoHint>}
          </div>
          {cancel}
        </div>
        <div className="flex flex-wrap gap-x-1.5 text-xs text-muted-foreground tabular-nums">
          {steps.length > 0 && current > 0 && <span>{t("stepOf", { current, total: steps.length })}</span>}
          {finished !== undefined && services && <span data-slot="service-fraction">{steps.length > 0 && current > 0 && <span aria-hidden>· </span>}{t("servicesFinished", { done: finished, total: services.rows.length })}</span>}
          {services && <span>{(current > 0 && steps.length > 0 || finished !== undefined) && <span aria-hidden>· </span>}{t("durationSeconds", { seconds: elapsedSeconds(run, now) })}</span>}
        </div>
        {run.status === "running" && step?.detail && <p className="mt-1 text-xs text-muted-foreground [overflow-wrap:anywhere]">{step.detail}</p>}
      </div>
      {meta}
      <div className="min-h-2"><StepTrack steps={steps} status={run.status} labels travelling /></div>
      {!services && <RunFacts run={run} now={now} />}
      <ServiceProgress run={run} flat />
    </section>
  );
}

export function RunFocusBody({ run, now, fill = false, outputOpen = false, className, feedback, errorCode, statusMeta }: {
  run: ActionRun; now: number; fill?: boolean; outputOpen?: boolean; className?: string; feedback?: DialogCommand; errorCode?: string; statusMeta?: ReactNode;
}) {
  return (
    <div className={cn("flex flex-col gap-4", fill && "min-h-0 flex-1", className)} data-slot="run-focus" data-run={run.id} data-status={run.status}>
      {feedback
        ? <RuntimeControls run={run} feedback={feedback} statusBlock={(cancel) => <RunStatusBlock run={run} now={now} cancel={cancel} meta={statusMeta} />} />
        : <RunStatusBlock run={run} now={now} meta={statusMeta} />}
      <RunErrorBox run={run} focus />
      <UpdateRecovery run={run} />
      <JobUpdateOutcomes run={run} />
      <DeployRecovery run={run} />
      <RunOutput run={run} defaultOpen={outputOpen} fill={fill} errorCode={errorCode} collapseKnownFailure serviceFailureShown={!!deployServicesOf(run)?.services.rows.some((row) => row.failure)} />
    </div>
  );
}

export function RunFocusView(props: Parameters<typeof RunFocusBody>[0]) {
  return <ActionDetail run={props.run}>{(run, _, errorCode) => <RunFocusBody {...props} run={run} errorCode={errorCode} />}</ActionDetail>;
}
