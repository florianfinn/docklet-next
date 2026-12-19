// Source: docklet-next/docs/design/runtime-control.md
// Revision: d4229b124f079376c959142b63235f6a739be2a9711e0228ec5a63ab552f8cf0
// Retrieved: 2026-11-20
// License: Apache-2.0
// Deviations: Original peer identity confirmation contract for issue 531. M64 #533: parent warning subject for unparented container actions.

import type { components } from "@/api/generated/schema";
import { runtimeBlocker, safeRuntimeFile, type RuntimeIdentityBlocker, type RuntimePeer } from "./runtime-blocker";

export type RuntimeParentWarning = components["schemas"]["ImageRuntimeParentWarning"];
/** What the operator confirms: unreadable peers of a stack (#531) or a container no readable stack owns (W3). */
export type RuntimeConfirmationSubject = { kind: "peers"; blocker: RuntimeIdentityBlocker } | { kind: "parent"; parent: RuntimeParentWarning };

export interface RuntimePeerConfirmation {
 subject: RuntimeConfirmationSubject;
 host: string;
 signal: AbortSignal;
 settle: (confirmed: boolean) => void;
}
let consumer: ((request: RuntimePeerConfirmation) => void) | undefined;
export function registerRuntimePeerConfirmation(next: (request: RuntimePeerConfirmation) => void) {
 consumer = next;
 return () => { if (consumer === next) consumer = undefined; };
}

// The action owner awaits a deliberate answer only after a definitive refusal.
// Missing UI or identity cancellation fails closed; neither can resend an action.
export function confirmRuntimePeers(subject: RuntimeConfirmationSubject, host: string, signal: AbortSignal): Promise<boolean> {
 if (!consumer || signal.aborted) return Promise.resolve(false);
 return new Promise((resolve) => {
  let done = false;
  const settle = (value: boolean) => { if (done) return; done = true; signal.removeEventListener("abort", abort); resolve(value); };
  const abort = () => settle(false);
  signal.addEventListener("abort", abort, { once: true });
  consumer!({ subject, host, signal, settle });
 });
}

const object = (value: unknown): Record<string, unknown> => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : {};

/** The confirmable parent warning of a runtime.parent-unresolved refusal, or undefined when any fact is unsafe. */
export function runtimeParent(code: unknown, value: unknown): RuntimeParentWarning | undefined {
 if (code !== "runtime.parent-unresolved") return;
 const p = object(value);
 const project = runtimeBlocker("runtime.target-unavailable", { name: p.project, reason: "compose.identity-unreadable", archived: false })?.name;
 if (!project || typeof p.digest !== "string" || !/^[a-f0-9]{64}$/i.test(p.digest) || !Number.isSafeInteger(p.count) || (p.count as number) < 0) return;
 const count = p.count as number, list = p.peers === undefined ? [] : p.peers;
 if ((p.reason === "compose.project-external") !== (count === 0) || (p.reason !== "compose.project-external" && p.reason !== "compose.owner-unreadable")) return;
 if (!Array.isArray(list) || list.length !== Math.min(count, 16)) return;
 const peers: RuntimePeer[] = [], seen = new Set<string>();
 for (const entry of list) {
  const peer = object(entry);
  const valid = runtimeBlocker("runtime.target-unavailable", { name: peer.name, reason: peer.reason, archived: peer.archived, peerId: peer.peerId });
  if (!valid?.peerId || seen.has(valid.peerId) || valid.reason === "compose.name-undeterminable" || valid.reason === "compose.duplicate" || peer.file !== undefined && !safeRuntimeFile(peer.file)) return;
  seen.add(valid.peerId);
  peers.push({ peerId: valid.peerId, name: valid.name, reason: valid.reason, archived: valid.archived, ...(peer.file ? { file: peer.file as string } : {}) });
 }
 return { project, reason: p.reason, digest: p.digest.toLowerCase(), count, ...(peers.length ? { peers } : {}) };
}
