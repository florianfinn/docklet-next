// Source: docklet-next/issues/341
// Revision: 89f69980c01d08714ce96c49365fb19065e3d6ba
// Retrieved: 2026-11-05
// License: Apache-2.0
// Deviations: Original approved connected update settings and policy table. M24 S6: observed recovery and update UI follow-ups. Policies grouped per host, collapsed by default; job links focus their anchors; hub and agent release update beside the host version cards.

import { UpdateEverything } from "./UpdateEverything";
import { AdapterOutcomeError, unavailable } from "@/data/capability";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocale, useTranslations } from "use-intl";
import { startPresented } from "@/features/activity/run-presentation";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/shared/ui/tooltip";
import { Info } from "lucide-react";
import { Box, ChevronDown, Layers } from "lucide-react";
import { Fragment, useRef, useState } from "react";
import { useHashFocus } from "@/shared/hooks/use-hash-focus";
import type { StackUpdatePolicy } from "@/domain/stack-updates";
import { cn } from "@/shared/lib/utils";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/shared/ui/collapsible";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { useHosts } from "@/data/queries";
import type { Host } from "@/domain/model";
import type { UpdateSettings } from "@/domain/settings";
import { UPDATE_CHECK_ANCHOR, UPDATE_POLICIES_ANCHOR } from "@/domain/job-links";
import { PolicyControl } from "@/shared/components/updates/policy-control";
import { useUpdateAction } from "@/shared/components/updates/use-update-action";
import { HostChip } from "@/shared/components/host-chip";
import { OverviewTable, OverviewRowView } from "@/shared/components/overview/overview-table";
import { QueryError } from "@/shared/components/page";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { Button } from "@/shared/ui/button";
import { Input } from "@/shared/ui/input";
import { Switch } from "@/shared/ui/switch";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/shared/ui/select";
import { Field, FieldLabel, FieldDescription, FieldGroup } from "@/shared/ui/field";
import { SettingsForm } from "../SettingsForm";
import { useSectionDraft } from "../use-section-draft";
import { NotificationsPointer } from "../notifications/NotificationsPointer";
import { HostUpdateSettings } from "./LiveUpdatesSection";

