import type { HostConnection } from "@/domain/model";
import { createStore, useStore } from "@/shared/lib/store";

export interface HostDraft {
  name: string;
  color: string;
  connection: HostConnection;
  route?: import("@/domain/tailnet").NetworkRoute;
  tailnetAuthKey?: string;
  tailnetManagerUrl?: string;
  /** Self-hosted control server the hub uses; written into the agent installer. */
  tailnetControlUrl?: string;
  address: string;
  port: string;
  projectDir: string;
  installDir: string;
  manualIds: boolean;
  puid: string;
  pgid: string;
  detectSocket: boolean;
  socketGid: string;
  token?: string;
  hubUrl?: string;
  /** The hub URL as the operator last typed it; it outlives route switches, while an unedited URL follows the route's candidate. */
  editedHubUrl?: string;
  /** Set once the host is registered; earlier steps become read-only. */
  hostId?: string;
  runId?: string;
  simulateFailure: boolean;
  /** Highest step index reached, for the step rail. */
  reached: number;
}

/** Draft for the open onboarding flow; credentials are never persisted. */
export const onboardingStore = createStore<HostDraft | null>(null);

export function useOnboardingDraft(): HostDraft | null {
  return useStore(onboardingStore, (d) => d);
}

export function patchDraft(patch: Partial<HostDraft>): void {
  onboardingStore.set((d) => (d ? { ...d, ...patch } : d));
}

