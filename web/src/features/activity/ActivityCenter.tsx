import { DisruptionsLink } from "@/features/disruptions/DisruptionsLink";
import { bulkCheckProgress, useBulkCheckCounts } from "./bulk-check-counts";
import { JobUpdateOutcomes } from "@/shared/components/updates/job-update-outcomes";
import { runHeading, useRunTarget } from "./use-run-target";
import { useDeployProgress } from "./deploy-progress";
import { useConnectedSettings } from "@/data/queries";
import { SegmentedToggle } from "@/shared/components/segmented-toggle";
import { ChevronDown, History, ListChecks, Maximize2 } from "lucide-react";
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { useActionReadHealth, useActionRuns } from "@/data/live";
import { useActionsQuery, useEvents } from "@/data/queries";
import { HISTORY_LIMITS } from "@/domain/activity-history";
import { formatRelative, formatTime } from "@/domain/format";
import type { ActionRun, EventLevel } from "@/domain/model";
import { RuntimeProgressList } from "./RuntimeProgressList";
import { InfoHint } from "@/shared/components/info-hint";
import { HostChip } from "@/shared/components/host-chip";
import { NAV_TAB, NAV_TABS_LIST } from "@/shared/components/nav-tabs";
import { EmptyState, QueryError } from "@/shared/components/page";
import { ToneDot } from "@/shared/components/tone";
import { useHostScope } from "@/shared/hooks/use-host-scope";
import { useStore } from "@/shared/lib/store";
import { cn } from "@/shared/lib/utils";
import { Alert, AlertDescription, AlertTitle } from "@/shared/ui/alert";
import { Button } from "@/shared/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/shared/ui/collapsible";
import { ScrollArea } from "@/shared/ui/scroll-area";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/shared/ui/sheet";
import { Skeleton } from "@/shared/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/shared/ui/tabs";

import { openActionDialog } from "./action-dialog-store";
import { activityStore, type ActivityUi } from "./activity-store";
import { StepList } from "./ActionSteps";
import { keepOpenForCoordinatedLayers } from "./layer-coordination";
import { RuntimeControls } from "./RuntimeControls";
import { runtimeState } from "./runtime-presentation";
import { ActionDetail } from "./ActionDetail";
import { useScanCounts, useScanResultLine } from "./scan-counts";
import { useScanRunLookup } from "./scan-run-lookup";
import type { ScanRunSummary } from "@/domain/security";
import { RunOutput } from "./RunOutput";
import { eventTopicColor, runTopicColor, TOPIC_COLOR } from "./activity-topic";
import { groupActivityRuns } from "./activity-groups";
import { isActiveRun, RUN_ICON, RUN_TONE } from "./run-phase";

const LEVEL_TONE: Record<EventLevel, "err" | "warn" | "ok" | "info"> = { error: "err", warn: "warn", ok: "ok", info: "info" };

function RunDescription({ run, summary }: { run: ActionRun; summary?: ScanRunSummary }) {
  const t = useTranslations("activity");
  const listed = useScanResultLine(summary), observed = useScanCounts(run);
  const bulk = useBulkCheckCounts(run, run.kind === "check-updates");
  const result = bulk ?? listed ?? (isActiveRun(run) ? undefined : observed);
  const error = run.status === "failed" || run.status === "cancelled" ? run.error : undefined;
  const progress = useDeployProgress(run);
  const state = runtimeState(run);
  const refusalBody = state === "busy" || state === "cancellingConflict" ? t(`runtime.${state}Body`) : undefined;
  if (!error && !result && !progress && !state) return null;
  return <span className="block w-full space-y-0.5 pl-7 text-xs [overflow-wrap:anywhere]">
    {error && error !== refusalBody && <span className={cn("block", run.status === "failed" ? "text-destructive" : "text-muted-foreground")} data-slot="activity-run-error">{error}</span>}
    {state && <span className="block text-muted-foreground">{refusalBody ?? t(`runtime.${state}`)}</span>}
    {result && <span className="block text-muted-foreground" data-slot="scan-result">{result}</span>}
    {progress && <span className="block" data-slot="deploy-progress">{progress}</span>}
  </span>;
}

/** The detail-owned result line leads the expanded body, before steps and the run window. */
function ScanResult({ run }: { run: ActionRun }) {
  const line = useScanCounts(run);
  return line && run.status !== "running" && run.status !== "queued" ? <p className="text-sm font-medium" data-slot="scan-detail-result">{line}</p> : null;
}

/** The actions tab stays mounted while hidden to keep collapse state; its expanded bodies (detail and runtime reads) do not. */
const ActionsVisible = createContext(true);

function RunBody({ run, outputOpen }: { run: ActionRun; outputOpen: boolean }) {
  return useContext(ActionsVisible) ? <VisibleRunBody run={run} outputOpen={outputOpen} /> : null;
}

