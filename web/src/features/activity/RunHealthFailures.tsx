// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original named wait failures and admin-only live probe diagnostics.

import { Link } from "react-router";
import { useTranslations } from "use-intl";
import { useStack, useContainerHealth } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import { useIsUser } from "@/data/use-principal";
import type { ActionRun } from "@/domain/model";
import { closeActionDialog } from "./action-dialog-store";
import { activityStore } from "./activity-store";
import { deployServicesOf, type DeployServiceRow } from "./deploy-services";

/** Redact before collapsing/truncating, so a cut never exposes part of a secret. */
export function safeProbeOutput(output: string): string {
  return output
    .replace(/([a-z][a-z0-9+.-]*:\/\/)[^\s/@]+@/gi, "$1•••@")
    .replace(/(Authorization\s*:\s*)[^\r\n]*/gi, "$1•••")
    .replace(/((?:token|password)\s*=\s*)(?:"[^"]*"|'[^']*'|[^\s&;]+)/gi, "$1•••")
    .replace(/\s+/g, " ").trim();
}

function LiveProbe({ containerId }: { containerId?: string }) {
  const t = useTranslations("activity.healthFailure");
  const health = useContainerHealth(containerId, true);
  const failed = health.data?.probes.filter((probe) => probe.exitCode !== 0).toSorted((a, b) => (b.start ?? "").localeCompare(a.start ?? ""))[0];
  if (!failed) return null;
  const line = t("probe", { code: failed.exitCode, output: safeProbeOutput(failed.output) });
  return <p className="font-mono [overflow-wrap:anywhere]" data-slot="failure-probe">{line.length > 240 ? `${line.slice(0, 239)}…` : line}</p>;
}

// The link leaves the run view: the modal dialog and the activity centre must not cover the Health tab.
function leaveRun() {
  closeActionDialog();
  activityStore.set((s) => ({ ...s, open: false }));
}

function AdminHealthFailure({ stackId, row }: { stackId: string; row: DeployServiceRow }) {
  const t = useTranslations("activity.healthFailure");
  const stack = useStack(stackId);
  const containerId = stack.data?.services.find((service) => service.name === row.name)?.containerId;
  return <>
    <Link className="underline" to={`/stacks/${encodeURIComponent(stackId)}?tab=health&service=${encodeURIComponent(row.name)}`} onClick={leaveRun}>{t("link")}</Link>
    <LiveProbe key={containerId} containerId={containerId} />
  </>;
}

export function RunHealthFailures({ run }: { run: ActionRun }) {
  const t = useTranslations("activity.serviceStages.summary");
  const user = useIsUser(), adapter = useAdapter();
  const rows = deployServicesOf(run)?.services.rows.filter((row) => row.failure);
  if (!rows?.length) return null;
  const admin = !user && (adapter.kind === "http" || adapter.kind === "demo");
  return <ul className="mt-2 grid gap-2">{rows.map((row) => <li key={row.name}>
    <p>{row.name}: {row.failure === "exited" ? t(row.exitCode === undefined ? "exitedUnknown" : "exited", { code: row.exitCode ?? 0 }) : t(row.failure!)}</p>
    {admin && run.stackId && <AdminHealthFailure stackId={run.stackId} row={row} />}
  </li>)}</ul>;
}
