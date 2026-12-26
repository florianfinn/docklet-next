// Source: approved Docklet design prototype (maintainer's own work)/react-opus/src/features/stacks/overview/StackRow.tsx
// Revision: 9fce7c53dd34535a701c5bca9247f35deb0ba310d9a9a5e5986e7f79757ce153
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: Adapter port cleanup, demo-only options and coded run/event localization after the historical import. See web/PROVENANCE.md. M10 #231: production stack updates and lifecycle UI. M14 #313–#317: authoritative origins, scoped runtime operations, retained replacement identities and hub stop-mode UI. Simple-user management, assigned-stack access and mode-aware self-service.

import { useStackDefinitionHint, useStackNamePeers } from "@/shared/hooks/use-stack-definition-hint";
import { useIsUser } from "@/data/use-principal";
import { CalendarClock, Copy, Globe, Layers, TriangleAlert } from "lucide-react";
import { memo, useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { useMetrics } from "@/data/live";
import { formatPorts, formatRelative } from "@/domain/format";
import type { Host, Stack } from "@/domain/model";
import { stackStatus } from "@/domain/status";
import { startsDirectly } from "@/domain/updates";
import type { Schedule } from "@/domain/schedule";
import { LoadView } from "@/shared/components/container-load";
import { HostChip } from "@/shared/components/host-chip";
import { LabelChips } from "@/shared/components/label-chips";
import { OverviewRowView, type OverviewColumn } from "@/shared/components/overview/overview-table";
import { useScheduleText } from "@/shared/components/schedule/use-schedule-text";
import { ServicesHover } from "@/shared/components/services-hover";
import { TruncatedList } from "@/shared/components/truncated-list";
import { IconTile, ToneBadge } from "@/shared/components/tone";
import { StackUpdateIndicator } from "@/shared/components/updates/update-indicator";
import { useAdapterText } from "@/data/use-adapter-text";
import { useAdapter } from "@/data/use-adapter";
import type { FitView } from "@/shared/lib/fit-view";
import { useRowNavigation } from "@/shared/lib/row-navigation";
import { cn } from "@/shared/lib/utils";
import type { OverviewMode } from "@/shared/preferences/preferences-store";
import { Checkbox } from "@/shared/ui/checkbox";

import { StackStatusBadge } from "../StackStatusBadge";
import { useStackCommands } from "@/shared/hooks/use-stack-commands";
import { stackContainerIds } from "./stack-filters";
import { useStackMenu } from "./stack-menu";
import { StackRowActions } from "./StackRowActions";

interface StackRowProps {
  stack: Stack;
  host: Host | undefined;
  mode: OverviewMode;
  view: FitView;
  columns: OverviewColumn[];
  selecting: boolean;
  selected: boolean;
  onSelect: (id: string, on: boolean) => void;
  /** Sum of the stack's container memory limits, for the RAM ring. */
  memLimitMb: number;
  /** Row inside a host block: the host is the block heading. */
  inBlock?: boolean;
  /** Window of a scheduled auto-update; shown as a badge next to the update state. */
  autoUpdate?: Schedule;
}

/** Live CPU and memory of all running services; null when none is measured. */
function useStackLoad(stack: Stack): { cpu: number; memMb: number } | null {
  const key = useMetrics((snap) => {
    let cpu = 0;
    let mem = 0;
    for (const id of stackContainerIds(stack)) {
      const m = snap?.containers[id];
      if (!m || m.memMb === 0) continue;
      cpu += m.cpu;
      mem += m.memMb;
    }
    return mem ? `${Math.round(cpu * 10) / 10}|${mem}` : "";
  });
  if (!key) return null;
  const [cpu = "0", mem = "0"] = key.split("|");
  return { cpu: Number(cpu), memMb: Number(mem) };
}

/** One stack as table row or card; the whole entry navigates, nested controls keep their own behaviour. */
export const StackRow = memo(function StackRow({ stack, host, mode, view, columns, selecting, selected, onSelect, memLimitMb, inBlock, autoUpdate }: StackRowProps) {
  const t = useTranslations("stacks");
  const dt = useAdapterText();
  const rowNav = useRowNavigation();
  const cmd = useStackCommands();
  const adapter = useAdapter(), updateText = useTranslations("common.updates");
 const definitionHint = useStackDefinitionHint(stack);
 const namePeers = useStackNamePeers(stack);
  const href = `/stacks/${stack.id}`;
  // The row's menu reads its descriptors only while it is open (no fan-out for long lists).
  const menu = useMemo(() => ({ useGroups: () => useStackMenu(stack, false) }), [stack]);
  const load = useStackLoad(stack);
  const scheduleText = useScheduleText();
  const compact = mode === "compact";
  const condensed = view === "condensed";
  const pad = inBlock ? (compact ? "py-2.5" : "py-1") : compact ? "py-3.5" : "py-1.5";
  const user = useIsUser();
  const updateActions = {
    resourceRef: user ? { kind: "stack" as const, id: stack.id } : undefined,
    onUpdate: () => void cmd.startUpdates(stack),
    // Live, a single update starts from here; otherwise the dialog decides what can be installed.
    updateLabel: adapter.kind === "http" && !startsDirectly(stack) ? updateText("actionReviewUpdates") : undefined,
    onRecheck: () => void cmd.checkUpdates(stack.id),
    busy: !!stack.busyActionId,
  };
  const online = host?.status === "online";
  const status = <StackStatusBadge stack={stack} host={host} />;
  const services = <ServicesHover stackId={user ? undefined : stack.id} services={stack.services} host={host} name={stack.name} />;
  const portItems = stack.services.flatMap((s) => s.ports.map((p, index) => ({
    key: `${s.name}:${index}`, text: formatPorts([p]),
  })));
  const ports = portItems.length
    ? <TruncatedList items={portItems} className="font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]" />
    : <span className="text-xs text-muted-foreground">–</span>;
  const autoText = autoUpdate && t("auto.scheduled", { window: scheduleText.summary(autoUpdate) });
  const auto = autoText && (
    <ToneBadge tone="info" className="h-5 gap-1 px-1.5 text-[10.5px]" title={autoText} aria-label={autoText}>
      <CalendarClock className="size-3" aria-hidden />
      {t("auto.badge")}
    </ToneBadge>
  );
  const deploy = <span className="text-xs text-muted-foreground">{stack.lastDeployAt ? formatRelative(stack.lastDeployAt) : "–"}</span>;
  const showTile = compact && !inBlock && view !== "cards";

  const cells: Record<string, ReactNode> = {
    name: (
      <div className="flex items-center gap-3">
        {showTile && (
          <IconTile color={host?.color} size="md" className="tilt">
            <Layers />
          </IconTile>
        )}
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Link
              to={href}
              className={cn("rounded-sm font-semibold tracking-tight [overflow-wrap:anywhere] outline-none hover:underline focus-visible:underline focus-visible:ring-2 focus-visible:ring-ring", compact ? "text-[15px]" : "text-sm")}
              aria-label={t("rowOpen", { name: stack.name })}
            >
              {stack.name}
            </Link>
            {stack.definitionHint === "definition-invalid" && <span title={definitionHint}><TriangleAlert role="img" aria-label={definitionHint} className="size-4 text-warning" /></span>}
            {namePeers && <span title={namePeers}><Copy role="img" aria-label={namePeers} className="size-4 text-warning" /></span>}
            {(!compact || inBlock) && <LabelChips labels={stack.labels} size="sm" />}
          </div>
          {((compact && !inBlock) || stack.url || (condensed && !inBlock)) && (
            <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
              {condensed && !inBlock && <HostChip host={host} />}
              {compact && !inBlock && stack.description && <span className="text-xs text-muted-foreground">{dt(stack.description)}</span>}
              {compact && !inBlock && <LabelChips labels={stack.labels} size="sm" />}
              {stack.url && (
                <span className="inline-flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                  <Globe className="size-3 shrink-0 text-info" aria-hidden />
                  <span className="[overflow-wrap:anywhere]">{stack.url.replace(/^https?:\/\//, "")}</span>
                </span>
              )}
            </div>
          )}
        </div>
      </div>
    ),
    status,
    host: <HostChip host={host} />,
    services,
    state: (
      <div className="flex flex-col items-start gap-1">
        {status}
        {services}
      </div>
    ),
    updates: (
      <div className="flex flex-wrap items-center gap-1.5">
        <StackUpdateIndicator stackId={adapter.kind === "http" && !user ? stack.id : undefined} name={stack.name} services={stack.services} gaps={stack.updateGaps} actions={updateActions} quietUnchecked={stackStatus(stack, host) === "stopped"} />
        {auto}
      </div>
    ),
    load: <LoadView values={online ? load : null} memLimitMb={memLimitMb} />,
    ports,
    deploy,
    details: (
      <div className="flex max-w-56 flex-col gap-0.5">
        {ports}
        {deploy}
      </div>
    ),
  };

  return (
    <OverviewRowView
      view={view}
      columns={columns}
      cells={cells}
      menu={menu}
      menuTitle={stack.name}
      pad={pad}
      hostColor={host?.color}
      selected={selected}
      busy={!!stack.busyActionId}
      onClick={rowNav(href).onClick}
      select={selecting ? <Checkbox checked={selected} onCheckedChange={(v) => onSelect(stack.id, v === true)} aria-label={t("select.label", { name: stack.name })} /> : undefined}
      actions={<StackRowActions stack={stack} menu={menu} />}
    />
  );
});
