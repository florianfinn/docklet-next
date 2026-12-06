// Source: docklet-next/web/public/app.webmanifest
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original install-offer capture for the web app manifest (#792).

import { useSyncExternalStore } from "react";

/** Chromium's install offer; not in the DOM typings. */
interface InstallPromptEvent extends Event {
  prompt(): Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

/** available: the browser offered installation; installed: running as the app; manual: only the browser menu or share sheet can install. */
export type InstallState = "available" | "installed" | "manual";

let offer: InstallPromptEvent | undefined;
let installed = false;
let captured: Window | undefined;
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((listener) => listener());

/**
 * Keeps the browser's install offer for the settings button instead of its
 * short-lived banner. Call once at startup; repeated calls for the same window are ignored.
 */
export function captureInstallPrompt(target: Window): void {
  if (captured === target) return;
  captured = target;
  target.addEventListener("beforeinstallprompt", (event) => {
    event.preventDefault();
    offer = event as InstallPromptEvent;
    emit();
  });
  target.addEventListener("appinstalled", () => {
    installed = true;
    offer = undefined;
    emit();
  });
}

function standalone(): boolean {
  if (typeof window === "undefined") return false;
  return window.matchMedia?.("(display-mode: standalone)").matches === true || (navigator as Navigator & { standalone?: boolean }).standalone === true;
}

export function installState(): InstallState {
  return installed || standalone() ? "installed" : offer ? "available" : "manual";
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useInstallState(): InstallState {
  return useSyncExternalStore(subscribe, installState, () => "manual");
}

/** Shows the browser's install dialog once; a dismissed offer is gone until the browser offers again. */
export async function promptInstall(): Promise<void> {
  const event = offer;
  if (!event) return;
  offer = undefined;
  emit();
  await event.prompt();
  await event.userChoice;
}

/** Test seam: forget the captured offer and window. */
export function resetInstallPrompt(): void {
  offer = undefined;
  installed = false;
  captured = undefined;
  emit();
}
