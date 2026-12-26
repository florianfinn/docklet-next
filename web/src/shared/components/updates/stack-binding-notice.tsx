// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original contract-gated read-only binding explanations; the refusal reason for update actions. M60 #841: strategy details use only the current successful eligibility read. M60 #840: env-write opt-in draft for proven variable bindings. M64 #853: contract 35 direct env-write save.

import { EnvWriteSwitchRow } from "./env-write-action";
import { RebuildDeployButton } from "./rebuild-deploy";
import { useId, useMemo, useState } from "react";
import { useTranslations } from "use-intl";
import { useQuery } from "@tanstack/react-query";
import { useAdapter } from "@/data/use-adapter";
import { useHosts, useStack } from "@/data/queries";
import { useCapability } from "@/data/use-capability";
import { splitInventoryId } from "@/data/http/inventory-mapping";
import type { Service } from "@/domain/model";
import { hasUpdate } from "@/domain/updates";
import { envWriteVariables } from "@/domain/compose/env-write-label";
import { Button } from "@/shared/ui/button";
import { Alert, AlertDescription, AlertTitle } from "@/shared/ui/alert";
import { Badge } from "@/shared/ui/badge";
import { TruncatedList } from "../truncated-list";
import type { ImageBinding } from "@/data/http/update-binding";
import { BindingRefusal } from "./binding-refusal";
import { approvalGroups, useBindingText } from "./binding-text";
import { ChevronDown, TriangleAlert } from "lucide-react";

/** Bindings that refuse a selection: project scope, the selected service, or for
 * the whole stack only services with a pending update (the server skips the rest).
 * An unknown update set keeps every service binding. */
export function blockingBindings(bindings: ImageBinding[], selection: string, updatable: ReadonlySet<string> | undefined) {
  return bindings.filter((binding) => binding.scope === "project" || (selection === "*" ? !updatable || updatable.has(binding.service ?? "") : binding.service === selection));
}

export function useStackEligibility(stackId: string, enabled = true) {
  const adapter = useAdapter(), hosts = useHosts(), hostId = stackId.includes("~") ? splitInventoryId(stackId)[0] : "";
  const read = useCapability("getUpdateBaseline", { kind: "stack", id: stackId });
  const host = hosts.data?.find((row) => row.id === hostId);
  const supported = hostId === "0" || (host?.componentVersion?.agentContractVersion ?? 0) >= 23;
  // Only the hub itself and agents from contract 35 serve the revision-checked label save.
  const labelSave = hostId === "0" || (host?.componentVersion?.agentContractVersion ?? 0) >= 35;
  const query = useQuery({ queryKey: ["stack", stackId, "update-eligibility"], queryFn: () => adapter.getUpdateEligibility!(stackId), enabled: adapter.kind === "http" && enabled && supported && read.available && !!adapter.getUpdateEligibility, staleTime: 0 });
  const stack = useStack(stackId), services = stack.data?.services;
  const updatable = services ? new Set(services.filter((service) => hasUpdate(service.update)).map((service) => service.name)) : undefined;
  // Only a current successful read predicts; data retained after a failed refetch or
  // a version change to an agent without the read predicts nothing.
  const data = enabled && supported && read.available && query.status === "success" ? query.data : undefined;
  const bindings = data?.project ? [data.project] : (data?.services ?? []).flatMap((row) => row.binding ? [row.binding] : []);
  return { ...query, data, bindings, updatable, envWriteRevision: labelSave ? data?.savedRevision : undefined, checking: enabled && !!adapter.getUpdateEligibility && read.available && ((hostId !== "0" && hosts.isPending) || supported && query.isPending) };
}
const listItem = (text: string) => ({ key: text, text });

/** Dialog only: `selection` is the dialog's service selection; `onSelectService` switches the
 * whole-stack view to one variable-bound service, where its env-write action lives;
 * `submitBinding` is Install's refusal, whose rebuild action this notice owns. */