function VisibleRunBody({ run, outputOpen }: { run: ActionRun; outputOpen: boolean }) {
  const t = useTranslations("activity");
  return <ActionDetail run={run}>{(detail, _, errorCode) => <div className="mt-2 grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-xl border bg-background/50 p-3">
    {detail.status === "failed" && detail.error && (run.status !== "failed" || detail.error !== run.error) && <p className="text-sm text-destructive [overflow-wrap:anywhere]">{detail.error}</p>}
    <ScanResult run={detail} />
    <BulkCheckResult run={detail} />
    {detail.kind === "check-updates" && <JobUpdateOutcomes run={detail} />}
    <div className="flex min-w-0 flex-col items-start gap-3 sm:flex-row">
      <div className="min-w-0 flex-1 max-sm:w-full">
        <StepList run={detail.outcomeState === "unknown" ? { ...detail, steps: [] } : detail} />
      </div>
      <Button size="sm" variant="outline" className="h-7 shrink-0 text-xs" onClick={() => openActionDialog(detail.id)}>
        <Maximize2 data-icon="inline-start" />
        {t("openDialog")}
      </Button>
    </div>
    {detail.services.length > 0 && <p className="text-xs text-muted-foreground">{t("services", { services: detail.services.join(", ") })}</p>}
    {detail.status === "failed" && detail.restorePointId && (
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-warning/30 bg-warning/10 p-2.5 text-xs text-warning">
        <History className="size-3.5" />
        <span className="min-w-0 flex-1">{t("restoreHint")}</span>
        {detail.stackId && (
          <Button asChild size="sm" variant="outline" className="h-7 text-xs">
            <Link to={`/stacks/${detail.stackId}?tab=deployments`} onClick={() => activityStore.set((s) => ({ ...s, open: false }))}>
              {t("openRestore")}
            </Link>
          </Button>
        )}
      </div>
    )}
    <RuntimeControls key={detail.id} run={detail} />
    <RunOutput run={detail} defaultOpen={outputOpen} errorCode={errorCode} collapseKnownFailure />
  </div>}</ActionDetail>;
}

function RunRow({ run, summary, children, focus, focused, hasActiveChild }: {
  run: ActionRun; summary?: ScanRunSummary; children?: ReactNode; focus?: ActivityUi;
  focused?: boolean; hasActiveChild?: boolean;
}) {
  const t = useTranslations("activity");
  const { action, target } = runHeading(run.title, useRunTarget(run, true));
  const focusKey = focus ? `${focus.focusRunId}:${focus.focusRequest}` : undefined;
  const [toggle, setToggle] = useState<{ focus?: string; open: boolean }>();
  const open = toggle && toggle.focus === focusKey ? toggle.open : !!(focus || hasActiveChild);
  const status = runtimeState(run);
  const Icon = RUN_ICON[run.status];
  // A settled check with an unknown plan shows no bar: the indeterminate track means "still running" (S2 review R1).
  const checkProgress = run.kind === "check-updates" && run.bulk ? bulkCheckProgress(run.bulk) : undefined;
  const progress = run.kind === "check-updates" && run.bulk ? (checkProgress === null && !isActiveRun(run) ? undefined : checkProgress)
    : isActiveRun(run) && run.outcomeState !== "unknown" ? run.progress : undefined;
  const accessibleStatus = status ? t(`runtime.${status}`) : t(`status.${run.status}`);
  return (
    <Collapsible asChild open={open} onOpenChange={(open) => setToggle({ focus: focusKey, open })}>
      <li id={`run-${run.id}`} aria-current={focused || undefined} data-slot="activity-run" data-run={run.id}
        className={cn("min-w-0 border-b border-border/60 px-1 py-1.5 last:border-0", focused && "rounded-md ring-2 ring-primary/20")}
      >
        <CollapsibleTrigger
          className="group/run flex min-w-0 w-full items-center gap-2 rounded-md p-1 text-left text-sm font-medium outline-none hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring"
          data-slot="activity-run-trigger"
        >
          <Icon aria-label={accessibleStatus} role="img" data-tone={RUN_TONE[run.status]} className={cn("size-4 shrink-0 text-(--tone)", run.status === "running" && "animate-spin")} />
          <span className="min-w-0 flex-1 truncate" title={[action, target].filter(Boolean).join(" · ")}>
            <span style={{ color: runTopicColor(run.kind, run.sourceOperation) }}>{action}</span>
            {target && <span className="font-normal text-muted-foreground"> · {target}</span>}
          </span>
          <time dateTime={run.startedAt} className="shrink-0 text-[11px] font-normal text-muted-foreground">{formatTime(run.startedAt)}</time>
          <ChevronDown aria-hidden className="size-3.5 shrink-0 text-muted-foreground transition-transform group-data-[state=open]/run:rotate-180" />
        </CollapsibleTrigger>
        <RunDescription run={run} summary={summary} />
        <RuntimeProgressList id={run.id} label={`${run.title} · ${t("dialog.progress")}`} progress={progress} status={run.status} />
        <CollapsibleContent className="min-w-0">
          {children}
          <RunBody run={run} outputOpen={!!focused} />
        </CollapsibleContent>
      </li>
    </Collapsible>
  );
}

