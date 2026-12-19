// Source: docklet-next/issues/817
// Revision: c39877be55dd2f7c4a0987ee15f6a3fbf13a8b6b
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original shared rebuild confirmation and action guards. M64 #533: drift-unavailable consent.

import { useTranslations } from "use-intl";
import { useCapability } from "@/data/use-capability";
import { useStackRunLock, type StackSource } from "@/features/stacks/run-lock";
import type { Stack } from "@/domain/model";
import type { StackDeployOptions } from "@/data/adapter";
import { needsDriftConfirmation, requestImageDriftConfirmation } from "./image-drift-request";

export interface RebuildRequest { stack: Stack; source: StackSource; options: StackDeployOptions; execute?: (options: StackDeployOptions) => Promise<string | undefined> }
export const requestRebuild = (request: RebuildRequest) => window.dispatchEvent(new CustomEvent("docklet:rebuild", { detail: request }));

export function useRebuildDeploy(stack: Stack, source: StackSource = "stack", execute?: RebuildRequest["execute"]) {
  const capability = useCapability("redeployStack", { kind: "stack", id: stack.id });
  const lock = useStackRunLock(stack.id, source);
  const t = useTranslations("stacks.rebuild");
  const disabled = !!stack.busyActionId || !!stack.inventory?.stale || !capability.available || lock.locked;
  return { blocked: () => !stack.hasBuildDirective || disabled || lock.blocked(), visible: stack.hasBuildDirective === true, disabled, title: capability.reason, label: t("action"),
    start: () => {
      if (!stack.hasBuildDirective || disabled || lock.blocked()) return;
      if (needsDriftConfirmation(stack)) requestImageDriftConfirmation({ stack, command: "redeploy", options: { pullPolicy: "build" }, onAccepted: options => { requestRebuild({ stack, source, options, execute }); } });
      else requestRebuild({ stack, source, options: { pullPolicy: "build" }, execute });
    } };
}