export function StackBindingNotice({ stackId, enabled = true, actions = true, quietOnlyWithUpdates = false, selection = "*", onSelectService, submitBinding, editorDirty = false }: { stackId: string; enabled?: boolean; actions?: boolean; quietOnlyWithUpdates?: boolean; selection?: string; onSelectService?: (service: string) => void; submitBinding?: ImageBinding; editorDirty?: boolean }) {
  const eligibility = useStackEligibility(stackId, enabled);
  const stack = useStack(stackId).data;
  const driftText = useTranslations("stacks.imageDrift"), bindingText = useBindingText(), t = useTranslations("common.stackUpdates");
  const [expanded, setExpanded] = useState(false), id = useId();
  const savedCompose = !stack?.filesUnavailable ? stack?.compose : undefined;
  const allowed = useMemo(() => actions && savedCompose ? envWriteVariables(savedCompose) : new Map<string, string>(), [actions, savedCompose]);
  if (!enabled) return null;
  const serviceUpdates = new Map(stack?.services.map(service => [service.name, service.update]));
  const hasDrift = (binding: ImageBinding) => !!serviceUpdates.get(binding.service ?? "")?.runningImageRefs?.length;
  // The dialog explains what blocks the selection plus drift and pending updates; a
  // service without an update stays quiet. A variable-bound update is an instruction.
  if (!actions) {
    const pending = (binding: ImageBinding) => { const update = serviceUpdates.get(binding.service ?? ""); return !!update && hasUpdate(update); };
    const blocking = new Set(blockingBindings(eligibility.bindings, selection, eligibility.updatable));
    const relevant = eligibility.bindings.filter(binding => blocking.has(binding) || hasDrift(binding) || pending(binding));
    // One rebuild action for the stack, also for several build refusals or one returned by Install.
    const canRebuild = stack?.hasBuildDirective && [...eligibility.bindings, ...(submitBinding ? [submitBinding] : [])].some(binding => binding.reason === "build-service" && !hasDrift(binding));
    const bound = (binding: ImageBinding) => binding.reason.startsWith("variable-") && !!binding.service && !hasDrift(binding);
    // Services sharing a variable share one instruction.
    const instructions = new Map<string, ImageBinding[]>();
    for (const binding of relevant.filter(bound)) {
      const text = bindingText(binding, serviceUpdates.get(binding.service!));
      instructions.set(text, [...instructions.get(text) ?? [], binding]);
    }
    const blocked = relevant.filter(binding => bound(binding) && blocking.has(binding));
    return <>
      {relevant.filter(binding => !bound(binding)).map((binding, index) => hasDrift(binding)
        ? <p key={binding.service}>{binding.service}: {driftText("title")}</p>
        : <BindingRefusal key={binding.service ?? index} binding={binding} stack={stack} rebuild={false} />)}
      {instructions.size > 0 && <Alert role="group" aria-label={t("variableNotice")} className={blocked.length ? "border-warning/40 bg-warning/8 [&>svg]:text-warning" : undefined}>
        <TriangleAlert />
        {blocked.length > 0 && <AlertTitle className="line-clamp-none text-warning">{t("variableBlocked", { count: blocked.length })}</AlertTitle>}
        <AlertDescription className="flex min-w-0 flex-col items-stretch gap-3 [overflow-wrap:anywhere]">
          {[...instructions].map(([text, bindings]) => <div key={text} className="flex flex-col items-start gap-1">
            <span className="font-medium text-foreground">{bindings.map(binding => binding.service).join(", ")}</span>
            <p role="status">{text}</p>
            {/* Shared users of a variable cannot be proven from here; the selected service's own action decides.
              * Only services the dialog's picker lists (from the same stack read) can be selected. */}
            {selection === "*" && onSelectService && bindings.filter(binding => binding.reason === "variable-reference" && binding.shape && binding.variable && stack?.services.some(service => service.name === binding.service))
              .map(binding => <Button key={binding.service} size="sm" variant="link" className="h-auto p-0 whitespace-normal text-left" onClick={() => onSelectService(binding.service!)}>{t("reviewService", { service: binding.service! })}</Button>)}
          </div>)}
        </AlertDescription>
      </Alert>}
      {canRebuild && <RebuildDeployButton stack={stack} />}
    </>;
  }
  const groups = approvalGroups(eligibility.data, stack?.services ?? []);
  const groupedServices = new Set(groups.flatMap(group => group.services));
  const pendingApprovals = groups.reduce((n, group) => n + group.pending.length, 0);
  // Quiet explanations only while an update is pending (S1 review R2); nothing to explain otherwise.
  const anyPending = !quietOnlyWithUpdates || !!stack?.services.some(service => hasUpdate(service.update));
  const removable = [...allowed];
  const variables = [...new Set(groups.map(group => group.variable))];
  const quiet = eligibility.bindings.filter(binding => !groupedServices.has(binding.service ?? ""));
  const canRebuild = stack?.hasBuildDirective && quiet.some(binding => binding.reason === "build-service" && !hasDrift(binding));
  return <>
    {stack && (groups.length > 0 || removable.length > 0) && (
      <div className="flex min-w-0 flex-col gap-2 text-sm">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <Button size="sm" variant="ghost" className="h-auto min-h-8 whitespace-normal text-left" aria-expanded={expanded} aria-controls={id} onClick={() => setExpanded(!expanded)}>
            <ChevronDown data-icon="inline-start" className={expanded ? "rotate-180" : undefined} />
            {groups.length > 0 ? t("approvalCount", { count: pendingApprovals }) : t("approvalSettings")}
          </Button>
          {variables.length > 0 && <><span aria-hidden className="text-muted-foreground">·</span><TruncatedList items={variables.map(variable => ({ ...listItem(variable), node: <Badge variant="secondary" className="whitespace-normal break-all font-mono">{variable}</Badge> }))} /></>}
        </div>
        <div id={id} hidden={!expanded}>
          {expanded && <ul className="flex flex-col gap-2">
            {groups.map(group => (
              <EnvWriteSwitchRow key={group.key} stack={stack} conflict={group.conflict} services={group.services} revision={eligibility.envWriteRevision} editorDirty={editorDirty}>
                <span className="col-start-1 row-start-1 min-w-0 break-all font-mono">
                  {group.variable}<small className="block text-muted-foreground">{group.path ?? t("approvalFileUnknown")}</small>
                </span>
                <TruncatedList className="col-span-full row-start-2 font-mono sm:col-span-1 sm:col-start-2 sm:row-start-1" itemClassName="break-all" items={[...group.targets].map(listItem)} />
                <TruncatedList className="col-span-full row-start-3 text-muted-foreground sm:col-span-1 sm:col-start-3 sm:row-start-1" items={group.services.map(listItem)} />
              </EnvWriteSwitchRow>
            ))}
            {removable.map(([service, variable]) => (
              <EnvWriteSwitchRow key={service} stack={stack} allowed services={[service]} revision={eligibility.envWriteRevision} editorDirty={editorDirty}>
                <span className="col-start-1 row-start-1 break-all font-mono">{variable}</span>
                <span className="col-start-1 row-start-2 break-all text-muted-foreground sm:col-start-3 sm:row-start-1">{service}</span>
              </EnvWriteSwitchRow>
            ))}
          </ul>}
        </div>
      </div>
    )}
    {anyPending && quiet.length > 0 && <div className="flex flex-col items-start gap-1 text-sm text-muted-foreground">
      {quiet.map((binding, index) => (
        <p key={binding.service ?? index} role="status">{hasDrift(binding)
          ? <>{binding.service}: {driftText("title")}</>
          : bindingText(binding, serviceUpdates.get(binding.service ?? ""))}</p>
      ))}
      {canRebuild && <RebuildDeployButton stack={stack} />}
    </div>}
  </>;
}

