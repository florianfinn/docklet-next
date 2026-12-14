import { InventoryNotice } from "@/features/stacks/InventoryNotice";
import { CalendarClock, Check, Gauge, HardDrive, History, LayoutGrid, Plus, Radar, ScrollText, ShieldAlert, Siren, SlidersHorizontal, Globe } from "lucide-react";
import { useCallback, useMemo, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { useNavigate } from "react-router";
import { useTranslations } from "use-intl";

import { useActionRuns, useMetrics } from "@/data/live";
import { useActiveSecurity, useCapacity, useDashboardEvents, useSchedule, useServiceWidgets } from "@/data/queries";
import { useIsUser } from "@/data/use-principal";
import { isHostVisible } from "@/domain/hosts";
import type { Host, Tone } from "@/domain/model";
import { useMotionEnabled, useTokens } from "@/shared/theme/use-design-tokens";
import { EmptyState, PageHeader, QueryError } from "@/shared/components/page";
import { useHostScope, useVisibleContainers, useVisibleStacks } from "@/shared/hooks/use-host-scope";
import { Button } from "@/shared/ui/button";
import { Skeleton } from "@/shared/ui/skeleton";

import { activeOverview } from "./active-images";
import { attentionItems, updatesSummary } from "./attention";
import { ReadinessProvider, WidgetReady } from "./readiness";
import { firstResult, useDashboardReadiness, useWidgetReady } from "./use-readiness";
import { CustomizeSheet } from "./CustomizeSheet";
import {
  clampSize,
  DEFAULT_WIDGET_SIZE,
  isServiceWidget,
  layoutStore,
  MAX_WIDGET_COLUMNS,
  MAX_WIDGET_ROWS,
  moveWidget,
  reorderVisible,
  resizeWidget,
  toggleWidget,
  useLayout,
  visibleWidgets,
  WIDGET_MIN,
  widgetSize,
  withTransition,
  type CoreWidgetId,
  type WidgetId,
  type WidgetSize,
} from "./dashboard-layout";
import { DashboardSkeleton } from "./DashboardSkeleton";
import { OpsSummary } from "./OpsSummary";
import { useAttentionText } from "./attention-text";
import { AppIcon } from "./services/app-icons";
import { ServiceWidgetBody } from "./services/ServiceWidgets";
import { SERVICE_COLOR } from "./services/widget-meta";
import { useSortableGrid } from "./use-sortable-grid";
import { useWidgetGrid, useWidgetResize } from "./use-widget-grid";
import { AttentionWidget } from "./widgets/AttentionWidget";
import { LoadWidget } from "./widgets/LoadWidget";
import { AppsWidget, CapacityWidget, EventsWidget, ScheduleWidget, SecurityWidget } from "./widgets/SmallWidgets";
import { TimelineWidget } from "./widgets/TimelineWidget";
import { UpdateRadarWidget } from "./widgets/UpdateRadarWidget";
import { WidgetFrame } from "./widgets/WidgetFrame";

const META: Record<CoreWidgetId, { icon: ReactNode; tone: Tone }> = {
  attention: { icon: <Siren />, tone: "err" },
  updates: { icon: <Radar />, tone: "warn" },
  timeline: { icon: <History />, tone: "accent" },
  load: { icon: <Gauge />, tone: "info" },
  capacity: { icon: <HardDrive />, tone: "teal" },
  schedule: { icon: <CalendarClock />, tone: "violet" },
  security: { icon: <ShieldAlert />, tone: "orange" },
  apps: { icon: <Globe />, tone: "sky" },
  events: { icon: <ScrollText />, tone: "gray" },
};

function WidgetBodySkeleton() {
  return (
    <div className="flex h-full flex-col gap-2" aria-busy="true">
      {Array.from({ length: 5 }, (_, i) => (
        <Skeleton key={i} className="h-11 rounded-lg" />
      ))}
    </div>
  );
}

export default function DashboardPage() {
  const t = useTranslations("dashboard");
  const hosts = useHostScope();
  const stacks = useVisibleStacks();
  const containers = useVisibleContainers();
  const security = useActiveSecurity();
  // Active counts named by the containers using each image (AUTO-6); the Security page keeps the full overview.
  const overview = useMemo(() => security.data && activeOverview(security.data, containers.data ?? []), [security.data, containers.data]);
  const events = useDashboardEvents();
  const runs = useActionRuns();
  const metrics = useMetrics((s) => s?.hosts);
  const metricsUnavailable = useMetrics((s) => s?.unavailable);
  const layout = useLayout();
  const animate = useMotionEnabled();
  const speed = useTokens().speed;
  const attentionText = useAttentionText();
  const [editing, setEditing] = useState(false);
  const [sheet, setSheet] = useState(false);
  const navigate = useNavigate();
  const admin = !useIsUser();
  const widgets = useServiceWidgets();
  const summaries = useMemo(() => new Map((widgets.data ?? []).map((w) => [w.kind, w])), [widgets.data]);
  const openWidgetSettings = admin ? () => navigate("/settings/serviceWidgets") : undefined;
  const [announce, setAnnounce] = useState("");
  const [now] = useState(() => Date.now());
  const capacity = useCapacity();

  const visibleIds = useMemo(() => new Set(hosts.visible.map((h) => h.id)), [hosts.visible]);
  const images = useMemo(() => (overview?.enabled ? overview.images.filter((i) => !i.unavailable && !!i.scannedAt && isHostVisible(hosts.selection, i.hostId)) : []), [overview, hosts.selection]);
  // Metrics tick every 2 s; disk-based items only need a coarse refresh.
  const diskKey = metrics ? Math.round(Object.values(metrics).reduce((n, m) => n + m.disk, 0)) : 0;
  const attention = useMemo(
    () => attentionItems({ hosts: hosts.visible, stacks: stacks.visible, containers: containers.visible, runs, images, metrics, capacity: capacity.data, now }),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- diskKey stands in for metrics
    [hosts.visible, stacks.visible, containers.visible, runs, images, now, diskKey, capacity.data],
  );
  const { count: updates, href: updatesTo } = updatesSummary(stacks.visible, containers.visible);
  const unavailableSecurity = !!overview?.unavailable?.some((h) => isHostVisible(hosts.selection, h.hostId)) || !!overview?.images.some((i) => i.unavailable && isHostVisible(hosts.selection, i.hostId));
  const securityNotScanned = !!overview?.enabled && !unavailableSecurity && !images.length;
  const critical = overview?.enabled && !unavailableSecurity && images.length ? images.reduce((n, i) => n + i.counts.critical + i.counts.high, 0) : undefined;

  const coreLoading = hosts.isPending || stacks.isPending || containers.isPending;
  // Users only see service widgets that an administrator set up and turned on.
  const visible = visibleWidgets(layout).filter((id) => {
    if (!isServiceWidget(id)) return true;
    const summary = summaries.get(id);
    return !!summary && (admin || (summary.configured && summary.enabled));
  });
  const apply = (fn: () => void) => withTransition(() => flushSync(fn), animate);
  const title = (id: WidgetId) => (isServiceWidget(id) ? t(`services.${id}.name`) : t(`widget.${id}.title`));
  const onCommit = useCallback(
    (order: WidgetId[]) => {
      layoutStore.set((l) => reorderVisible(l, order));
      setAnnounce(t("customizeSheet.dropped"));
    },
    [t],
  );
  const grid = useSortableGrid<WidgetId>({ items: visible, enabled: editing, animate, duration: Math.round(220 * speed), onCommit });
  const { attach: attachGrid, el: gridEl, columns, style: gridStyle } = useWidgetGrid();
  const [preview, setPreview] = useState<{ id: WidgetId; size: WidgetSize } | null>(null);
  const announceSize = (id: WidgetId, size: WidgetSize) => setAnnounce(t("resize.announce", { name: title(id), w: size.w, h: size.h }));
  const commitSize = (id: WidgetId, size: WidgetSize) => {
    layoutStore.set((l) => resizeWidget(l, id, size));
    announceSize(id, widgetSize(layoutStore.get(), id));
  };
  const onResizeHandle = useWidgetResize({ columns: columns, grid: gridEl, onPreview: (id, size) => setPreview(size ? { id, size } : null), onCommit: commitSize });
  const sizeOf = (id: WidgetId) => (preview?.id === id ? preview.size : widgetSize(layout, id));
  // Empty or unconfigured widgets take one row in the view (calm-ui.md rule 4); edit mode keeps the saved sizes.
  const emptyWidget = (id: WidgetId): boolean => {
    if (isServiceWidget(id)) { const summary = summaries.get(id); return !!summary && !summary.configured; }
    if (id === "attention") return attention.length === 0;
    if (id === "apps") return !stacks.visible.some((s) => !!s.url);
    if (id === "security") return !!overview?.enabled && !security.isError && !images.length;
    return false;
  };
  const compact = (id: WidgetId) => !editing && emptyWidget(id);
  const shownSize = (id: WidgetId) => (compact(id) ? { ...sizeOf(id), h: 1 } : sizeOf(id));
  const resize = (id: WidgetId, delta: { w?: number; h?: number } | "reset") => {
    const current = widgetSize(layout, id);
    const next = delta === "reset" ? DEFAULT_WIDGET_SIZE : clampSize(id, { w: Math.min(current.w, columns) + (delta.w ?? 0), h: current.h + (delta.h ?? 0) }, columns);
    apply(() => commitSize(id, next));
  };
  const move = (id: WidgetId, delta: number) => {
    apply(() => layoutStore.set((l) => moveWidget(l, id, delta)));
    const pos = visibleWidgets(layoutStore.get()).indexOf(id);
    setAnnounce(t("customizeSheet.moved", { name: title(id), position: pos + 1, total: visible.length }));
  };

  const online = hosts.visible.filter((h) => h.status === "online");
  const ready: Partial<Record<WidgetId, boolean>> = {
    attention: firstResult(security) && firstResult(capacity),
    updates: true, apps: true,
    timeline: firstResult(events), events: firstResult(events),
    // The first metrics sample, or explicit metrics unavailability, of every online host; other hosts show their state.
    load: online.every((h) => !!metrics?.[h.id] || !!metricsUnavailable?.includes(h.id)),
    capacity: firstResult(capacity),
    security: firstResult(security),
  };
  // Shown service widgets are known once their summaries answered; a core error shows no widgets and settles.
  const servicesKnown = !visibleWidgets(layout).some(isServiceWidget) || firstResult(widgets);
  const coreFailed = stacks.isError || containers.isError;
  const readiness = useDashboardReadiness(coreFailed ? [] : visible, firstResult(hosts) && firstResult(stacks) && firstResult(containers), coreFailed || servicesKnown);
  const body = (id: WidgetId): ReactNode => id in ready ? <WidgetReady id={id} ready={!!ready[id]}>{content(id)}</WidgetReady> : content(id);
  const content = (id: WidgetId): ReactNode => {
    if (isServiceWidget(id)) {
      const summary = summaries.get(id);
      return summary ? <ServiceWidgetBody kind={id} summary={summary} admin={admin} compact={compact(id)} /> : <WidgetBodySkeleton />;
    }
    switch (id) {
      case "attention":
        return <AttentionWidget items={attention} hosts={hosts.byId} compact={compact(id)} />;
      case "updates":
        return <UpdateRadarWidget stacks={stacks.visible} hosts={hosts.byId} />;
      case "timeline":
        return events.isPending ? <WidgetBodySkeleton /> : events.isError ? <QueryError error={events.error} compact onRetry={() => void events.refetch()} /> : <TimelineWidget events={events.data.events} total={events.data.totalItems} hosts={hosts.visible} now={now} />;
      case "load":
        return <LoadWidget hosts={hosts.visible} />;
      case "capacity":
        return <CapacityWidget hosts={hosts.visible} />;
      case "schedule":
        return <ScheduleBody hosts={hosts.visible} byId={hosts.byId} now={now} />;
      case "security":
        return security.isPending ? <WidgetBodySkeleton /> : security.isError ? <QueryError compact error={security.error} onRetry={() => void security.refetch()} /> : <SecurityWidget security={overview!} visibleHostIds={visibleIds} compact={compact(id)} />;
      case "apps":
        return <AppsWidget stacks={stacks.visible} hosts={hosts.byId} compact={compact(id)} />;
      case "events":
        return events.isPending ? (
          <WidgetBodySkeleton />
        ) : events.isError ? (
          <QueryError error={events.error} compact onRetry={() => void events.refetch()} />
        ) : (
          <EventsWidget events={events.data.events.filter((e) => !e.hostId || visibleIds.has(e.hostId))} total={events.data.totalItems} hosts={hosts.byId} />
        );
    }
  };

  return (
    <div className="contents" data-dashboard-core-ready={readiness.coreReady || undefined} data-dashboard-settled={readiness.settled || undefined}>
    <ReadinessProvider report={readiness.report}>
      <PageHeader
        title={t("title")}
        info
        description={t("description")}
        actions={
          <>
            {editing && (
              <Button variant="outline" onClick={() => setSheet(true)}>
                <Plus data-icon="inline-start" /> {t("addWidget")}
              </Button>
            )}
            <Button variant={editing ? "default" : "outline"} onClick={() => setEditing((e) => !e)} aria-pressed={editing} className="group">
              {editing ? <Check data-icon="inline-start" /> : <SlidersHorizontal data-icon="inline-start" className="tilt" />}
              {editing ? t("done") : t("customize")}
            </Button>
          </>
        }
      />
      <InventoryNotice hosts={hosts.visible} items={[...stacks.visible, ...containers.visible, ...Object.values(metrics ?? {})]} kinds={["stacks", "containers"]} />
      {coreLoading ? (
        <DashboardSkeleton sizes={visible.map((id) => widgetSize(layout, id))} />
      ) : stacks.isError || containers.isError ? (
        <QueryError error={stacks.error ?? containers.error} onRetry={() => void Promise.all([stacks.refetch(), containers.refetch()])} />
      ) : (
        <>
          <OpsSummary
            hosts={hosts.visible}
            allHostsCount={hosts.all.length}
            stacks={stacks.visible}
            containers={containers.visible}
            attention={attention}
            attentionText={attentionText}
            updates={updates}
            updatesTo={updatesTo}
            critical={critical}
            securityNotScanned={securityNotScanned}
            runningActions={runs.filter((r) => r.status === "running").length}
            editing={editing}
            animate={animate}
            duration={Math.round(220 * speed)}
          />
          {editing && <p className="mb-3 rounded-xl border border-dashed border-primary/40 bg-primary/6 px-3 py-2 text-xs text-muted-foreground">{t("editHint")}</p>}
          <p className="sr-only" aria-live="polite">
            {announce}
          </p>
          {visible.length === 0 ? (
            <EmptyState icon={<LayoutGrid />} title={t("allHidden")} action={<Button onClick={() => setSheet(true)}>{t("chooseWidgets")}</Button>} />
          ) : (
            <div ref={attachGrid} className={editing ? "grid" : "grid grid-flow-row-dense"} style={gridStyle} data-slot="widget-grid" data-columns={columns} data-editing={editing || undefined}>
              {grid.order.map((id, i) => (
                <WidgetFrame
                  key={id}
                  id={id}
                  title={title(id)}
                  description={isServiceWidget(id) ? t(`services.${id}.desc`) : t(`widget.${id}.desc`)}
                  icon={isServiceWidget(id) ? <AppIcon kind={id} /> : META[id].icon}
                  tone={isServiceWidget(id) ? undefined : META[id].tone}
                  accent={isServiceWidget(id) ? SERVICE_COLOR[id] : undefined}
                  slotRef={grid.slotRef(id)}
                  cardRef={grid.cardRef(id)}
                  chrome={{
                    editing,
                    first: i === 0,
                    last: i === grid.order.length - 1,
                    dragging: grid.dragging === id,
                    dropTarget: !!grid.dragging && grid.dragging !== id,
                    onPointerDown: (e) => grid.onPointerDown(id, e),
                    onMove: (delta) => move(id, delta),
                    onHide: () => apply(() => layoutStore.set((l) => toggleWidget(l, id))),
                    onConfigure: isServiceWidget(id) ? openWidgetSettings : undefined,
                    size: shownSize(id),
                    compact: compact(id),
                    columns: columns,
                    limits: { minW: WIDGET_MIN[id].w, maxW: Math.min(MAX_WIDGET_COLUMNS, columns), minH: WIDGET_MIN[id].h, maxH: MAX_WIDGET_ROWS },
                    resizing: preview?.id === id,
                    onResize: (delta) => resize(id, delta),
                    onResizeHandle: (e) => onResizeHandle(id, widgetSize(layout, id), e),
                  }}
                >
                  {body(id)}
                </WidgetFrame>
              ))}
            </div>
          )}
        </>
      )}
      <CustomizeSheet open={sheet} onOpenChange={setSheet} animate={animate} meta={META} services={widgets.data ?? []} admin={admin} onConfigure={openWidgetSettings} />
    </ReadinessProvider>
    </div>
  );
}

/** The schedule fan-out is read only while its widget is shown. */
function ScheduleBody({ hosts, byId, now }: { hosts: Host[]; byId: Map<string, Host>; now: number }) {
  const schedule = useSchedule(hosts.map((h) => h.id));
  useWidgetReady("schedule", firstResult(schedule));
  const visibleIds = new Set(hosts.map((h) => h.id));
  if (schedule.isPending) return <WidgetBodySkeleton />;
  if (schedule.isError) return <QueryError error={schedule.error} compact onRetry={() => void schedule.refetch()} />;
  return <ScheduleWidget jobs={schedule.data.filter((j) => !j.hostId || visibleIds.has(j.hostId))} hosts={byId} now={now} />;
}
