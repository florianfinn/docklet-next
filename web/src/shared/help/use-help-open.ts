// Source: docklet-next/issues/864
// Revision: 126684e475e356d474a2e0e6f67c97babc0a3ea7
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Extracted from help-tooltip.tsx for M61 so InfoHint can share the open behaviour.

import { useRef, type RefObject } from "react";

import { useExclusivePopup } from "@/shared/lib/popup-coordinator";

const matches = (el: Element, selector: string) => {
  try {
    return el.matches(selector);
  } catch {
    return true;
  }
};

/**
 * Open state for a help popup. Focus opens it only when the focus is visible
 * (keyboard), so a dialog that focuses its first field's info button on open,
 * or focus returning after a click, shows nothing.
 */
export function useHelpOpen(): { open: boolean; request: (next: boolean) => void; setOpen: (next: boolean) => void; trigger: RefObject<HTMLButtonElement | null> } {
  const [open, setOpen] = useExclusivePopup();
  const trigger = useRef<HTMLButtonElement>(null);
  const request = (next: boolean) => {
    const el = trigger.current;
    if (next && el && el === document.activeElement && !matches(el, ":focus-visible") && !matches(el, ":hover")) return;
    setOpen(next);
  };
  return { open, request, setOpen, trigger };
}
