// Source: docklet-next/issues/655
// Revision: 855c6a7f46fb9a7e2f4c3cc875b9f6e6d70e405d
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original per-service deploy stage list and behavioural coverage; omit unneeded build columns for known plans; #784 image summary line.

import { Check, Circle, Loader2, Minus, X } from "lucide-react";
import { useTranslations } from "use-intl";

import { formatBytes } from "@/domain/format";
import type { ActionRun } from "@/domain/model";
import { cn } from "@/shared/lib/utils";
import { useUiStyle } from "@/shared/preferences/ui-style-store";

import { DEPLOY_STAGES, deployServicesOf, imageOutcomeCounts, serviceSegments, serviceSummary, type DeployServiceRow, type ServiceSummary } from "./deploy-services";
import { isActiveRun, stepTone } from "./run-phase";

const SERVICE_ICON = { err: X, run: Loader2, ok: Check, warn: Check, gray: Circle } as const;

const SUMMARY_TONE: Record<ServiceSummary["kind"], keyof typeof SERVICE_ICON> = {
  unhealthy: "err", exited: "err", timeout: "err", notCompleted: "err", failed: "err", pulling: "run", building: "run", creating: "run", starting: "run", waiting: "run",
  healthSkipped: "warn", healthy: "ok", ready: "ok", completed: "ok", running: "ok", interrupted: "gray", pending: "gray", notReached: "gray",
};

function ServiceLine({ row, run, prepared, plan, showBuild, flat }: { row: DeployServiceRow; run: ActionRun; prepared: boolean; plan: boolean; showBuild: boolean; flat: boolean }) {
  const t = useTranslations("activity.serviceStages");
  const motion = useUiStyle("runMotion");
  const segments = serviceSegments(row, run, prepared, plan);
  const summary = serviceSummary(row, segments, run);
  const shown = segments.filter((s) => showBuild || s.stage !== "build");
  const pull = row.pull;
  const text = summary.kind === "pulling"
    ? [t("summary.pulling", { percent: Math.floor(summary.fraction * 100) }), pull?.bytesTotal ? t("bytes", { done: formatBytes(pull.bytesDone!), total: formatBytes(pull.bytesTotal) }) : t("layers", { done: pull!.layersDone, total: pull!.layersTotal })].join(" · ")
    : summary.kind === "exited" ? t(summary.code === undefined ? "summary.exitedUnknown" : "summary.exited", { code: summary.code ?? 0 }) : t(`summary.${summary.kind}`);
  const tone = SUMMARY_TONE[summary.kind];
  const Icon = summary.kind === "interrupted" ? Minus : SERVICE_ICON[tone];
  const variant = flat ? "travel" : motion;
  return (
    <li className={cn("flex min-w-0 flex-col gap-1", flat && "border-t border-border/60 py-2")} data-service={row.name} data-summary={summary.kind}>
      <div className={cn("flex min-w-0 items-center gap-2 text-xs", flat && "max-sm:min-h-8")}>
        {flat && <Icon aria-hidden data-tone={tone} className="size-3.5 shrink-0 text-(--tone)" />}
        <span className="min-w-0 flex-1 font-medium [overflow-wrap:anywhere]">
          {row.name}{flat && row.image && <span className="ml-2 text-[11px] font-normal text-muted-foreground" data-slot="service-image-reason">{t(`image.${row.image}`)}</span>}
        </span>
        <span data-tone={tone} className="max-w-1/2 text-right text-(--tone) tabular-nums">{text}</span>
      </div>
      {!flat && row.image && <span className="text-[11px] text-muted-foreground" data-slot="service-image-reason">{t(`image.${row.image}`)}</span>}
      {/* The track is visual only; this names every stage and its state for assistive technology. */}
      <span className="sr-only" data-slot="service-stages-text">{shown.map((s) => t("stageState", { stage: t(`stage.${s.stage}`), state: t(`state.${s.state}`) })).join(", ")}</span>
      <ol className={cn("grid gap-1", showBuild ? "grid-cols-5" : "grid-cols-4")} aria-hidden>
        {shown.map((s) => (
          <li key={s.stage} className="min-w-0">
            {flat && <span className="block truncate text-[10.5px] text-muted-foreground">{t(`stage.${s.stage}`)}</span>}
            <span
              data-stage={s.stage}
              data-state={s.state}
              data-tone={s.state === "interrupted" ? "gray" : stepTone(s.state, run.status)}
              className={cn(
                "relative block h-1.5 overflow-hidden rounded-full bg-muted",
                (s.state === "done" || s.state === "error") && "bg-(--tone)",
                s.state === "running" && "bg-(--tone)/22",
                s.state === "skipped" && "border border-dashed border-muted-foreground/35 bg-transparent",
                s.state === "interrupted" && "bg-muted-foreground/20",
              )}
            >
              {s.state === "interrupted" && s.fraction !== undefined && <span data-slot="service-fill" className="absolute inset-y-0 left-0 bg-muted-foreground/55" style={{ width: `${Math.round(s.fraction * 100)}%` }} />}
              {s.state === "running" && (s.fraction === undefined
                ? <span data-slot="step-motion" data-variant={variant} className="absolute inset-0" />
                : <span data-slot="service-fill" className="absolute inset-y-0 left-0 bg-(--tone) transition-[width]" style={{ width: `${Math.round(s.fraction * 100)}%` }} />)}
              {flat && s.state === "running" && s.fraction !== undefined && <span data-slot="step-motion" data-variant={variant} className="absolute inset-0" />}
            </span>
          </li>
        ))}
      </ol>
    </li>
  );
}

