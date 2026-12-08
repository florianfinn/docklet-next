// Source: docklet-next/issues/809
// Revision: e153cf3ba6f6c43314e46b4db7f2e134821e6d03
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Shared inventory-owned update actions extracted from FixFirst without changing its defaults.

import { Link } from "react-router";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import type { ContainerInfo, Stack } from "@/domain/model";
import { workloadPath, type SecurityWorkload } from "@/domain/security-workloads";
import { hasUpdate, summarizeUpdates, updateVisual } from "@/domain/updates";
import { CheckUpdatesButton } from "@/shared/components/updates/check-updates-button";
import { Button } from "@/shared/ui/button";
import { findingScopeHref, workloadScopeOf } from "./finding-scope";

const NO_CONTAINERS: readonly ContainerInfo[] = [];
export function FixFirstActions({ workload: w, stacks, containers = NO_CONTAINERS, showStatus = true, showFindings = true, showForeign = true }: { workload: SecurityWorkload; stacks: readonly Stack[]; containers?: readonly ContainerInfo[]; showStatus?: boolean; showFindings?: boolean; showForeign?: boolean }) {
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
    {showStatus && <p className="text-xs text-muted-foreground">{known ? t("updateAvailable") : visual === "current" ? t("updateCurrent") : t("updateUnknown")}</p>}
    <div className="flex flex-wrap gap-2">
      {known ? <Button asChild size="sm"><Link to={`${workloadPath(w)}${w.kind === "stack" ? "?tab=overview" : ""}`}>{t("openUpdate")}</Link></Button>
        : foreign ? <Button asChild size="sm" variant="outline"><Link to={workloadPath(w)}>{t("openContainer")}</Link></Button>
        : <CheckUpdatesButton container={w.kind === "container"} owner={w.id} disabled={stale || !!stack?.busyActionId || !cap.available || (w.kind === "stack" ? !adapter.checkStackUpdates : !adapter.checkContainerUpdate)} title={stale ? t("updateUnknown") : cap.reason} check={async () => w.kind === "stack" ? (await adapter.checkStackUpdates!(w.id)) ?? { hasUpdate: false } : adapter.checkContainerUpdate!(w.id)} />}
      {showFindings && <Button asChild variant="outline" size="sm"><Link to={findingScopeHref(workloadScopeOf(w))}>{t("findings")}</Link></Button>}
    </div>
    {showForeign && foreign && !known && <p className="text-xs text-muted-foreground">{workloadText("foreign")}</p>}
  </>;
}
