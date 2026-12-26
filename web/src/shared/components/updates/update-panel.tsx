// Source: approved Docklet design prototype (maintainer's own work)/react-opus/src/shared/components/updates/update-panel.tsx
// Revision: 13a7ac760fa7be93eef992a9af0160a821915fd9cb12f70aff53cdbc187fe339
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: Modified L4 snapshot. See web/PROVENANCE.md. #82 displays unchecked inventory update state honestly. #27 production text, source errors and capability boundaries. M10 #231: production stack updates and lifecycle UI. Simple-user management, assigned-stack access and mode-aware self-service. M24 S6: observed recovery and update UI follow-ups. M53 #747: advice source line can wait for details. Refused updates show their reason as a warning. M60 #840: refused footers keep extra actions.

import { InfoHint } from "@/shared/components/info-hint";
import { UpdateSplitButton } from "./update-split-button";
import { useIsUser } from "@/data/use-principal";
import type { ResourceRef } from "@/data/capability";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { ArrowRight, Box, KeyRound, RefreshCw, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslations } from "use-intl";

import { formatDate, formatDateTime, formatDistinctDate, formatInstant, formatRelative } from "@/domain/format";
import type { ImageVersion, Service, UpdateGaps, UpdateInfo } from "@/domain/model";
import { hasUpdate, summarizeUpdates, updateChipVisual, withProjectPending, type UpdateSummary } from "@/domain/updates";
import { cn } from "@/shared/lib/utils";
import { Button } from "@/shared/ui/button";
import { Spinner } from "@/shared/ui/spinner";

import { LuminousIcon, ToneBadge } from "../tone";
import { checkTimes, type UpdateTimes } from "./update-times";
import { RebuildAdviceDetails } from "./rebuild-advice-details";
import { latestOf, UPDATE_ICON, UPDATE_TONE, useStackUpdateLabel, useUpdateCopy } from "./update-visuals";

export interface UpdateActions {
  resourceRef?: ResourceRef;
  onUpdate?: () => void;
  onUpdateChecked?: () => void;
  updateOperation?: "installStackUpdates" | "installContainerUpdate";
  onRecheck?: () => void;
  updateLabel?: string;
  /** Explains why updating is not possible here (e.g. Unraid-managed). */
  blockedReason?: string;
  busy?: boolean;
  extra?: ReactNode;
}

function Header({ tone, icon, title, desc, chip }: { tone: string; icon: ReactNode; title: string; desc: string; chip?: string }) {
  return (
    <div data-tone={tone} className="tone-surface flex items-start gap-3 p-4">
      <LuminousIcon tone={tone as never}>{icon}</LuminousIcon>
      <div className="min-w-0 flex-1">
        <div className="text-sm font-semibold text-(--tone)">{title}</div>
        <div className="text-xs text-(--tone)/80">{desc}</div>
        {chip && (
          <span className="mt-2 inline-flex items-center gap-1 rounded-md border border-border/70 bg-background/40 px-1.5 py-0.5 text-[11px] text-muted-foreground">
            <KeyRound className="size-3 opacity-80" aria-hidden />
            {chip}
          </span>
        )}
      </div>
    </div>
  );
}

function When({ at }: { at: string }) {
  return (
    <time dateTime={at} title={formatDateTime(at)} className="font-medium text-foreground tabular-nums">
      {formatRelative(at)}
    </time>
  );
}

/**
 * Last registry check and last recorded update. Unknown values say so: a
 * never checked image is a warning, a missing update run only a note.
 * `local` images cannot be checked at all.
 */
function TimesList({ times, local, showUpdated }: { times: UpdateTimes; local?: boolean; showUpdated: boolean }) {
  const t = useTranslations("common.updates");
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5 border-t border-border/50 px-4 py-3 text-[11.5px]" data-slot="update-times">
      <dt className="text-muted-foreground">{t("lastChecked")}</dt>
      <dd className="min-w-0 text-right" data-time="checked">
        {times.checkedAt ? (
          <>
            <When at={times.checkedAt} />
            {times.unchecked > 0 && (
              <span data-tone="warn" className="text-(--tone)">
                {" "}
                · {t("partlyUnchecked", { count: times.unchecked })}
              </span>
            )}
          </>
        ) : local ? (
          <span className="text-muted-foreground">{t("checkNotPossible")}</span>
        ) : (
          <span data-tone="warn" className="font-medium text-(--tone)">
            {t("neverChecked")}
          </span>
        )}
        {!!times.notPulled && (
          <span data-tone="warn" className="text-(--tone)" data-slot="not-pulled">
            {" "}
            · {t("notPulled", { count: times.notPulled })}
          </span>
        )}
      </dd>
      {showUpdated && (
        <>
          <dt className="text-muted-foreground">{t("lastUpdated")}</dt>
          <dd className="min-w-0 text-right" data-time="updated">
            {times.updatedAt ? <When at={times.updatedAt} /> : <span className="text-muted-foreground">{t("noUpdateRecorded")}</span>}
          </dd>
        </>
      )}
    </dl>
  );
}