function PolicyHelp({ label, text }: { label: string; text: string }) {
  return <span className="inline-flex items-center gap-1">{label}<Tooltip><TooltipTrigger asChild><Button type="button" variant="ghost" size="icon-sm" aria-label={label}><Info aria-hidden className="size-3" /></Button></TooltipTrigger><TooltipContent className="max-w-80">{text}</TooltipContent></Tooltip></span>;
}
function PoliciesTable({ hosts, timeZone }: { hosts: Host[]; timeZone: string }) {
  const adapter = useAdapter();
  const queries = useQueries({ queries: hosts.map((host) => ({ queryKey: ["stack", "update-policies", host.id], queryFn: async () => {
    const cap = await adapter.getCapability("listUpdatePolicies", { kind: "host", id: host.id });
    if (!cap.available) throw unavailable("listUpdatePolicies", { kind: "host", id: host.id }, cap.disabledReasonCode);
    return adapter.listUpdatePolicies!(host.id);
  } })) });
  return <>
    {queries.map((q, i) => <Fragment key={hosts[i]!.id}>
      {q.isError && <div><HostChip host={hosts[i]!} /><QueryError error={q.error} onRetry={q.error instanceof AdapterOutcomeError && q.error.outcome.kind === "not-available" ? undefined : () => void q.refetch()} /></div>}
      {/* A failed background read keeps the cached group mounted, with its open state and pending saves. */}
      {!(q.isError && !q.data) && q.data?.length !== 0 && <HostPolicies host={hosts[i]!} policies={q.data} timeZone={timeZone} saved={() => { void q.refetch(); }} />}
    </Fragment>)}
  </>;
}
/** One collapsible group per host, closed by default so long fleets stay scannable. */
function HostPolicies({ host, policies, timeZone, saved }: { host: Host; policies?: StackUpdatePolicy[]; timeZone: string; saved: () => void }) {
  const t = useTranslations("settings.updates"), [open, setOpen] = useState(false);
  return <Collapsible open={open} onOpenChange={setOpen} className="rounded-xl border">
    <CollapsibleTrigger asChild><Button type="button" variant="ghost" className="h-auto w-full justify-start gap-2 px-3 py-2">
      <ChevronDown aria-hidden className={cn("size-4 shrink-0 transition-transform", open && "rotate-180")} />
      <HostChip host={host} className="text-sm font-medium text-foreground" />
      {policies && <span className="text-xs font-normal text-muted-foreground">{t("hostTargets", { count: policies.length, scheduled: policies.filter((p) => p.mode === "scheduled").length })}</span>}
    </Button></CollapsibleTrigger>
    {/* Closed groups stay mounted (hidden) so a pending policy save keeps its state. */}
    <CollapsibleContent forceMount hidden={!open} className="min-w-0 px-3 pb-3">
      <OverviewTable fitKey={`update-policies|${host.id}`} columns={() => [
        { id: "name", label: t("target"), className: "min-w-40" },
        { id: "mode", label: t("mode"), wide: true, head: <PolicyHelp label={t("mode")} text={t("modeHelp")} /> },
        { id: "window", label: t("window"), head: <PolicyHelp label={t("window")} text={t("windowHelp")} /> },
      ]} selecting={false} actionsLabel="" listLabel={`${t("table")}: ${host.name}`} dense>
        {(view, columns) => (policies ?? []).map((p) => <PolicyControl key={`${host.id}:${p.targetKind}:${p.targetId}`} policy={p} timeZone={timeZone} saved={saved} render={(mode, window) => <OverviewRowView view={view} columns={columns} pad="py-3" hostColor={host.color} actions={null} cells={{
          name: <span className="inline-flex min-w-0 items-center gap-2 break-all font-medium">{p.targetKind === "stack" ? <Layers className="size-4 shrink-0" /> : <Box className="size-4 shrink-0" />}{p.targetName}</span>, mode, window,
        }} />} />)}
      </OverviewTable>
    </CollapsibleContent>
  </Collapsible>;
}
function UpdateForm({ value, refresh }: { value: UpdateSettings & { timeZone: string; nextRun?: string; projectionUnavailable?: boolean }; refresh: () => Promise<unknown> }) {
  const adapter = useAdapter(), t = useTranslations("settings.updates"), common = useTranslations("common.stackUpdates"), locale = useLocale();
  const client = useQueryClient();
  const draft = useSectionDraft<UpdateSettings>({ interval: value.interval, notify: value.notify, minimumAgeDays: value.minimumAgeDays }), d = draft.draft!;
  const savedAgeInvalid = Number.isNaN(value.minimumAgeDays);
  const validAge = Number.isInteger(d.minimumAgeDays) && d.minimumAgeDays >= 0 && d.minimumAgeDays <= 90;
  // Interval and notify are settings writes; only "Check all now" needs the check job grant.
  const cap = useCapability("saveSettings"), check = useCapability("checkAllUpdates"), action = useUpdateAction(), hosts = useHosts();
  // Scheduled-job links focus the check box or the policy groups once the settings and the first host read have settled.
  // The latch keeps a failed first read focusing the section with its retry, and later reads or retries never refocus it.
  const checkRef = useRef<HTMLDivElement>(null), policiesRef = useRef<HTMLElement>(null);
  const [hostsSettled, setHostsSettled] = useState(false);
  if (!hostsSettled && !hosts.isPending) setHostsSettled(true);
  useHashFocus(UPDATE_CHECK_ANCHOR, checkRef);
  useHashFocus(UPDATE_POLICIES_ANCHOR, policiesRef, hostsSettled);
  return <SettingsForm title={t("title")} dirty={draft.dirty} valid={cap.available && validAge} onDiscard={draft.reset} onSave={async () => { await adapter.saveSettings("updates", d); draft.commit(d); await Promise.all([refresh(), ...["stack", "container", "schedule"].map((key) => client.invalidateQueries({ queryKey: [key] }))]); }}>
    <FieldGroup><div ref={checkRef} id={UPDATE_CHECK_ANCHOR} tabIndex={-1} className="scroll-mt-24 rounded-xl border bg-muted/20 p-4 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
      <Field><FieldLabel htmlFor="update-interval">{t("interval")}</FieldLabel><Select value={d.interval} disabled={!cap.available} onValueChange={(interval) => draft.patch({ interval: interval as UpdateSettings["interval"] })}><SelectTrigger id="update-interval" className="w-auto"><SelectValue /></SelectTrigger><SelectContent><SelectGroup>{(["6h", "12h", "24h"] as const).map((v) => <SelectItem value={v} key={v}>{t(`intervals.${v}`)}</SelectItem>)}</SelectGroup></SelectContent></Select><FieldDescription>{t("defaultMode")}</FieldDescription></Field>
      <p className="my-3 text-xs">{common("next")}: {value.projectionUnavailable ? common("unavailable") : value.nextRun ? new Intl.DateTimeFormat(locale, { timeZone: value.timeZone, dateStyle: "medium", timeStyle: "short" }).format(new Date(value.nextRun)) : common("unknown")} · {value.timeZone}</p>
      <Button type="button" variant="outline" disabled={!check.available || action.busy} title={check.reason} onClick={() => void action.run(() => startPresented({ stackId: "", kinds: new Set(["check-updates"]) }, "toast", () => adapter.checkAllUpdates!()), () => { void refresh(); })}>{t("checkNow")}</Button>
      {action.error && <p role="alert">{action.error}</p>}
    </div>
    <Field>
      <FieldLabel htmlFor="update-minimum-age">{t("minimumAge")}</FieldLabel>
      <Input id="update-minimum-age" type="number" min={0} max={90} step={1}
        value={Number.isNaN(d.minimumAgeDays) ? "" : d.minimumAgeDays} disabled={!cap.available}
        aria-describedby={savedAgeInvalid ? "update-minimum-age-invalid update-minimum-age-help" : "update-minimum-age-help"}
        aria-invalid={!validAge} onChange={(event) => draft.patch({ minimumAgeDays: event.target.valueAsNumber })} />
      {savedAgeInvalid ? <FieldDescription id="update-minimum-age-invalid" className="text-warning">{t("minimumAgeSavedInvalid")}</FieldDescription> : null}
      <FieldDescription id="update-minimum-age-help">{t("minimumAgeHelp")}</FieldDescription>
    </Field>
    <Alert><AlertDescription>{t("noRollback")}</AlertDescription></Alert>
    <Field orientation="horizontal"><Switch id="update-notify" checked={d.notify} disabled={!cap.available} onCheckedChange={(notify) => draft.patch({ notify })} /><div><FieldLabel htmlFor="update-notify">{t("notify")}</FieldLabel><FieldDescription>{t("notifyHint")}</FieldDescription></div></Field>
    <section ref={policiesRef} id={UPDATE_POLICIES_ANCHOR} tabIndex={-1} className="flex min-w-0 scroll-mt-24 flex-col gap-4 rounded-lg outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"><h3 className="text-sm font-semibold">{t("table")}</h3>{hosts.isError && <QueryError error={hosts.error} onRetry={() => void hosts.refetch()} />}{hosts.data && <PoliciesTable hosts={hosts.data} timeZone={value.timeZone} />}<p className="text-xs text-muted-foreground">{t("excluded")}</p></section>
    <NotificationsPointer />
    <section aria-labelledby="docklet-version" className="flex min-w-0 flex-col gap-3"><h3 id="docklet-version" className="text-sm font-semibold">{t("fleet.heading")}</h3><div><UpdateEverything /></div>
    {hosts.data?.map((h) => <HostUpdateSettings key={h.id} hostId={h.id} name={h.name} host={h} />)}</section>
    </FieldGroup>
  </SettingsForm>;
}
export function ConnectedUpdatesSection() {
  const adapter = useAdapter(), cap = useCapability("saveSettings"), t = useTranslations("common.stackUpdates");
  const query = useQuery({ queryKey: ["settings", "updates"], queryFn: () => adapter.getUpdateSettings!(), enabled: cap.available && !!adapter.getUpdateSettings });
  if (!cap.available) return <p role="status">{cap.reason}</p>;
  if (query.isError) return <QueryError error={query.error} onRetry={() => void query.refetch()} />;
  if (!query.data) return <p aria-busy="true">{t("loading")}</p>;
  return <UpdateForm value={query.data} refresh={query.refetch} />;
}