function BulkCheckResult({ run }: { run: ActionRun }) {
  const text = useBulkCheckCounts(run);
  return text ? <p className="text-sm font-medium" data-slot="bulk-check-result">{text}</p> : null;
}

function ActionsTab({ focus }: { focus?: ActivityUi }) {
  const focusRunId = focus?.focusRunId;
  const focusRequest = focus?.focusRequest;
  const t = useTranslations("activity");
  const runs = useActionRuns();
  const health = useActionReadHealth();
  const { byId } = useHostScope();
  const query = useActionsQuery();
  const [hideFinished, setHideFinished] = useState(false);
  const groups = useMemo(() => groupActivityRuns(runs), [runs]);
  const scanSummary = useScanRunLookup(runs);
  const focusGroup = groups.find(({ run, children }) => run.id === focusRunId || children.some((child) => child.id === focusRunId))?.run.id;
  const show = (run: ActionRun) => !hideFinished || isActiveRun(run) || run.id === focusRunId;

  useEffect(() => {
    if (!focusRunId || !focusGroup) return;
    const frame = requestAnimationFrame(() => document.getElementById(`run-${focusRunId}`)?.scrollIntoView({ block: "nearest" }));
    return () => cancelAnimationFrame(frame);
  }, [focusRequest, focusRunId, focusGroup]);

  if (query.isError && !runs.length && !health.failures.length) return <QueryError error={query.error} onRetry={() => void query.refetch()} compact />;
  if (query.isPending && !runs.length && !health.failures.length) return <Skeleton className="h-24 rounded-xl" />;
  if (!runs.length && !health.failures.length) return <EmptyState icon={<History />} title={t("emptyActions")} />;
  return (
    <div className="flex flex-col gap-3">
      {health.failures.length > 0 && (
        <Alert>
          <AlertTitle className="line-clamp-none">{t("readHealth.title")}</AlertTitle>
          <AlertDescription className="min-w-0 gap-3 break-words">
            <p>{t("readHealth.stale")}</p>
            <ul className="flex min-w-0 flex-col gap-2">
              {health.failures.map((failure) => (
                <li key={failure.hostId ?? "global"}>
                  {failure.hostId === undefined ? t("readHealth.all") : t("readHealth.host", { host: byId.get(failure.hostId)?.name ?? failure.hostId })}
                  {": "}{t(`readHealth.${failure.reason}`)}
                </li>
              ))}
            </ul>
            <Button variant="outline" size="sm" disabled={query.isFetching} onClick={() => void query.refetch()}>{t("readHealth.retry")}</Button>
          </AlertDescription>
        </Alert>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <HistoryLimit kind="actions" />
        <Button
          variant="outline"
          size="sm"
          className="ml-auto text-xs aria-pressed:border-control/55 aria-pressed:bg-control/15 aria-pressed:text-control-text"
          onClick={() => setHideFinished((v) => !v)}
          aria-pressed={hideFinished}
        >
          {t("clearFinished")}
        </Button>
      </div>
      <ol>
        {groups.map(({ run, children }) => {
          const visibleChildren = children.filter(show);
          if (!show(run) && !visibleChildren.length) return null;
          return (
            <RunRow key={run.id} run={run} summary={scanSummary(run)} focus={focusGroup === run.id ? focus : undefined}
              focused={run.id === focusRunId} hasActiveChild={visibleChildren.some(isActiveRun)}
            >
              {visibleChildren.length > 0 && <ol className="ml-3 border-l pl-2">
                {visibleChildren.map((child) => <RunRow key={child.id} run={child} summary={scanSummary(child)}
                  focus={child.id === focusRunId ? focus : undefined} focused={child.id === focusRunId} />)}
              </ol>}
            </RunRow>
          );
        })}
      </ol>
    </div>
  );
}

function EventsTab() {
  const t = useTranslations("activity");
  const events = useEvents();
  const { byId, selection } = useHostScope();
  const [level, setLevel] = useState<"all" | EventLevel>("all");
  const shown = useMemo(
    () => (events.data ?? []).filter((e) => (level === "all" || e.level === level) && (!e.hostId || selection.length === 0 || selection.includes(e.hostId))),
    [events.data, level, selection],
  );
  return (
    <div className="flex flex-col gap-3">
      <HistoryLimit kind="events" />
      <SegmentedToggle<"all" | EventLevel> value={level} onChange={setLevel} label={t("filter.label")} options={(["all", "error", "warn", "ok", "info"] as const).map((l) => ({ value: l, label: t(`filter.${l}`) }))} fit="content" wrap className="self-start" />
      {events.isPending ? (
        <div className="flex flex-col gap-2">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-12 rounded-lg" />
          ))}
        </div>
      ) : events.isError ? (
        <QueryError error={events.error} onRetry={() => void events.refetch()} compact />
      ) : shown.length === 0 ? (
        <EmptyState icon={<History />} title={t("emptyEvents")} />
      ) : (
        <ol className="flex flex-col">
          {shown.map((e) => (
            <li key={e.id} className="flex gap-3 border-b border-border/50 py-2.5 last:border-0">
              <ToneDot tone={LEVEL_TONE[e.level]} className="mt-1.5" />
              <div className="min-w-0 flex-1">
                <div className="text-sm" style={{ color: eventTopicColor(e.kind) }}>{e.title}</div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                  <span title={formatTime(e.at)}>{formatRelative(e.at)}</span>
                  <span>· {t(`kind.${e.kind}`)}</span>
                  <HostChip host={byId.get(e.hostId ?? "")} />
                  {e.stackId && (
                    <Link to={`/stacks/${e.stackId}`} className="text-primary-text hover:underline" onClick={() => activityStore.set((s) => ({ ...s, open: false }))}>
                      {t("openStack")}
                    </Link>
                  )}
                </div>
              </div>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

/** Configured event and per-host finished-run limits. */
function HistoryLimit({ kind }: { kind: "actions" | "events" }) {
  const settings = useConnectedSettings();
  const t = useTranslations("activity");
  return (
    <span data-slot="history-limit">
      <InfoHint title={t("retention")}>
        {kind === "actions" ? t("historyLimit", { count: settings.data?.activity.maxFinishedActions ?? HISTORY_LIMITS.actions.default }) : t("historyLimitEvents", { count: settings.data?.activity.maxEvents ?? HISTORY_LIMITS.events.default })}
      </InfoHint>
    </span>
  );
}

/**
 * Non-modal side sheet: the page, toasts and the action dialog stay usable
 * while it is open. Pointer or focus moving into a toast or the action dialog
 * keeps it open; anywhere else closes it as before.
 */
export function ActivityCenter() {
  const t = useTranslations("activity");
  const ui = useStore(activityStore, (s) => s);
  return (
    <Sheet modal={false} open={ui.open} onOpenChange={(open) => activityStore.set((s) => ({ ...s, open }))}>
      <SheetContent className="w-full gap-0 p-0 shadow-2xl sm:max-w-lg" data-layer="activity" onInteractOutside={keepOpenForCoordinatedLayers}>
        <SheetHeader className="border-b">
          <div className="flex items-center gap-1">
            <SheetTitle>{t("title")}</SheetTitle>
            <InfoHint title={t("about")}>{t("description")}</InfoHint>
            <InfoHint title={t("topics")}>
              <ul>{(Object.keys(TOPIC_COLOR) as (keyof typeof TOPIC_COLOR)[]).map((topic) =>
                <li key={topic} className="flex items-center gap-2"><span className="size-2 rounded-full bg-background" aria-hidden style={{ outline: `2px solid ${TOPIC_COLOR[topic]}` }} />{t(`topicNames.${topic}`)}</li>)}</ul>
            </InfoHint>
          </div>
          <DisruptionsLink />
          <SheetDescription className="sr-only">{t("description")}</SheetDescription>
        </SheetHeader>
        <Tabs value={ui.tab} onValueChange={(tab) => activityStore.set((s) => ({ ...s, tab: tab as typeof s.tab }))} className="min-h-0 flex-1 gap-0">
          <TabsList aria-label={t("tabsLabel")} className={cn("mx-4 mt-3", NAV_TABS_LIST)}>
            <TabsTrigger value="actions" data-active={ui.tab === "actions"} className={NAV_TAB}>
              <ListChecks aria-hidden /> {t("tabs.actions")}
            </TabsTrigger>
            <TabsTrigger value="events" data-active={ui.tab === "events"} className={NAV_TAB}>
              <History aria-hidden /> {t("tabs.events")}
            </TabsTrigger>
          </TabsList>
          <ScrollArea className="min-h-0 flex-1">
            <div className="p-4">
              <TabsContent value="actions" forceMount hidden={ui.tab !== "actions"}>
                <ActionsVisible.Provider value={ui.tab === "actions"}>
                  <ActionsTab focus={ui.focusRunId ? ui : undefined} />
                </ActionsVisible.Provider>
              </TabsContent>
              <TabsContent value="events">
                <EventsTab />
              </TabsContent>
            </div>
          </ScrollArea>
        </Tabs>
      </SheetContent>
    </Sheet>
  );
}
