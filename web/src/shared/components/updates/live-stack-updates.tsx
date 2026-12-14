// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5cb649fa7d72146ff0a078f5d6c7ea5c5b3e8454
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Original live update UI for issue #231. A binding refusal the stack page already explains is not repeated.

import { PolicyCandidates } from "./policy-candidates";
import { PolicyControl } from "./policy-control";
import { useHubTimeZone } from "@/shared/hooks/use-hub-time-zone";
import { formatDateTime } from "@/domain/format";

import { useState, type ReactNode } from "react";

import { useQuery } from "@tanstack/react-query";
import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { AdapterOutcomeError } from "@/data/capability";
import type { UpdatePoint } from "@/domain/stack-updates";
import { useImageError } from "@/features/images/use-image-error";
import { Button } from "@/shared/ui/button";

import { StackUpdateDialog } from "./stack-update-dialog";
import { RestorePointState } from "./restore-point-state";
import { DeletePointDialog } from "./delete-point-dialog";
import { UpdateUnavailable } from "./live-state";

/** `explained`: the stack page's binding notice already names why updates are refused. */
export function LiveStackUpdates({ stackId, explained = false, recordBaseline }: { stackId: string; explained?: boolean; recordBaseline?: ReactNode }) {
  const adapter = useAdapter(), t = useTranslations("common.stackUpdates"), errorText = useImageError();
  const read = useCapability("getAutoUpdatePolicy", { kind: "stack", id: stackId });
  const policy = useQuery({ queryKey: ["stack", stackId, "update-policy"], queryFn: () => adapter.getAutoUpdatePolicy!(stackId), enabled: read.available && !!adapter.getAutoUpdatePolicy });
  const timeZone = useHubTimeZone();
  const baselineRead = useCapability("getUpdateBaseline", { kind: "stack", id: stackId });
  const baseline = useQuery({ queryKey: ["stack", stackId, "update-baseline"], queryFn: () => adapter.getUpdateBaseline!(stackId), enabled: baselineRead.available && !!adapter.getUpdateBaseline });
  const p = read.available && !policy.isError ? policy.data : undefined;
  return <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 text-xs">
    <dt className="text-muted-foreground">{t("policyLabel")}</dt>
    <dd className="min-w-0">
      {!read.available ? <UpdateUnavailable reason={read.reason} /> : policy.isError ? <p role="alert">{errorText(policy.error)}</p> : p ? <>
        <PolicyControl policy={p} timeZone={timeZone} saved={() => { void policy.refetch(); }} />
        {p.stale && <p className="mt-1 text-muted-foreground">{t("stale")}</p>}
      </> : t("loading")}
    </dd>
    <dt className="text-muted-foreground">{t("baselineLabel")}</dt>
    <dd className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      {!baselineRead.available ? <UpdateUnavailable reason={baselineRead.reason} />
        : baseline.isError ? explained && bindingRefusal(baseline.error) ? t("unknown") : <p role="alert">{errorText(baseline.error)}</p>
          : !baseline.data ? t("loading")
            : baseline.data.available ? t("baselineAvailable")
              : <p role="status">{errorText(baseline.data.code ?? "update.baseline-unavailable")}</p>}
      {recordBaseline}
    </dd>
    {p && <>
      <dt className="text-muted-foreground">{t("lastRunLabel")}</dt>
      <dd className="min-w-0">
        <p>{t("checked")}: {p.checkedAt ? formatDateTime(p.checkedAt) : t("unknown")} {p.code && errorText(p.code)}</p>
        <p>{t("applied")}: {p.applyCheckedAt ? formatDateTime(p.applyCheckedAt) : t("unknown")} {p.applyCode && errorText(p.applyCode)}</p>
        {p.bookkeepingCode && <p role="status">{errorText(p.bookkeepingCode)}</p>}
      </dd>
      <dt className="text-muted-foreground">{t("notificationLabel")}</dt>
      <dd className="min-w-0"><PolicyCandidates policy={p} timeZone={timeZone} compact /></dd>
    </>}
  </dl>;
}
function bindingRefusal(error: unknown) {
  return error instanceof AdapterOutcomeError && error.outcome.kind === "error" && error.outcome.code === "update.image-binding-unsupported";
}
export function LiveRestorePoints({ stackId }: { stackId: string }) {
  const adapter = useAdapter(), t = useTranslations("common.stackUpdates"), errorText = useImageError();
  const read = useCapability("listRestorePoints", { kind: "stack", id: stackId });
  const query = useQuery({ queryKey: ["stack", stackId, "update-points"], queryFn: () => adapter.listRestorePoints!(stackId), enabled: read.available && !!adapter.listRestorePoints });
  const [selected, setSelected] = useState<{ stackId: string; point: UpdatePoint }>(), [deleting, setDeleting] = useState<{ stackId: string; point: UpdatePoint }>();
  const remove = useCapability("deleteRestorePoint", { kind: "stack", id: stackId });
  const refresh = async () => { const result = await query.refetch(); if (result.isError) throw result.error; return result.data!; };
  const restore = useCapability("restoreRestorePoint", { kind: "stack", id: stackId }), baselineRead = useCapability("getUpdateBaseline", { kind: "stack", id: stackId });
  return <section className="flex flex-col gap-3"><p>{t("noData")}</p>{!read.available ? <UpdateUnavailable reason={read.reason} /> : query.isError ? <p role="alert">{errorText(query.error)}</p> : !query.data ? <p>{t("loading")}</p> : !query.data.length ? <p>{t("noPoints")}</p> : query.data.map((point) => <article className="rounded-lg border p-3" key={point.id}>
    <time dateTime={point.createdAt}>{formatDateTime(point.createdAt)}</time><RestorePointState point={point} /><p>{t(point.sourceState === "partial-source" ? "partial" : "snapshot")}</p>{point.images.map((i) => <p key={i.service}>{i.service}: {i.reference} · {t(i.present ? i.running ? "running" : "stopped" : "absent")}</p>)}
    {point.code && <p>{errorText(point.code)}</p>}<Button variant="outline" disabled={!read.available || !restore.available || !baselineRead.available || !point.available || point.orphaned || point.holdState !== "none"} title={restore.reason ?? baselineRead.reason} onClick={() => setSelected({ stackId, point })}>{t("restore")}</Button>
    <Button variant="outline" disabled={!read.available || !remove.available || point.holdState !== "none"} title={remove.reason ?? read.reason} onClick={() => setDeleting({ stackId, point })}>{t("deletePoint")}</Button>
  </article>)}{selected?.stackId === stackId && <StackUpdateDialog key={`${stackId}:${selected.point.id}`} stackId={stackId} point={selected.point} onClose={() => setSelected(undefined)} />}
    {deleting?.stackId === stackId && <DeletePointDialog key={`${stackId}:${deleting.point.id}:${deleting.point.targetIdentity}`} scope={{ kind: "stack", id: stackId }} point={deleting.point} readError={query.isError ? query.error : undefined} latest={query.data?.find((p) => p.id === deleting.point.id)} refresh={refresh} close={() => setDeleting(undefined)} />}</section>;
}
