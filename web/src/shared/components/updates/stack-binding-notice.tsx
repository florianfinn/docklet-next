// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original contract-gated read-only binding explanations; the refusal reason for update actions. M60 #841: strategy details use only the current successful eligibility read. M60 #840: env-write opt-in draft for proven variable bindings.

import { EnvWriteGroupAction, EnvWriteSwitchRow } from "./env-write-action";
import { RebuildDeployButton } from "./rebuild-deploy";
import { useId, useMemo, useState } from "react";
import { useTranslations } from "use-intl";
import { useQuery } from "@tanstack/react-query";
import { useAdapter } from "@/data/use-adapter";
import { useHosts, useStack } from "@/data/queries";
import { useCapability } from "@/data/use-capability";
import { splitInventoryId } from "@/data/http/inventory-mapping";
import { hasUpdate } from "@/domain/updates";
import { envWriteVariables, variableUsers } from "@/domain/compose/env-write-label";
import { Button } from "@/shared/ui/button";
import { Badge } from "@/shared/ui/badge";
import { TruncatedList } from "../truncated-list";
import type { ImageBinding } from "@/data/http/update-binding";
import { BindingRefusal } from "./binding-refusal";
import { approvalGroups, useBindingText } from "./binding-text";
import { ChevronDown } from "lucide-react";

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
  const query = useQuery({ queryKey: ["stack", stackId, "update-eligibility"], queryFn: () => adapter.getUpdateEligibility!(stackId), enabled: adapter.kind === "http" && enabled && supported && read.available && !!adapter.getUpdateEligibility, staleTime: 0 });
  const stack = useStack(stackId), services = stack.data?.services;
  const updatable = services ? new Set(services.filter((service) => hasUpdate(service.update)).map((service) => service.name)) : undefined;
  // Only a current successful read predicts; data retained after a failed refetch or
  // a version change to an agent without the read predicts nothing.
  const data = enabled && supported && read.available && query.status === "success" ? query.data : undefined;
  const bindings = data?.project ? [data.project] : (data?.services ?? []).flatMap((row) => row.binding ? [row.binding] : []);
  return { ...query, data, bindings, updatable, checking: enabled && !!adapter.getUpdateEligibility && read.available && ((hostId !== "0" && hosts.isPending) || supported && query.isPending) };
}
const listItem = (text: string) => ({ key: text, text });
// The writer needs every Compose user of the variable opted in; eligibility omits inactive
// profiles and may be older than the source, so the users must equal the group exactly.
const completeGroup = (compose: string, group: { variable: string; services: string[] }) => {
  const users = variableUsers(compose, group.variable);
  return !!users?.length && users.length === group.services.length && users.every(service => group.services.includes(service));
};

/** Dialog only: `selection` is the dialog's service selection; `onDraft` offers the
 * env-write draft for variable-bound updates of the whole stack and closes the dialog;
 * `submitBinding` is Install's refusal, whose rebuild action this notice owns. */
export function StackBindingNotice({ stackId, enabled = true, actions = true, quietOnlyWithUpdates = false, selection = "*", onDraft, submitBinding }: { stackId: string; enabled?: boolean; actions?: boolean; quietOnlyWithUpdates?: boolean; selection?: string; onDraft?: () => void; submitBinding?: ImageBinding }) {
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
    // A shared variable is approved for all its users at once; the draft is offered at the group's first row.
    const groups = onDraft && selection === "*" ? approvalGroups(eligibility.data, stack?.services ?? []) : [];
    const groupAt = new Map<string, (typeof groups)[number]>();
    for (const group of groups) {
      const first = relevant.find(binding => binding.service && group.pending.includes(binding.service));
      if (first?.service) groupAt.set(first.service, group);
    }
    return <>
      {relevant.map((binding, index) => {
        if (hasDrift(binding)) return <p key={binding.service}>{binding.service}: {driftText("title")}</p>;
        if (!binding.reason.startsWith("variable-") || !binding.service) return <BindingRefusal key={binding.service ?? index} binding={binding} stack={stack} rebuild={false} />;
        const group = groupAt.get(binding.service);
        return <div key={binding.service} className="flex flex-col items-start gap-2 text-sm">
          <p role="status">{bindingText(binding, serviceUpdates.get(binding.service))}</p>
          {group && stack && onDraft && (group.conflict || !completeGroup(stack.compose, group)
            ? <p className="text-muted-foreground">{t("approvalConflict")}</p>
            : <EnvWriteGroupAction stack={stack} services={group.services} variable={group.variable} path={group.path} close={onDraft} />)}
        </div>;
      })}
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
              <EnvWriteSwitchRow key={group.key} stack={stack} conflict={group.conflict} services={group.services}>
                <span className="col-start-1 row-start-1 min-w-0 break-all font-mono">
                  {group.variable}<small className="block text-muted-foreground">{group.path ?? t("approvalFileUnknown")}</small>
                </span>
                <TruncatedList className="col-span-full row-start-2 font-mono sm:col-span-1 sm:col-start-2 sm:row-start-1" itemClassName="break-all" items={[...group.targets].map(listItem)} />
                <TruncatedList className="col-span-full row-start-3 text-muted-foreground sm:col-span-1 sm:col-start-3 sm:row-start-1" items={group.services.map(listItem)} />
              </EnvWriteSwitchRow>
            ))}
            {removable.map(([service, variable]) => (
              <EnvWriteSwitchRow key={service} stack={stack} allowed services={[service]}>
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