type Stamp = { at: string; key: "builtAt" | "deployedAt" | "checkedAt" };

/** The running build's date: its build date, else the deploy of its container. */
function currentStamp(update: UpdateInfo): Stamp | undefined {
  const { published, deployed } = update.current;
  return published ? { at: published, key: "builtAt" } : deployed ? { at: deployed, key: "deployedAt" } : undefined;
}

/** The new build's date: its build date, else the check that saw it. */
function latestStamp(update: UpdateInfo): Stamp | undefined {
  const published = latestOf(update)?.published;
  const checked = "checkedAt" in update ? update.checkedAt : undefined;
  return published ? { at: published, key: "builtAt" } : checked ? { at: checked, key: "checkedAt" } : undefined;
}

/** Same-tag builds differ by date, shown precisely enough to differ from the other build; the hover names the date's source. */
function BuildLabel({ image, stamp, other, empty, plain }: { image: ImageVersion; stamp?: Stamp; other?: Stamp; empty?: string; plain?: boolean }) {
  const t = useTranslations("common.updates");
  const name = !plain && image.version && image.version !== image.tag ? image.version : image.tag;
  if (stamp) return <span title={t(stamp.key, { date: formatInstant(stamp.at) })}>{name} · <span className="text-[0.85em]">{formatDistinctDate(stamp.at, other?.at)}</span></span>;
  return <>{empty ?? name}</>;
}

/** Running and new build of one image; the target carries the tone of its update.
 * On narrow screens same-tag builds wrap, because only their dates differ; otherwise the running
 * version truncates first and the arrow and target stay whole. */
export function UpdateVersions({ update, className }: { update: UpdateInfo; className?: string }) {
  const t = useTranslations("common.updates");
  const visual = updateChipVisual(update), latest = latestOf(update);
  return (
    <span className={cn("flex min-w-0 items-center gap-1.5 font-mono text-[13px] font-semibold whitespace-nowrap", visual === "rebuild" && "flex-wrap", className)} data-slot="update-versions">
      <span data-slot="update-current" className={cn("min-w-0 truncate rounded-md px-1.5 py-0.5", latest ? "text-muted-foreground" : "bg-muted text-foreground")}>{visual === "rebuild" ? <BuildLabel image={update.current} stamp={currentStamp(update)} other={latestStamp(update)} plain /> : update.current.version ?? update.current.tag}</span>
      {latest && (
        <>
          <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
          <span data-tone={UPDATE_TONE[visual]} data-slot="update-target" className="shrink-0 rounded-md bg-(--tone)/14 px-1.5 py-0.5 text-(--tone)">
            {visual === "rebuild" ? <BuildLabel image={latest} stamp={latestStamp(update)} other={currentStamp(update)} empty={t("chipRebuild")} /> : latest.version ?? t("chipRebuild")}
          </span>
        </>
      )}
    </span>
  );
}

function VersionRow({ label, image, stamp, other, tone, latest, build, plain }: { label: string; image: ImageVersion; stamp?: Stamp; other?: Stamp; tone?: string; latest?: boolean; build?: boolean; plain?: boolean }) {
  const t = useTranslations("common.updates");
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="inline-flex items-center gap-1.5 text-muted-foreground">
        {latest ? <ArrowRight className="size-3" aria-hidden /> : <Box className="size-3" aria-hidden />}
        {label}
      </span>
      <span className="flex min-w-0 items-center gap-1.5">
        {!build && image.version && image.version !== image.tag && <span className="truncate font-mono text-[11px] text-muted-foreground">{image.tag}</span>}
        <span
          data-tone={tone ?? "gray"}
          className={cn("rounded-md px-2 py-0.5 font-mono text-sm font-semibold", tone ? "bg-(--tone)/14 text-(--tone)" : "bg-muted text-foreground")}
        >
          {build ? <BuildLabel image={image} stamp={stamp} other={other} empty={latest ? t("chipRebuild") : undefined} plain={plain} /> : image.version ?? (latest ? t("versionUnknown") : image.tag)}
        </span>
      </span>
    </div>
  );
}

