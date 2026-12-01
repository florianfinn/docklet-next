// Source: docklet-next/issues/724
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original read-only row for runtime-only Compose projects under Stacks → Updates.

import { Layers } from "lucide-react";
import { memo, type ReactNode } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import type { Host, Stack } from "@/domain/model";
import { HostChip } from "@/shared/components/host-chip";
import { OverviewRowView, type OverviewColumn } from "@/shared/components/overview/overview-table";
import { IconTile } from "@/shared/components/tone";
import { StackUpdateIndicator } from "@/shared/components/updates/update-indicator";
import type { FitView } from "@/shared/lib/fit-view";
import type { OverviewMode } from "@/shared/preferences/preferences-store";
import { Badge } from "@/shared/ui/badge";

import { containerHref } from "../../containers/container-links";
import { StackStatusBadge } from "../StackStatusBadge";

interface RuntimeOnlyStackRowProps {
  stack: Stack;
  host: Host | undefined;
  mode: OverviewMode;
  view: FitView;
  columns: OverviewColumn[];
  /** Keeps the selection column aligned; the row itself is never selectable. */
  selecting: boolean;
  inBlock?: boolean;
}

/** A Compose project Docklet does not track: no stack page, selection, menu, hide or update action. */
export const RuntimeOnlyStackRow = memo(function RuntimeOnlyStackRow({ stack, host, mode, view, columns, selecting, inBlock }: RuntimeOnlyStackRowProps) {
  const t = useTranslations("stacks");
  const compact = mode === "compact";
  const pad = inBlock ? (compact ? "py-2.5" : "py-1") : compact ? "py-3.5" : "py-1.5";
  const status = <StackStatusBadge stack={stack} host={host} />;
  const services = (
    <ul className="flex flex-wrap gap-x-2 gap-y-1 text-xs">
      {stack.services.map((service) => (
        <li key={service.containerId ?? `${service.name}|${service.image.repository}:${service.image.tag}`}>
          {service.containerId ? (
            <Link to={containerHref(service.containerId)} onClick={(event) => event.stopPropagation()} className="rounded-sm underline-offset-2 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring" aria-label={t("runtimeOnly.service", { name: service.name, container: service.containerName ?? service.name })}>
              {service.name}
            </Link>
          ) : (
            <span>{service.name}</span>
          )}
        </li>
      ))}
    </ul>
  );
  const none = <span className="text-xs text-muted-foreground">–</span>;
  const cells: Record<string, ReactNode> = {
    name: (
      <div className="flex items-center gap-3">
        {compact && !inBlock && view !== "cards" && (
          <IconTile color={host?.color} size="md">
            <Layers />
          </IconTile>
        )}
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className={compact ? "text-[15px] font-semibold tracking-tight [overflow-wrap:anywhere]" : "text-sm font-semibold tracking-tight [overflow-wrap:anywhere]"}>{stack.name}</span>
            <Badge variant="outline" title={t("runtimeOnly.hint")}>{t("runtimeOnly.badge")}</Badge>
          </div>
          {view === "condensed" && !inBlock && <HostChip host={host} />}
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
    updates: <StackUpdateIndicator name={stack.name} services={stack.services} gaps={stack.updateGaps} projectPending={stack.projectPending} />,
    load: none,
    ports: none,
    auto: none,
    deploy: none,
    details: none,
  };
  return <OverviewRowView view={view} columns={columns} cells={cells} menuTitle={stack.name} pad={pad} hostColor={host?.color} className="cursor-default" select={selecting ? <span aria-hidden /> : undefined} actions={null} />;
});
