// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5cb649fa7d72146ff0a078f5d6c7ea5c5b3e8454
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Original live update UI for issue #231. M24 S6: observed recovery and update UI follow-ups. M34 #546: one blocking reason and a deploy action. M35 #555: close on admission, revision-bound restore without hash text. A binding refusal replaces the generic baseline error and the service selection. M60 #841: effective per-service selection strategy and source. M60 #840: env-write opt-in draft for the selected service. M63 #871: per-service check states while the update prepares. M64 #533: drift-unavailable notice and consent. #880: the baseline read names an unreadable input. A single pending update starts without the dialog.

import { EnvWriteAction } from "./env-write-action";
import { DriftUnavailableText, ImageDriftNotice, ImageDriftRows } from "./image-drift";

import { InfoHint } from "@/shared/components/info-hint";
import { RUN_DIALOG_FRAME } from "@/shared/components/dialog-layout";
import type { Service } from "@/domain/model";
import { hasUpdate, shownUpdates, startsDirectly } from "@/domain/updates";
import { formatDateTime } from "@/domain/format";

import { useStack, useStackReadSinceMount } from "@/data/queries";
import { AdapterOutcomeError } from "@/data/capability";
import { LifecycleUnreadableError } from "@/data/lifecycle-unreadable";
import { ProjectEnvUnreadableError } from "@/data/project-env-problem";
import type { ImageBinding } from "@/data/http/update-binding";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/shared/ui/select";
import { BindingRefusal } from "./binding-refusal";
import { StackBindingNotice, blockingBindings, useStackEligibility } from "./stack-binding-notice";
import { useUpdateAction } from "./use-update-action";
import { useUpdatePreparation } from "./use-update-preparation";
import { PreparationRows } from "./preparation-rows";
import { useStackCommands } from "@/shared/hooks/use-stack-commands";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/data/query-keys";
import { toast } from "sonner";
import { useTranslations } from "use-intl";
import { Link, useLocation } from "react-router";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { identityLifetime } from "@/data/identity-lifetime";
import type { LifecycleInput, UpdateEligibility, UpdatePoint } from "@/domain/stack-updates";
import { Loader2Icon } from "lucide-react";
import { Button } from "@/shared/ui/button";
import { Checkbox } from "@/shared/ui/checkbox";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/shared/ui/dialog";
import { useImageError } from "@/features/images/use-image-error";
import { UpdateUnavailable } from "./live-state";
import { UpdateVersions } from "./update-panel";
import { UPDATE_ICON, UPDATE_TONE, useUpdateCopy } from "./update-visuals";

function sameBinding(a: ImageBinding, b: ImageBinding) {
  return a.scope === b.scope && a.reason === b.reason && (a.service ?? "") === (b.service ?? "") && (a.path ?? "") === (b.path ?? "") && (a.variable ?? "") === (b.variable ?? "");
}

/** Stack name and the updates its surface showed at the click (`shownUpdates`). */
type DirectStart = { name: string; shown: string };

/** `direct` starts the update at once: the same checks run behind a toast, and the dialog appears
 * only when they need a decision, the fresh read shows another update, or the host refuses. */
