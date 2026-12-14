// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import type { StackDetail } from "@/domain/model";
import type { ComposeDraft } from "./use-compose-draft";

/** Consume the navigation proposal once, preserving any existing unsaved editor work. */
export function useEnvWriteDraft(stack: Pick<StackDetail, "id" | "filesUnavailable" | "compose">, draft: ComposeDraft) {
  const location = useLocation(), navigate = useNavigate();
  const address = `${location.pathname}${location.search}`;
  const proposal = location.state?.envWriteDraft as { stackId?: unknown; base?: unknown; compose?: unknown } | undefined;
  const [seen, setSeen] = useState<string>(), [conflictAt, setConflictAt] = useState<string>();
  if (seen !== location.key) {
    setSeen(location.key);
    if (proposal) {
      const current = !stack.filesUnavailable && proposal.stackId === stack.id &&
        proposal.base === stack.compose && proposal.base === draft.compose && !draft.dirty;
      if (current && typeof proposal.compose === "string") {
        draft.setCompose(proposal.compose);
        setConflictAt(undefined);
      } else {
        setConflictAt(address);
      }
    } else if (conflictAt !== address) {
      setConflictAt(undefined);
    }
  }
  // Clear the navigation state after commit, keeping the conflict visible across this replacement.
  useEffect(() => {
    if (proposal) void navigate(address, { replace: true, state: null });
  }, [proposal, address, navigate]);
  return conflictAt === address;
}
