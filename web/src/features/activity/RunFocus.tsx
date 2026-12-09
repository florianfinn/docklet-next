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

import { RunIconTile, StepTrack } from "./ActionSteps";
import { elapsedSeconds, RUN_ICON, RUN_TONE, runPhase } from "./run-phase";
import { runtimeState } from "./runtime-presentation";
import { ActionDetail } from "./ActionDetail";
import { RunOutput } from "./RunOutput";
import { deployServicesOf } from "./deploy-services";
import { RunHealthFailures } from "./RunHealthFailures";
import { ServiceProgress } from "./ServiceProgress";

export function RunStatusLine({ run, className }: { run: ActionRun; className?: string }) {
  const t = useTranslations("activity");
  const { index, step, phases, outcome } = runPhase(run);
  const state = runtimeState(run);
  const deploy = useDeployProgress(run), check = useRepositoryCheckText(run, String);
  // A running repository check without a reached stage names no step count either.
  const bulk = useBulkCheckCounts(run);
  const progress = bulk ?? deploy ?? check ?? (run.kind === "repository-check" && run.status === "running" ? t("status.running") : undefined);
  const text = state ? t(`runtime.${state}`) : progress ?? ( run.status === "running" && step ? t("phase", { current: index + 1, total: phases.length, label: step.label }) : run.status === "failed" && step?.state === "error" && step.label.trim() ? t("failedAt", { label: step.label }) : outcome ? t(`jobStep.${outcome}`) : run.status === "succeeded" ? t("dialog.result.succeeded") : t(`status.${run.status}`));
  return (
    <p role="status" aria-live="polite" data-tone={RUN_TONE[run.status]} className={cn("truncate font-medium text-(--tone)", className)}>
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

export function RunErrorBox({ run }: { run: ActionRun }) {
  const locale = useLocale() as AppLocale;
  const t = useTranslations("activity");
  if (run.status !== "failed") return null;
  const diagnosis = run.output.filter((l) => l.level === "error").slice(-2);
  return (
    <div className="shrink-0 rounded-xl border border-destructive/35 bg-destructive/8 p-3 text-xs" data-slot="dialog-error">
      <p className="font-medium text-destructive [overflow-wrap:anywhere]">{run.error ?? t("toast.unknownError")}</p>
      <RunHealthFailures run={run} />
      {diagnosis.length > 0 && <pre className="mt-2 rounded-lg bg-code p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-destructive/90 [overflow-wrap:anywhere]">{diagnosis.map((l) => presentOutputText(l.text, locale)).join("\n")}</pre>}
      {run.restorePointId && <p className="mt-1.5 text-muted-foreground">{t("restoreHint")}</p>}
    </div>
  );
}

/**
 * "Fokus": large status and phase, named segments, key figures and the error;
 * raw output below on demand. Used by the action dialog and, unchanged, by
 * the stack's Deployments tab. With `fill` the open output takes the remaining
 * height but keeps a usable minimum; below that the dialog body scrolls.
 */
export function RunFocusBody({ run, now, fill = false, outputOpen = false, className }: { run: ActionRun; now: number; fill?: boolean; outputOpen?: boolean; className?: string }) {
  const { step, phases } = runPhase(run);
  const target = useRunTarget(run);
  const Icon = RUN_ICON[run.status];
  return (
    <div className={cn("flex flex-col gap-4", fill && "min-h-0 flex-1", className)} data-slot="run-focus" data-run={run.id} data-status={run.status}>
      <div className="flex shrink-0 flex-col items-center gap-1.5 text-center">
        {/* In the dialog on phones the header icon suffices; the height goes to the output. */}
        <RunIconTile status={run.status} size="lg" className={cn("size-12 [&_svg]:size-6", fill && "max-sm:hidden")}>
          <Icon className={run.status === "running" ? "animate-spin" : "animate-pop-in"} />
        </RunIconTile>
        <RunStatusLine run={run} className="max-w-full text-base" />
        <p className="h-4 max-w-full truncate text-xs text-muted-foreground" title={step?.detail}>
          {/* The status line above already names the result. */}
          {run.status === "running" ? (step?.detail ?? target) : target}
        </p>
      </div>
      <div className="shrink-0">
        <StepTrack steps={run.outcomeState === "unknown" ? [] : phases} status={run.status} labels />
      </div>
      <RunFacts run={run} now={now} className="shrink-0 rounded-xl border bg-background/40 p-3" />
      <ServiceProgress run={run} />
      <RunErrorBox run={run} />
      <UpdateRecovery run={run} />
      <JobUpdateOutcomes run={run} />
      <DeployRecovery run={run} />
      <RunOutput run={run} defaultOpen={outputOpen} fill={fill} />
    </div>
  );
}

export function RunFocusView(props: Parameters<typeof RunFocusBody>[0]) {
  return <ActionDetail run={props.run}>{(run) => <RunFocusBody {...props} run={run} />}</ActionDetail>;
}