/** What refuses a stack's pending updates, for the hover card; read only while that card is open. */
export function useStackUpdateRefusal(stackId: string, services: Pick<Service, "name" | "update">[]) {
  const eligibility = useStackEligibility(stackId);
  const pending = new Set(services.filter(service => hasUpdate(service.update)).map(service => service.name));
  return pending.size > 0 ? blockingBindings(eligibility.bindings, "*", pending) : [];
}

export function StackUpdateRefusal({ bindings, services }: { bindings: ImageBinding[]; services: Pick<Service, "name" | "update">[] }) {
  const t = useTranslations("common.stackUpdates"), text = useBindingText();
  const variables = [...new Set(bindings.flatMap(binding => binding.reason.startsWith("variable-") && binding.variable ? [binding.variable] : []))];
  const bound = bindings.filter(binding => binding.reason.startsWith("variable-") && binding.variable);
  const other = bindings.filter(binding => !bound.includes(binding));
  return <Alert role="status" className="mx-4 mb-3 w-auto border-warning/40 bg-warning/8 px-3 py-2.5 text-xs [&>svg]:text-warning">
    <TriangleAlert />
    {bound.length > 0 && <AlertTitle className="line-clamp-none text-warning">{t("variableBlocked", { count: bound.length })}</AlertTitle>}
    <AlertDescription className="flex min-w-0 flex-col items-start gap-1.5 text-xs [overflow-wrap:anywhere]">
      {variables.length > 0 && <><span className="flex flex-wrap gap-1">{variables.map(variable => <Badge key={variable} variant="secondary" className="whitespace-normal break-all font-mono">{variable}</Badge>)}</span><p>{t("variableBlockedHint")}</p></>}
      {other.map((binding, index) => <p key={binding.service ?? index}>{text(binding, services.find(service => service.name === binding.service)?.update)}</p>)}
    </AlertDescription>
  </Alert>;
}

/** Why an update of the selection ("*" = whole stack, else one service) is not
 * offered, by the dialog's rule, for action surfaces that hide their update
 * button; undefined when offered. A service without a binding keeps its own action. */
export function useStackUpdateBlock(stackId: string, enabled = true) {
  const eligibility = useStackEligibility(stackId, enabled), text = useBindingText(), stack = useStack(stackId);
  const reason = (selection: string) => {
    const blocking = blockingBindings(eligibility.bindings, selection, eligibility.updatable);
    return blocking.length > 0 ? blocking.map(b => text(b, stack.data?.services.find(s => s.name === b.service)?.update)).join(" ") : undefined;
  };
  const manual = (selection: string) => {
    const bindings = blockingBindings(eligibility.bindings, selection, eligibility.updatable).filter(binding =>
      binding.reason.startsWith("variable-") && eligibility.updatable?.has(binding.service ?? "") &&
      (binding.reason !== "variable-reference" || binding.shape && binding.variable));
    return bindings.length ? bindings.map(binding => text(binding, stack.data?.services.find(s => s.name === binding.service)?.update)).join(" ") : undefined;
  };
  return { checking: eligibility.checking, reason, manual };
}