function BlockedReason({ reason }: { reason: string }) {
  return <p role="status" className="flex items-start gap-1.5 text-xs text-warning"><TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />{reason}</p>;
}

function Footer({ actions, pending }: { actions: UpdateActions; pending: boolean }) {
  if (!actions.onUpdate && !actions.onRecheck && !actions.blockedReason) return null;
  return <ActionFooter actions={actions} pending={pending} />;
}

function ActionFooter({ actions, pending }: { actions: UpdateActions; pending: boolean }) {
  const adapter = useAdapter(), t = useTranslations("common.updates");
  const user = useIsUser();
  if (adapter.kind === "http" && !user && actions.blockedReason) return <div className="flex flex-col gap-2 p-3"><BlockedReason reason={actions.blockedReason} />{actions.extra}</div>;
  if (adapter.kind === "http" && !user) return pending && actions.onUpdate ? <div className="p-3">{actions.onUpdateChecked ? <UpdateSplitButton label={actions.updateLabel ?? t("actionUpdateStack")} disabled={actions.busy} onUpdate={actions.onUpdate} onChecked={actions.onUpdateChecked} /> : <Button size="sm" onClick={actions.onUpdate}>{actions.updateLabel ?? t("actionUpdateStack")}</Button>}</div> : null;
  return <DemoActionFooter actions={actions} pending={pending} />;
}
function DemoActionFooter({ actions, pending }: { actions: UpdateActions; pending: boolean }) {
  const install = useCapability(actions.updateOperation ?? "installContainerUpdate", actions.resourceRef);
  const check = useCapability("checkUpdates", actions.resourceRef);
  const t = useTranslations("common.updates");
  return (
    <div className="flex flex-col gap-2 border-t border-border/50 bg-muted/40 p-3">
      {pending && actions.onUpdate && actions.onUpdateChecked && !actions.blockedReason && <UpdateSplitButton label={actions.updateLabel ?? t("actionUpdateStack")} disabled={actions.busy || !install.available} title={install.reason} onUpdate={actions.onUpdate} onChecked={actions.onUpdateChecked} />}
      {pending && actions.onUpdate && !actions.onUpdateChecked && !actions.blockedReason && (
        <Button size="sm" className="group w-full" onClick={actions.onUpdate} disabled={actions.busy || !install.available} title={install.reason}>
          {actions.busy ? <Spinner data-icon="inline-start" /> : <UPDATE_ICON.minor data-icon="inline-start" className="transition-transform group-hover:-translate-y-0.5" />}
          {actions.updateLabel ?? t(actions.updateOperation === "installStackUpdates" ? "actionUpdateStack" : "actionUpdateContainer")}
        </Button>
      )}
      {actions.blockedReason && <BlockedReason reason={actions.blockedReason} />}
      {actions.onRecheck && (
        <Button size="sm" variant={pending ? "ghost" : "secondary"} className="group w-full" onClick={actions.onRecheck} disabled={actions.busy || !check.available} title={check.reason}>
          <RefreshCw data-icon="inline-start" className="spin-on-hover" />
          {t("actionRecheck")}
        </Button>
      )}
      {actions.extra}
    </div>
  );
}

/**
 * Rich panel for a single image (container or service). `updatedAt` is the
 * caller's recorded last update; without it only the last check is shown.
 */
