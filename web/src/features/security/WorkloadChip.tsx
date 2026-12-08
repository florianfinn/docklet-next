// Source: docklet-next/issues/807
// Revision: ce76f788b01dac4b76510afb0e16cdf8cd17509c
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original M55 #807 stack and container link chip.

import { ArrowUpRight, Box, Layers } from "lucide-react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { workloadLabel, workloadPath, type SecurityWorkload } from "@/domain/security-workloads";
import { cn } from "@/shared/lib/utils";

/**
 * Link chip to the stack or container page. Stacks use the accent tone, containers violet; containers of
 * Compose projects that Docklet does not manage get a dashed neutral edge.
 */
export function WorkloadChip({ workload, className }: { workload: SecurityWorkload; className?: string }) {
  const t = useTranslations("security.workload");
  const foreign = workload.kind === "container" && !!workload.project;
  const label = workloadLabel(workload);
  const Icon = workload.kind === "stack" ? Layers : Box;
  return (
    <Link
      to={workloadPath(workload)}
      data-workload={workload.kind}
      data-foreign={foreign || undefined}
      data-tone={workload.kind === "stack" ? "accent" : foreign ? "gray" : "violet"}
      aria-label={t(workload.kind === "stack" ? "openStack" : "openContainer", { name: label })}
      title={foreign ? `${workload.name} · ${t("foreign")}` : workload.name}
      className={cn(
        "inline-flex h-6 max-w-full min-w-0 items-center gap-1 rounded-full border border-(--tone)/35 bg-(--tone)/12 px-2 text-xs font-semibold text-(--tone-text) transition-colors hover:bg-(--tone)/22 focus-visible:outline-2 focus-visible:outline-ring",
        foreign && "border-dashed",
        className,
      )}
    >
      <Icon aria-hidden className="size-3.5 shrink-0" />
      <span className="truncate">{label}</span>
      <ArrowUpRight aria-hidden className="size-3 shrink-0 opacity-70" />
    </Link>
  );
}