export function StackUpdateDialog({ stackId, point, services: initialServices, autoRestore = false, direct, onClose }: { direct?: DirectStart; stackId: string; point?: UpdatePoint; services?: string[]; autoRestore?: boolean; onClose: () => void }) {
  const stack = useStack(stackId);
  // The hover card has just read the stack or still does; a direct start decides on its own read alone.
  const readSinceClick = useStackReadSinceMount(stackId, direct !== undefined);
  const [service, setService] = useState(initialServices?.[0] ?? "*"), [wholeStackHint, setWholeStackHint] = useState(false);
  const adapter = useAdapter(), t = useTranslations("common.stackUpdates"), errorText = useImageError();
  const read = useCapability("getUpdateBaseline", { kind: "stack", id: stackId });
  const write = useCapability(point ? "restoreRestorePoint" : "installStackUpdates", { kind: "stack", id: stackId });
  const points = useCapability("listRestorePoints", { kind: "stack", id: stackId });
  const redeploy = useCapability("redeployStack", { kind: "stack", id: stackId }), commands = useStackCommands();
  const baseline = useQuery({ queryKey: ["stack", stackId, "update-baseline"], queryFn: () => adapter.getUpdateBaseline!(stackId), enabled: read.available && !!adapter.getUpdateBaseline, staleTime: 0 });
  // A file the stack needs (its .env or an env_file) that Docklet cannot read is named, both in
  // the baseline read before a send and in the refusal after it (M64 A8, #880).
  const unreadableText = (error: unknown) => {
    if (error instanceof ProjectEnvUnreadableError) return t("envUnreadable", { uid: error.uid, gid: error.gid, file: error.file });
    if (!(error instanceof LifecycleUnreadableError)) return undefined;
    const { kind, file } = error.unreadable;
    if (kind === "projects-directory") return t("unreadable.projects-directory");
    if (file === undefined) return t(kind === "beside-stack" ? "unreadable.beside-stack-unnamed" : "unreadable.recorded-input-unnamed");
    return t(kind === "beside-stack" ? "unreadable.beside-stack" : "unreadable.recorded-input", { file });
  };
  const action = useUpdateAction(`${stackId}:${baseline.data?.targetIdentity}:${baseline.data?.savedRevision}:${service}`, undefined, unreadableText);
  const preparation = useUpdatePreparation();
  const data = baseline.data;
  const eligibility = useStackEligibility(stackId, !point);
  const bindingBlocked = !point && blockingBindings(eligibility.bindings, service, eligibility.updatable).length > 0;
  // The binding notice below already explains a matching baseline refusal; a different one stays visible.
  const baselineBinding = baseline.error instanceof AdapterOutcomeError && baseline.error.outcome.kind === "error" ? baseline.error.outcome.binding : undefined;
  const refusedByBinding = !point && !!baselineBinding && eligibility.bindings.some((binding) => sameBinding(binding, baselineBinding));
  const projectRefused = !point && eligibility.bindings.some((binding) => binding.scope === "project");
  // Mutations bind the current, successfully read revision; a status without one is shown only.
  const revisionReady = !baseline.isError && /^[a-f0-9]{64}$/.test(data?.savedRevision ?? "");
  // Consent belongs to one target revision and is dropped whenever that changes or becomes unusable.
  const ackKey = revisionReady ? `${data!.targetIdentity}:${data!.savedRevision}` : undefined;
  const [ack, setAck] = useState(false), [ackFor, setAckFor] = useState(ackKey);
  if (ackFor !== ackKey) { setAckFor(ackKey); setAck(false); }
  // An update without the drift check needs consent bound to the digest the stack read reported.
  const client = useQueryClient(), unavailable = point ? undefined : stack.data?.driftUnavailable;
  const [driftAck, setDriftAck] = useState(false), [driftAckFor, setDriftAckFor] = useState(unavailable?.digest);
  if (driftAckFor !== unavailable?.digest) { setDriftAckFor(unavailable?.digest); setDriftAck(false); }
  const validPoint = !point || (point.available && !point.orphaned && point.holdState === "none" && point.targetIdentity === data?.targetIdentity);
  // An update needs a verified baseline; a restore point carries its own configuration.
  const blocked = !point && !!data && !data.available;
  // A deploy records the baseline but never lifts a binding, so a bound selection offers no deploy.
  const canSend = !bindingBlocked && !eligibility.checking && read.available && write.available && (!point || points.available) && !!data && !blocked && revisionReady && validPoint && (!point || ack) && (!unavailable || driftAck) && !action.busy;
  const heading = useRef<HTMLHeadingElement>(null);
  const close = () => { action.reset(); preparation.reset(); onClose(); };
  // Only this interactive update reads the progress of the attempt it sent; refusals stay synchronous.
  const install = (input: LifecycleInput) => {
    const watch = preparation.start(stackId, input);
    const started = adapter.installStackUpdates(stackId, input);
    started.then(() => watch.stop(false), () => watch.stop(true));
    return started;
  };
  // The service picker and the notice's service shortcut share one gate and one handler.
  // Without a baseline it stays only to reach the approval of a bound service or an unbound one.
  const wholeBlocked = blockingBindings(eligibility.bindings, "*", eligibility.updatable).length > 0;
  const selectable = !point && !projectRefused && (!blocked || wholeBlocked);
  const select = (value: string) => { setService(value); setWholeStackHint(false); action.reset(); preparation.reset(); };
  useEffect(() => identityLifetime(adapter).listen(onClose), [adapter, onClose]);
  const [quiet, setQuiet] = useState(direct !== undefined), [sent, setSent] = useState(false);
  const send = () => action.run(() => { setSent(true); return point ? adapter.restoreRestorePoint(stackId, point.id, { expectedRevision: data!.savedRevision, replaceConfiguration: ack }) : install({ expectedRevision: data!.savedRevision, ...(autoRestore ? { autoRestore: true } : {}), ...(service === "*" ? {} : { services: [service] }), ...(unavailable && driftAck ? { driftUnavailableAccepted: unavailable.digest } : {}) }); }, () => close(), (error) => {
    const code = error instanceof AdapterOutcomeError && error.outcome.kind === "error" ? error.outcome.code : undefined;
    setWholeStackHint(!!code && ["update.service-coupled", "update.image-binding-unsupported"].includes(code));
    // A drift-unavailable refusal carries a fresh reason and digest on the stack read.
    if (code === "compose.drift-unavailable") void client.invalidateQueries({ queryKey: queryKeys.stack(stackId) });
  });
  // A direct start decides on settled reads only; anything but the clean single update shown at the click opens the dialog.
  const settled = readSinceClick !== undefined && !read.pending && !write.pending && !eligibility.checking && !eligibility.isFetching && !baseline.isFetching;
  // What the page itself has read meanwhile can only stop the start, never justify it.
  const ready = settled && canSend && readSinceClick !== "failed" && startsDirectly(readSinceClick.stack)
    && [readSinceClick.stack, readSinceClick.replaced, stack.data].every((read) => !read || shownUpdates(read.services) === direct?.shown);
  if (quiet && (sent ? !action.pending : settled && !ready)) setQuiet(false);
  const start = useEffectEvent(() => { void send(); });
  useEffect(() => { if (quiet && ready && !sent) start(); }, [quiet, ready, sent]);
  const directName = direct?.name;
  useEffect(() => {
    if (!quiet) return;
    const id = toast.loading(t("startingUpdate", { name: directName! }), { duration: Number.POSITIVE_INFINITY });
    return () => { toast.dismiss(id); };
  }, [quiet, directName, t]);
  if (quiet) return null;
  return <Dialog open onOpenChange={(open) => { if (!open) close(); }}><DialogContent
    className={RUN_DIALOG_FRAME}
    aria-describedby={undefined}
    onOpenAutoFocus={(event) => { event.preventDefault(); heading.current?.focus(); }}
  >
    <DialogHeader>
      <div className="flex items-center gap-1.5">
        <DialogTitle ref={heading} tabIndex={-1}>{t(point ? "restore" : "update")}</DialogTitle>
        <InfoHint title={t("restoreHelpLabel")}>{t(autoRestore ? "updateWithCheckHelp" : "noData")}</InfoHint>
      </div>
    </DialogHeader>
    <div className="-mx-1 grid min-h-0 min-w-0 flex-1 content-start gap-4 overflow-y-auto p-1 [&>*]:min-w-0" data-slot="dialog-body">
    {!read.available || !write.available || (point && !points.available) ? <UpdateUnavailable reason={read.reason ?? write.reason ?? points.reason} /> : baseline.isError ? !refusedByBinding && <p role="alert">{unreadableText(baseline.error) ?? errorText(baseline.error)}</p> : !data ? <p>{t("loading")}</p> : <>
      {!data.available && !bindingBlocked && <p role="status">{errorText(data.code ?? "update.baseline-unavailable")}</p>}
      {point && <><p>{t("point", { at: formatDateTime(point.createdAt) })}</p><p>{t(point.sourceState === "partial-source" ? "partial" : "snapshot")}</p>{revisionReady ? <label className="flex min-w-0 items-start gap-2"><Checkbox checked={ack} onCheckedChange={(v) => setAck(v === true)} /><span className="min-w-0 flex-1">{t("replace")}</span></label> : <p role="status">{t("restoreNeedsRevision")}</p>}</>}
    </>}
    {selectable && <Select value={service} onValueChange={select}><SelectTrigger aria-label={t("update")}><SelectValue /></SelectTrigger><SelectContent><SelectGroup><SelectItem value="*">{t("update")}</SelectItem>{(stack.data?.services ?? []).map((s) => <SelectItem key={s.name} value={s.name}>{t("service", { name: s.name })}</SelectItem>)}</SelectGroup></SelectContent></Select>}
    {!point && <StackBindingNotice stackId={stackId} actions={false} selection={service} onSelectService={selectable ? select : undefined} submitBinding={action.binding} />}
    {!point && stack.data && <ServiceUpdateResults services={stack.data.services} />}
    {!point && <ServiceUpdateStrategies services={eligibility.data?.services ?? []} selection={service} stackId={stackId} />}
    {!point && stack.data && service !== "*" && <EnvWriteAction key={`${stackId}:${service}`} stack={stack.data} service={service} binding={eligibility.data?.services.find(row => row.service === service)?.binding} close={close} />}
    {wholeStackHint && <p role="status">{t("wholeStack")}</p>}
    {stack.data && <><ImageDriftNotice stack={stack.data} /><ImageDriftRows stack={stack.data} /></>}
    {unavailable && <><DriftUnavailableText value={unavailable} /><label className="flex min-w-0 items-start gap-2"><Checkbox checked={driftAck} onCheckedChange={(v) => setDriftAck(v === true)} /><span className="min-w-0 flex-1">{t("driftUnavailable.acknowledge")}</span></label></>}
    {action.binding && <BindingRefusal binding={action.binding} stack={stack.data} rebuild={point !== undefined} />}
    {action.pending && <p role="status" className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground"><Loader2Icon aria-hidden="true" className="size-4 shrink-0 animate-spin" /><span className="min-w-0 flex-1">{t(point ? "preparingRestore" : "preparingUpdate")}</span></p>}
    {!point && preparation.rows && <PreparationRows rows={preparation.rows} />}
    {action.error && !action.binding && <p role="alert">{action.error}</p>}
    </div>
    <div className="flex min-w-0 shrink-0 flex-col-reverse gap-2 sm:flex-row sm:justify-end"><Button variant="outline" onClick={close}>{t("close")}</Button>{blocked ? !bindingBlocked && !eligibility.checking && redeploy.available && <Button onClick={() => { void commands.run(stackId, "redeploy"); close(); }}>{t("deployNow")}</Button> : <Button disabled={!canSend} onClick={() => canSend && void send()}>{action.pending && <Loader2Icon aria-hidden="true" className="animate-spin" />}{t(point ? "restore" : "update")}</Button>}</div>
  </DialogContent></Dialog>;
}
type UpdateRequest = { stackId: string; services?: string[]; autoRestore?: boolean; direct?: DirectStart };
export function StackUpdateDialogController() {
  const adapter = useAdapter(), location = useLocation(), [selection, setSelection] = useState<UpdateRequest & { location: string }>();
  // Direct starts outlive navigation and run side by side; a repeated click joins the pending one.
  const [starts, setStarts] = useState<{ stackId: string; direct: DirectStart }[]>([]);
  useEffect(() => {
    const receive = (event: Event) => {
      const { stackId, services, autoRestore, direct } = (event as CustomEvent<Partial<UpdateRequest> | undefined>).detail ?? {};
      if (typeof stackId !== "string") return;
      if (direct !== undefined) setStarts((rows) => rows.some((row) => row.stackId === stackId) ? rows : [...rows, { stackId, direct }]);
      else setSelection({ stackId, services, autoRestore: autoRestore === true, location: location.key });
    };
    window.addEventListener("docklet:stack-update", receive);
    return () => window.removeEventListener("docklet:stack-update", receive);
  }, [location.key]);
  useEffect(() => identityLifetime(adapter).listen(() => { setSelection(undefined); setStarts([]); }), [adapter]);
  const open = selection?.location === location.key ? selection : undefined;
  return <>
    {starts.map(({ stackId, direct }) => <StackUpdateDialog key={stackId} stackId={stackId} direct={direct} onClose={() => setStarts((rows) => rows.filter((row) => row.stackId !== stackId))} />)}
    {open && <StackUpdateDialog key={`${open.stackId}:${open.services?.join(",") ?? "*"}:${open.autoRestore === true}`} stackId={open.stackId} services={open.services} autoRestore={open.autoRestore} onClose={() => setSelection(undefined)} />}
  </>;
}

/** One list in the look of the update hover card: pending updates first, then services without a result. */
function ServiceUpdateResults({ services }: { services: Service[] }) {
  const t = useTranslations("common.stackUpdates");
  const tu = useTranslations("common.updates");
  const copy = useUpdateCopy();
  const isCurrent = ({ update }: Service) => update.state === "current" && !update.incomplete && !update.stale;
  const current = services.filter(isCurrent);
  const rows = services.filter((service) => !isCurrent(service)).sort((a, b) => Number(hasUpdate(b.update)) - Number(hasUpdate(a.update)));
  if (!services.length) return null;
  return <div className="space-y-2 text-sm">
    {rows.length > 0 && (
      <ul aria-label={t("serviceResults")} className="flex flex-col divide-y divide-border/50">
        {rows.map(({ name, update }) => {
          const { visual, title, desc } = copy(update), Icon = UPDATE_ICON[visual];
          return <li key={name} className="flex min-w-0 items-start gap-2 py-2.5">
            <Icon data-tone={UPDATE_TONE[visual]} className="mt-1 size-3.5 shrink-0 text-(--tone)" aria-hidden />
            <span className="w-24 shrink-0 font-medium [overflow-wrap:anywhere]">{name}</span>
            {hasUpdate(update)
              ? <span className="min-w-0 flex-1"><UpdateVersions update={update} className="flex-wrap" /><span className="sr-only">{title}</span>{update.stale && <span className="block text-muted-foreground">{t("checkStale")}</span>}</span>
              : <span className="min-w-0 flex-1 text-muted-foreground">{update.state === "current" ? (update.stale ? t("checkStale") : tu("descUnchecked")) : desc}</span>}
          </li>;
        })}
      </ul>
    )}
    {current.length > 0 && <p className="text-muted-foreground">{t("noUpdates", { services: current.map(({ name }) => name).join(", ") })}</p>}
  </div>;
}

export function ServiceUpdateStrategies({ services, selection, stackId }: { services: UpdateEligibility["services"]; selection: string; stackId: string }) {
  const t = useTranslations("common.stackUpdates");
  const rows = services.flatMap(({ service, strategy, policySource }) =>
    (selection === "*" || selection === service) && strategy && policySource
      ? [{
        service,
        text: t("strategyDetail", {
          strategy: t(strategy === "tag" ? "strategyTag" : "strategyDigest"),
          source: t(policySource === "label" ? "strategyLabel" : "strategyDefault"),
        }),
        manualVersions: strategy === "tag" && policySource === "default",
      }]
      : [],
  );
  const first = rows[0];
  if (!first) return null;
  const summary = rows.every(({ text }) => text === first.text) ? first.text : t("strategyMixed");

  return <div className="space-y-1">
    <details className="rounded-lg border px-3 py-2 text-sm">
      <summary className="cursor-pointer rounded-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring">
        {t("strategySummary", { summary })}
      </summary>
      <dl className="my-2 grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-x-3 gap-y-1">
        {rows.map(({ service, text }) => <div key={service} className="col-span-full grid grid-cols-subgrid">
          <dt>{service}</dt>
          <dd className="text-muted-foreground">{text}</dd>
        </div>)}
      </dl>
      <Link className="text-primary-text underline" to={`/stacks/${encodeURIComponent(stackId)}?tab=editor`}>{t("strategyEdit")}</Link>
    </details>
    {rows.some(({ manualVersions }) => manualVersions) && <p className="text-xs text-muted-foreground">{t("strategyManualVersions")}</p>}
  </div>;
}