export function UpdatePanel({ update, actions = {}, updatedAt, onNavigate, adviceSourcePending, hostId }: { update: UpdateInfo; actions?: UpdateActions; updatedAt?: string | null; onNavigate?: () => void; hostId?: string; adviceSourcePending?: boolean }) {
  const t = useTranslations("common.updates");
  const copy = useUpdateCopy()(update);
  const tone = UPDATE_TONE[copy.visual];
  const Icon = UPDATE_ICON[copy.visual];
  const latest = latestOf(update);
  const registry = "registry" in update ? t("registry", { registry: update.registry }) : undefined;
  const pending = hasUpdate(update);
  return (
    <div className="text-xs">
      <Header tone={tone} icon={<Icon />} title={copy.title} desc={copy.desc} chip={registry} />
      <div className="flex flex-col gap-3 p-4">
        {update.state === "current" ? (
          <div className="flex flex-col items-center gap-2 text-center text-muted-foreground">
            <span className="flex items-center gap-2">
              {t("running")} <span className="rounded-md bg-muted px-2 py-0.5 font-mono text-sm font-semibold text-foreground">{update.current.version ?? update.current.tag}</span>
            </span>
            <span>{copy.note}</span>
          </div>
        ) : (
          <>
            <div className="flex flex-col gap-2">
              <VersionRow label={t("current")} image={update.current} stamp={currentStamp(update)} other={latestStamp(update)} build={update.state === "rebuild"} plain />
              {latest && <VersionRow label={t("latest")} image={latest} stamp={latestStamp(update)} other={currentStamp(update)} tone={tone} latest build={update.state === "rebuild"} />}
            </div>
            {latest?.published && update.state !== "rebuild" && <div className="text-right text-[11px] text-muted-foreground">{t("published", { date: formatDate(latest.published) })}</div>}
            {copy.note && (
              <div data-tone={tone} className="rounded-lg bg-(--tone)/10 p-3 text-center leading-relaxed font-medium text-(--tone)">
                {copy.note}
              </div>
            )}
          </>
        )}
      </div>
      {update.state === "local" && update.rebuildAdvice && <RebuildAdviceDetails hostId={hostId} advice={update.rebuildAdvice} stale={update.stale} sourcePending={adviceSourcePending} onNavigate={onNavigate} />}
      {update.incomplete && <p className="px-4 pb-3 text-muted-foreground">{t("incomplete")}</p>}
      {update.stale && <p className="px-4 pb-3 text-muted-foreground">{t("stale")}</p>}
      <TimesList times={{ ...checkTimes([update]), updatedAt: updatedAt ?? undefined }} local={update.state === "local"} showUpdated={updatedAt !== undefined} />
      <Footer actions={actions} pending={pending} />
    </div>
  );
}

/** Chip and hover card show pending updates in their own colour; a failed check beside them marks only its row. */
function stackVisual(services: Pick<Service, "name" | "update">[], summary: UpdateSummary) {
  return summary.pending && summary.errors
    ? withProjectPending(summarizeUpdates(services.filter(({ update }) => hasUpdate(update))), summary.pending).visual
    : summary.visual;
}

/**
 * Aggregated panel for a stack: one row per service with its versions, then
 * the last check and, when the caller knows the stack's history, the last update.
 */