/**
 * One row per Compose service; known image-only plans omit the build track. Renders nothing for runs without service rows, such
 * as older agents, so callers keep their aggregate view.
 */
export function ServiceProgress({ run, className, flat = false }: { run: ActionRun; className?: string; flat?: boolean }) {
  const t = useTranslations("activity.serviceStages");
  const data = deployServicesOf(run);
  if (!data) return null;
  const showBuild = (!flat && !data.services.plan) || data.services.builds === true || data.services.rows.some((row) => row.planBuild || row.build);
  const stages = DEPLOY_STAGES.filter((stage) => showBuild || stage !== "build");
  const images = imageOutcomeCounts(data.services.rows);
  return (
    <section className={cn("flex shrink-0 flex-col gap-2", !flat && "rounded-xl border bg-background/40 p-3", className)} data-slot="service-progress" aria-label={t("heading")}>
      {/* An active run keeps the line free, so arriving outcomes do not push the rows. */}
      {images.length === 0 && flat && isActiveRun(run) && <p aria-hidden className="h-4" />}
      {images.length > 0 && <p className="text-xs text-muted-foreground" data-slot="image-summary">{images.map(([outcome, count]) => t("imageCount", { label: t(`image.${outcome}`), count })).join(" · ")}</p>}
      {!flat && <div className={cn("grid gap-1 text-xs font-medium leading-tight text-foreground/80", showBuild ? "grid-cols-5" : "grid-cols-4")} aria-hidden>
        {stages.map((stage) => <span key={stage} className="truncate">{t(`stage.${stage}`)}</span>)}
      </div>}
      {/* Long lists scroll on their own so an open raw output keeps its room. */}
      <ul className={cn("-mr-1 flex max-h-[min(40dvh,22rem)] flex-col overflow-y-auto pr-1", !flat && "gap-2.5")} data-slot="service-list">
        {data.services.rows.map((row) => <ServiceLine key={row.name} row={row} run={run} prepared={data.prepared} plan={data.services.plan === true} showBuild={showBuild} flat={flat} />)}
      </ul>
      {data.services.truncated && <p className="text-[11px] text-muted-foreground">{t("truncated")}</p>}
    </section>
  );
}
