// Source: docklet-next/issues/806
// Revision: 5503182fade1cbc4891bf62c30a595e1e157d2d5
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original security overview workload card and inventory-owned actions.

import { useState } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import type { ContainerInfo, Host, Stack } from "@/domain/model";
import { workloadKey, workloadPath, type SecurityWorkload } from "@/domain/security-workloads";
import { hasUpdate, summarizeUpdates, updateVisual } from "@/domain/updates";
import { CheckUpdatesButton } from "@/shared/components/updates/check-updates-button";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { findingScopeHref, workloadScopeOf } from "./finding-scope";
import { WorkloadChip } from "./WorkloadChip";
import { STATUS_TIERS, type WorkloadStatus, type workloadStatus } from "./workload-status";

const COLORS = { urgent: "var(--destructive)", high: "var(--orange)", medium: "var(--warning)", none: "var(--lime)" };
const NO_CONTAINERS: readonly ContainerInfo[] = [];
export function WorkloadStatusCard({ status }: { status: ReturnType<typeof workloadStatus> }) {
  const t = useTranslations("security.status");
  return <section className="min-w-0 rounded-xl border p-4">
    <h3 className="mb-3 text-sm font-medium">{t("title")}</h3>
    <p className="text-lg font-semibold">{t("headline", { count: status.segments.urgent, total: status.total })}</p>
    <div aria-hidden className="my-4 flex h-2.5 overflow-hidden rounded-full bg-muted">
      {STATUS_TIERS.map((tier) => <span key={tier} style={{ background: COLORS[tier], width: `${status.total ? status.segments[tier] / status.total * 100 : 0}%` }} />)}
    </div>
    <ul className="flex flex-wrap gap-x-4 gap-y-2 text-xs">
      {STATUS_TIERS.map((tier) => <li key={tier} className="flex items-center gap-1.5"><span aria-hidden className="size-2 rounded-full" style={{ background: COLORS[tier] }} />{t(`segments.${tier}`, { count: status.segments[tier] })}</li>)}
    </ul>
    {status.partlyScanned > 0 && <p className="mt-3 text-xs text-muted-foreground">{t("partly", { count: status.partlyScanned })}</p>}
  </section>;
}

export function FixFirstActions({ workload: w, stacks, containers = NO_CONTAINERS }: { workload: SecurityWorkload; stacks: readonly Stack[]; containers?: readonly ContainerInfo[] }) {
  const t = useTranslations("security.status"), workloadText = useTranslations("security.workload"), adapter = useAdapter();
  const cap = useCapability(w.kind === "stack" ? "checkUpdates" : "installContainerUpdate", { kind: w.kind, id: w.id });
  const stack = w.kind === "stack" ? stacks.find((s) => s.id === w.id) : undefined;
  const container = w.kind === "container" ? containers.find((c) => c.id === w.id) : undefined;
  const inventory = stack ?? container;
  const stale = !inventory || !!inventory.inventory?.stale;
  const known = !stale && (stack ? stack.services.some((s) => hasUpdate(s.update)) : !!container && hasUpdate(container.update));
  const visual = stale ? "unknown" : stack ? summarizeUpdates(stack.services).visual : container ? (container.update.incomplete && container.update.state === "current" ? "unknown" : updateVisual(container.update)) : "unknown";
  const foreign = w.kind === "container" && !!w.project;
  return <>
    <p className="text-xs text-muted-foreground">{known ? t("updateAvailable") : visual === "current" ? t("updateCurrent") : t("updateUnknown")}</p>
    <div className="flex flex-wrap gap-2">
      {known ? <Button asChild size="sm"><Link to={`${workloadPath(w)}${w.kind === "stack" ? "?tab=overview" : ""}`}>{t("openUpdate")}</Link></Button>
        : foreign ? <Button asChild size="sm" variant="outline"><Link to={workloadPath(w)}>{t("openContainer")}</Link></Button>
        : <CheckUpdatesButton container={w.kind === "container"} owner={w.id} disabled={stale || !cap.available || (w.kind === "stack" ? !adapter.checkStackUpdates : !adapter.checkContainerUpdate)} title={stale ? t("updateUnknown") : cap.reason} check={async () => w.kind === "stack" ? (await adapter.checkStackUpdates!(w.id)) ?? { hasUpdate: false } : adapter.checkContainerUpdate!(w.id)} />}
      <Button asChild variant="outline" size="sm"><Link to={findingScopeHref(workloadScopeOf(w))}>{t("findings")}</Link></Button>
    </div>
    {foreign && !known && <p className="text-xs text-muted-foreground">{workloadText("foreign")}</p>}
  </>;
}

export function FixFirst({ ranked, stacks, containers, hosts }: { ranked: WorkloadStatus[]; stacks: readonly Stack[]; containers?: readonly ContainerInfo[]; hosts: ReadonlyMap<string, Host> }) {
  const t = useTranslations("security.status");
  const [expanded, setExpanded] = useState(false);
  const multiHost = hosts.size > 1;
  return <section className="mt-4 min-w-0 rounded-xl border p-4">
    <h3 className="mb-3 text-sm font-medium">{t("fixFirst")}</h3>
    {!ranked.length && <p className="text-sm text-muted-foreground">{t("empty")}</p>}
    <ol className="flex flex-col gap-4">
      {(expanded ? ranked : ranked.slice(0, 5)).map((r) => <li key={workloadKey(r.workload)} className="flex min-w-0 flex-col gap-2 border-t pt-3 first:border-0 first:pt-0">
        <div className="flex flex-wrap items-center gap-2"><WorkloadChip workload={r.workload} />
          {multiHost && <span className="text-xs text-muted-foreground">{hosts.get(r.workload.hostId)?.name ?? r.workload.hostId}</span>}
          <ToneBadge tone={r.tier === "urgent" ? "err" : r.tier === "high" ? "orange" : "warn"}>{t(`badges.${r.exploited ? "exploited" : r.tier === "urgent" ? "critical" : r.tier}`)}</ToneBadge>
        </div>
        <p className="text-xs">{t("counts", r.counts)}{r.partlyScanned && ` · ${t("partlyRow")}`}</p>
        <FixFirstActions workload={r.workload} stacks={stacks} containers={containers} />
      </li>)}
    </ol>
    {ranked.length > 5 && <Button variant="ghost" size="sm" className="mt-3" onClick={() => setExpanded(!expanded)}>{expanded ? t("showLess") : t("showAll", { count: ranked.length })}</Button>}
  </section>;
}