export function StackUpdatePanel({ services, actions = {}, times, gaps, detail = false, notice }: { notice?: ReactNode; services: Pick<Service, "name" | "update">[]; actions?: UpdateActions; times?: UpdateTimes; gaps?: UpdateGaps; detail?: boolean }) {
  const t = useTranslations("common.updates");
  const driftText = useTranslations("stacks.imageDrift");
  const copyOf = useUpdateCopy();
  const summary = summarizeUpdates(services);
  const visual = stackVisual(services, summary);
  const tone = UPDATE_TONE[visual];
  const Icon = UPDATE_ICON[visual];
  const pending = summary.pending > 0;
  const affected = services.filter((s) => hasUpdate(s.update)).length;
  const unchecked = services.filter((s) => s.update.state === "unchecked" || s.update.state === "unknown" || s.update.incomplete).length || (services.length === 0 ? 1 : 0);
  return (
    <div className="text-xs">
      {detail ? (
        <div className="flex items-center gap-1 px-4 pt-4">
          <h3 className="text-sm font-medium">{t("detailTitle")}</h3>
          {pending && <InfoHint title={t("detailTitle")}>{t("noteManual")}</InfoHint>}
        </div>
      ) : <Header
        tone={summary.errors && !pending ? "err" : tone}
        icon={<Icon />}
        title={pending ? t("titleStackPending", { count: summary.pending }) : summary.errors ? t("titleError") : summary.visual === "local-advice" ? t("rebuildAdvice.title") : unchecked ? t("titleStackUnchecked") : summary.visual === "local" ? t("titleLocal") : t("titleStackCurrent")}
        desc={pending ? t("descStackPending", { services: affected }) : summary.errors ? t("descError") : summary.visual === "local-advice" ? t("rebuildAdvice.description") : unchecked ? services.some((s) => s.update.incomplete) ? t("incomplete") : t("descStackUnchecked", { count: unchecked }) : summary.visual === "local" ? t("descLocal") : t("descStackCurrent", { count: services.length })}
      />}
      {detail && services.length === 0 && <p className="px-4 pt-2 text-muted-foreground">{t("titleStackUnchecked")}</p>}
      {detail && services.some(({ update }) => update.incomplete) && <p className="px-4 pt-2 text-muted-foreground">{t("incomplete")}</p>}
      <ul className="flex flex-col divide-y divide-border/50 px-4 py-1">
        {services.map((s) => {
          if (s.update.runningImageRefs?.length) return <li key={s.name} className="flex min-w-0 items-center gap-2 py-2.5"><span className="min-w-24 max-w-40 truncate shrink-0 font-medium">{s.name}</span><span className="min-w-0 truncate">{driftText("title")}: {s.update.runningImageRefs.join(", ")}</span></li>;
          const copy = copyOf(s.update);
          const v = updateChipVisual(s.update);
          const rowTone = UPDATE_TONE[v];
          const RowIcon = UPDATE_ICON[v];
          return (
            <li key={s.name} className="flex items-center gap-2 py-2.5">
              <RowIcon data-tone={rowTone} className="size-3.5 shrink-0 text-(--tone)" aria-hidden />
              <span className="min-w-24 max-w-40 truncate shrink-0 font-medium">{s.name}</span>
              <UpdateVersions update={s.update} />
              <span className="sr-only">{copy.title}</span>
              {detail && (v === "error" || v === "unknown" || v === "local-advice") &&
                <InfoHint title={`${s.name} · ${copy.title}`}>{copy.desc}</InfoHint>}
            </li>
          );
        })}
      </ul>
      {notice}
      {!detail && pending && (
        <p className="px-4 pb-3 text-[11px] leading-relaxed text-muted-foreground">{t("noteManual")}</p>
      )}
      <TimesList times={times ?? checkTimes(services.map((s) => s.update), gaps)} showUpdated={!!times} />
      <Footer actions={{ updateLabel: t("actionUpdateStack"), ...actions, updateOperation: "installStackUpdates" }} pending={pending} />
    </div>
  );
}

export function UpdateChip({ update }: { update: UpdateInfo }) {
  const t = useTranslations("common.updates");
  const v = updateChipVisual(update);
  const Icon = UPDATE_ICON[v];
  const latest = latestOf(update);
  // Same-tag rebuilds read "tag · date" (build date, else check date); a changed version replaces the tag.
  const rebuilt = v === "rebuild" ? latest : undefined;
  const stamp = rebuilt ? latestStamp(update) : undefined;
  const build = stamp ? formatDistinctDate(stamp.at, currentStamp(update)?.at) : undefined;
  const title = stamp ? t(stamp.key, { date: formatInstant(stamp.at) }) : undefined;
  const text =
    v === "local-advice" ? t("rebuildAdvice.title") : v === "current" ? t("chipCurrent") : v === "rebuild" ? (build ? `${rebuilt?.version ?? rebuilt?.tag} · ${build}` : rebuilt?.version ?? t("chipRebuild")) : v === "error" ? t("chipError") : v === "local" ? t("chipLocal") : v === "unknown" ? t("chipUnknown") : v === "unchecked" ? t("chipUnchecked") : (latest?.version ?? "");
  return (
    <ToneBadge tone={UPDATE_TONE[v]} className="cursor-pointer" title={title}>
      <Icon aria-hidden />
      {text}
    </ToneBadge>
  );
}

export function StackUpdateChip({ services, projectPending }: { services: Pick<Service, "name" | "update">[]; projectPending?: number }) {
  const label = useStackUpdateLabel();
  const driftText = useTranslations("stacks.imageDrift");
  const drifted = services.some(service => service.update.runningImageRefs?.length);
  const s = withProjectPending(summarizeUpdates(services), projectPending);
  const visual = stackVisual(services, s);
  const Icon = UPDATE_ICON[visual];
  const text = label(s);
  return (
    <span className="inline-flex flex-wrap gap-1">
      {(!drifted || !["unchecked", "current"].includes(s.visual) || s.pending > 0) && <ToneBadge tone={UPDATE_TONE[visual]} className="cursor-pointer"><Icon aria-hidden />{text}</ToneBadge>}
      {drifted && <ToneBadge tone="warn" className="cursor-pointer"><TriangleAlert aria-hidden />{driftText("title")}</ToneBadge>}
    </span>
  );
}
