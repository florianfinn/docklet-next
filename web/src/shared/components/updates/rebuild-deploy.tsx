// Source: docklet-next/issues/817
// Revision: c39877be55dd2f7c4a0987ee15f6a3fbf13a8b6b
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original shared rebuild confirmation and action guards.

import { useRebuildDeploy, requestRebuild, type RebuildRequest } from "./use-rebuild-deploy";
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslations } from "use-intl";
import { useLocation } from "react-router";
import type { Stack } from "@/domain/model";
import { useAdapter } from "@/data/use-adapter";
import { useCapability } from "@/data/use-capability";
import { useStack } from "@/data/queries";
import { identityLifetime } from "@/data/identity-lifetime";
import { useImageError } from "@/features/images/use-image-error";
import { ConfirmDialog } from "../confirm-dialog";
import { Button } from "@/shared/ui/button";
import { rememberImageDriftIntent } from "./image-drift-request";

export function RebuildDeployButton({ stack, disabled = false }: { stack: Stack; disabled?: boolean }) {
  const action = useRebuildDeploy(stack);
  return action.visible ? <Button size="sm" variant="outline" disabled={disabled || action.disabled} title={action.title} onClick={action.start}>{action.label}</Button> : null;
}

function RebuildConfirmation({ request, close }: { request: RebuildRequest; close: () => void }) {
  const adapter = useAdapter(), t = useTranslations("stacks.rebuild"), updates = useTranslations("common.stackUpdates"), error = useImageError();
  const stack = useStack(request.stack.id);
  const current = stack.data ?? request.stack;
  const action = useRebuildDeploy(current, request.source);
  const read = useCapability("getUpdateBaseline", { kind: "stack", id: current.id });
  const baseline = useQuery({ queryKey: ["stack", current.id, "update-baseline"], queryFn: () => adapter.getUpdateBaseline!(current.id), enabled: read.available && !!adapter.getUpdateBaseline, staleTime: 0 });
  const usable = read.available && !baseline.isError && baseline.data?.available === true;
  const reason = !read.available ? read.reason ?? error("update.baseline-unavailable") : baseline.isError ? error(baseline.error) : baseline.data ? error(baseline.data.code ?? "update.baseline-unavailable") : updates("loading");
  return <ConfirmDialog open onOpenChange={open => { if (!open) close(); }} title={t("action")} confirmLabel={t("action")} formatError={request.execute ? undefined : error} confirmDisabled={!action.visible || action.disabled}
    description={<><p>{current.buildServices?.length ? t("servicesNamed", { services: current.buildServices.join(", ") }) : t("services")}</p><p>{t("baseImages")}</p><p role="status">{usable ? t("pointKept") : read.available && baseline.isPending ? updates("loading") : t("noPoint", { reason })}</p></>}
    onConfirm={() => {
      if (action.blocked()) return false;
      const lifetime = identityLifetime(adapter), version = lifetime.version();
      return (request.execute ? request.execute(request.options) : adapter.runStackCommand(current.id, "redeploy", request.options)).then(id => {
        if (id && lifetime.active() && lifetime.version() === version) rememberImageDriftIntent(id, { stack: current, command: "redeploy", options: request.options, onAccepted: options => { requestRebuild({ stack: current, source: request.source, options, execute: request.execute }); } });
        return id;
      });
    }} />;
}
export function RebuildDeployController() {
  const adapter = useAdapter(), location = useLocation();
  const [selection, setSelection] = useState<{ request: RebuildRequest; location: string }>();
  useEffect(() => {
    const receive = (event: Event) => setSelection({ request: (event as CustomEvent<RebuildRequest>).detail, location: location.key });
    window.addEventListener("docklet:rebuild", receive);
    const off = identityLifetime(adapter).listen(() => setSelection(undefined));
    return () => { off(); window.removeEventListener("docklet:rebuild", receive); };
  }, [adapter, location.key]);
  return selection?.location === location.key ? <RebuildConfirmation request={selection.request} close={() => setSelection(undefined)} /> : null;
}
