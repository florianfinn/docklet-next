import { captureCommandFailure } from "@/shared/components/command-failure";
import { isCancelledError } from "@tanstack/react-query";
import { toast } from "sonner";
import { useTranslations } from "use-intl";
import { useCallback } from "react";

import { type RegisterHostInput } from "@/data/api";
import { useActionRuns } from "@/data/live";
import { isRunBusy } from "@/data/run-gate";
import { useAdapter } from "@/data/use-adapter";
import { queueDemoFailure } from "@/runtime";
import type { ActionKind } from "@/domain/model";
import { useBusyAction } from "@/shared/components/use-busy-action";
import { HostRemovalBlockedError } from "@/data/http/host-commands";
import { useHostError } from "./use-host-error";
import { forgetUnraidDetection } from "./unraid-detection";
import { preferencesStore } from "@/shared/preferences/preferences-store";

/** Host commands with translated errors; progress of connections is shown by action toasts. */
export function useHostCommands() {
  const adapter = useAdapter();
  const t = useTranslations("hosts");
  const errorText = useHostError();
  const guard = useCallback(
    async <T,>(fn: () => Promise<T>): Promise<T | undefined> => {
      const failure = captureCommandFailure(adapter);
      try {
        return await fn();
      } catch (e) {
        // The gate already reported the busy target once (see ActionToasts).
        if (isCancelledError(e) || isRunBusy(e)) return undefined;
        failure.error(errorText(e));
        return undefined;
      }
    },
    [errorText, adapter],
  );
  return {
    register: (input: RegisterHostInput) => guard(() => adapter.registerHost(input)),
    connect: (hostId: string, fail?: boolean) => guard(() => {
      if (fail) queueDemoFailure(adapter, { operation: "connectHost" });
      return adapter.connectHost(hostId).then((result) => { if (typeof result === "string") return result; toast.success(t(result.status === "online" ? "checkOnline" : "checkStandbyOpened")); });
    }),
    reconnect: (hostId: string) => guard(async () => { const result = await adapter.reconnectHost(hostId); if (typeof result === "string") return result; toast.success(t(result.status === "online" ? "checkOnline" : "checkStandbyOpened")); }),
    restartAgent: (hostId: string) => guard(() => adapter.restartAgent(hostId)),
    /** A removal refused over unsettled runs resolves to the typed refusal for the dialog, never a toast. */
    remove: (hostId: string, releaseRuns?: readonly string[]) =>
      guard(async () => {
        try {
          await adapter.removeHost(hostId, releaseRuns);
        } catch (e) {
          if (e instanceof HostRemovalBlockedError) return e;
          throw e;
        }
        // A filter that only listed the removed host would hide everything.
        // A confirmed removal is the only time a remembered Unraid choice for the host is dropped.
        preferencesStore.set((p) => ({ ...p, hostSelection: p.hostSelection.filter((id) => id !== hostId), unraidHidden: p.unraidHidden.filter((id) => id !== hostId) }));
        forgetUnraidDetection(hostId);
        return true;
      }),
    token: (hostId: string) => guard(() => adapter.issueAgentToken(hostId)),
  };
}

export type HostActionKind = Extract<ActionKind, "reconnect" | "onboard" | "agent-restart">;

/**
 * One host action button: busy while its own call runs and while any run of
 * the same kind for this host is still running, so the host card and the
 * settings dialog agree no matter where the action was started.
 */
export function useHostAction(hostId: string, kind: HostActionKind, fn: () => Promise<string | undefined>) {
  const local = useBusyAction(fn);
  const running = useActionRuns().some((r) => r.hostId === hostId && r.kind === kind && r.status === "running");
  return { busy: local.busy || running, run: local.run };
}
