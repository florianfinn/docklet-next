// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original shared refusal reason for the stack page's update actions.

import { useTranslations } from "use-intl";
import { useAdapter } from "@/data/use-adapter";
import type { StackDetail } from "@/domain/model";
import { hasUpdate } from "@/domain/updates";
import { useStackUpdateBlock } from "@/shared/components/updates/stack-binding-notice";

/** Every update action on the stack page names the same refusal reason instead of
 * offering an update the server will refuse; selection "*" is the whole stack.
 * `refused` tells surfaces that the header's binding notice already explains it. */
export function useStackBlockedReason(stack: StackDetail) {
  const adapter = useAdapter(), t = useTranslations("stacks.detail");
  const block = useStackUpdateBlock(stack.id, adapter.kind === "http" && stack.services.some((service) => hasUpdate(service.update)));
  const reason = (selection = "*") => block.reason(selection) ?? (block.checking ? t("actions.checkingSupport") : undefined);
  return Object.assign(reason, { manual: (selection = "*") => block.manual(selection), refused: (selection = "*") => block.reason(selection) !== undefined });
}
