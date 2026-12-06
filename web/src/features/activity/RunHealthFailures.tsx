// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original named wait failures and admin-only live probe diagnostics; #782 one-shot timeout wording.

import { useContext } from "react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";
import { useStack, useContainerHealth } from "@/data/queries";
import { useAdapter } from "@/data/use-adapter";
import { useIsUser } from "@/data/use-principal";
import type { ActionRun } from "@/domain/model";
import { deployServicesOf, type DeployServiceRow } from "./deploy-services";
import { safeProbeOutput } from "./probe-output";
import { RunLeaveContext } from "./run-leave";

function LiveProbe({ containerId }: { containerId?: string }) {
  const t = useTranslations("activity.healthFailure");
  const health = useContainerHealth(containerId, true);
  const failed = health.data?.probes.filter((probe) => probe.exitCode !== 0).toSorted((a, b) => (b.start ?? "").localeCompare(a.start ?? ""))[0];
  if (!failed) return null;
  const line = t("probe", { code: failed.exitCode, output: safeProbeOutput(failed.output) });
  return <p className="font-mono [overflow-wrap:anywhere]" data-slot="failure-probe">{line.length > 240 ? `${line.slice(0, 239)}…` : line}</p>;
}


function AdminHealthFailure({ stackId, row }: { stackId: string; row: DeployServiceRow }) {
  const t = useTranslations("activity.healthFailure");
  const leave = useContext(RunLeaveContext);
  const stack = useStack(stackId);
  const containerId = stack.data?.services.find((service) => service.name === row.name)?.containerId;
  return <>
    <Link className="underline" to={`/stacks/${encodeURIComponent(stackId)}?tab=health&service=${encodeURIComponent(row.name)}`} onClick={leave}>{t("link")}</Link>
    <LiveProbe key={containerId} containerId={containerId} />
  </>;
}

export function RunHealthFailures({ run }: { run: ActionRun }) {
  const t = useTranslations("activity.serviceStages.summary");
  const stages = useTranslations("activity.serviceStages");
  const user = useIsUser(), adapter = useAdapter();
  const services = deployServicesOf(run)?.services;
  const rows = services?.rows.filter((row) => row.failure);
  if (!services || !rows?.length) return null;
  // The producer lists failing services first; when they fill the capped list, more may be hidden.
  const hidden = services.truncated === true && rows.length === services.rows.length;
  const admin = !user && (adapter.kind === "http" || adapter.kind === "demo");
  return <ul className="mt-2 grid gap-2">{rows.map((row) => <li key={row.name}>
    <p>{row.name}: {row.failure === "exited" ? t(row.exitCode === undefined ? "exitedUnknown" : "exited", { code: row.exitCode ?? 0 }) : t(row.failure === "timeout" && row.oneShot ? "notCompleted" : row.failure!)}</p>
    {admin && run.stackId && <AdminHealthFailure stackId={run.stackId} row={row} />}
  </li>)}{hidden && <li data-slot="failures-truncated">{stages("failuresTruncated")}</li>}</ul>;
}
