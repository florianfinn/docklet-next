// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { useState } from "react";
import { useLocation, useNavigate } from "react-router";
import type { StackDetail } from "@/domain/model";
import type { ComposeDraft } from "./use-compose-draft";

/** Consume the navigation proposal once, preserving any existing unsaved editor work. */
export function useEnvWriteDraft(stack: Pick<StackDetail, "id" | "filesUnavailable">, draft: ComposeDraft) {
  const location = useLocation(), navigate = useNavigate(), [seen, setSeen] = useState<string>(), [conflict, setConflict] = useState(false);
  const proposal = location.state?.envWriteDraft as { stackId?: unknown; base?: unknown; compose?: unknown } | undefined;
  if (seen !== location.key) {
    setSeen(location.key);
    setConflict(!!proposal && (stack.filesUnavailable === true || proposal.stackId !== stack.id || proposal.base !== draft.compose));
    if (!stack.filesUnavailable && proposal?.stackId === stack.id && proposal.base === draft.compose && typeof proposal.compose === "string") draft.setCompose(proposal.compose);
    // Consume the proposal once: a reload or back navigation must not apply it again.
    if (proposal) void navigate(`${location.pathname}${location.search}`, { replace: true, state: null });
  }
  return conflict;
}
