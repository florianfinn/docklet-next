// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: dfdfa084478d327818d8c57b0973d638f80861f6
// Retrieved: 2026-10-15
// License: Apache-2.0
// Deviations: Original UI capability hook for issue 38.

import { useQuery } from "@tanstack/react-query";
import { useTranslations } from "use-intl";

import { GENERIC_REASON, HUB_REF, type ResourceRef } from "./capability";
import { operationReasonKey } from "./operation-reason";
import { useAdapter } from "./use-adapter";

/** A control remains disabled until both its adapter mapping and server descriptor are readable. */
/** Cache key of one capability read; consumers that recheck at a later gesture read the same entry. */
export const capabilityQueryKey = (operationId: string, resourceRef: ResourceRef = HUB_REF) => ["capability", operationId, resourceRef.kind, resourceRef.id] as const;

export function useCapability(operationId: string, resourceRef: ResourceRef = HUB_REF) {
  const adapter = useAdapter();
  const operation = useTranslations("containers.operationReasons");
  const t = useTranslations("activity.capability");
  const query = useQuery({
    queryKey: capabilityQueryKey(operationId, resourceRef),
    queryFn: () => adapter.getCapability(operationId, resourceRef),
  });
  const available = adapter.kind === "demo" ? query.data?.available !== false : query.data?.available === true;
  const code = query.data?.disabledReasonCode ?? GENERIC_REASON;
  // Origin assignment has its own refusal text; the shared one describes edit locks.
  const specific = operationId === "setContainerOrigin" && code === "container.origin-locked" ? "originAssignLocked" : operationReasonKey(code);
  const reason = specific ? operation(specific) : code === "capability.mapping-unavailable" ? t("mappingUnavailable") : t("unavailable");
  return { available, pending: query.isPending, reason: available ? undefined : reason };
}
