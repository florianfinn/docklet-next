// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original contract-gated read-only binding explanations; the refusal reason for update actions. M60 #841: strategy details use only the current successful eligibility read. M60 #840: env-write opt-in draft for proven variable bindings.

import { EnvWriteAction } from "./env-write-action";
import { RebuildDeployButton } from "./rebuild-deploy";
import { useTranslations } from "use-intl";
import { useQuery } from "@tanstack/react-query";
import { useAdapter } from "@/data/use-adapter";
import { useHosts, useStack } from "@/data/queries";
import { useCapability } from "@/data/use-capability";
import { splitInventoryId } from "@/data/http/inventory-mapping";
import { hasUpdate } from "@/domain/updates";
import type { ImageBinding } from "@/data/http/update-binding";
import { BindingRefusal } from "./binding-refusal";
import { useBindingText } from "./binding-text";
import { TriangleAlert } from "lucide-react";
import { Alert, AlertDescription } from "@/shared/ui/alert";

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
export function StackBindingNotice({ stackId, enabled = true, actions = true }: { stackId: string; enabled?: boolean; actions?: boolean }) {
  const eligibility = useStackEligibility(stackId, enabled);
  const stack=useStack(stackId), driftText=useTranslations("stacks.imageDrift"), bindingText=useBindingText();
  // Old agents, unknown versions and failed reads predict nothing; a real refusal explains itself.
  if (!enabled) return null;
  // Every current binding is explained, also for a service the update leaves out (#594).
  const builds = eligibility.bindings.filter(binding => binding.reason === "build-service" && !stack.data?.services.some(s => s.name === binding.service && s.update.runningImageRefs?.length));
  return <>{builds.length > 0 && stack.data?.hasBuildDirective && <Alert role="status" className="border-warning/40 bg-warning/8"><TriangleAlert className="text-warning" /><AlertDescription className="flex flex-wrap items-center gap-2"><span>{builds.map(b => bindingText(b)).join(" ")}</span><RebuildDeployButton stack={stack.data} /></AlertDescription></Alert>}{eligibility.bindings.filter(binding => !(stack.data?.hasBuildDirective && builds.includes(binding))).map((binding, index) => stack.data?.services.some(s=>s.name===binding.service && s.update.runningImageRefs?.length) ? <p key={binding.service}>{binding.service}: {driftText("title")}</p> : <div key={`${binding.scope}:${binding.service ?? index}:${binding.reason}`}><BindingRefusal binding={binding} stack={stack.data} />{actions && stack.data && binding.shape && binding.variable && binding.service && <EnvWriteAction stack={stack.data} service={binding.service} binding={binding} close={() => {}} />}</div>)}</>;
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
