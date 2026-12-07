// Source: docklet-next/web/src/features/security/OverviewCharts.tsx
// Revision: a2c76d8f0b3b6cea458c360ab9c5cc46827b44ad
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original outside-press dismissal for touch-opened chart tooltips.

import { useEffect, useRef, useState } from "react";

/**
 * Recharts keeps a touch-opened tooltip after the finger lifts, because touch has no pointer leave.
 * A touch or pen press outside the chart hides it; any press, mouse movement or focus inside the
 * chart restores Recharts' own behaviour. Pass `active` to the chart's Tooltip.
 */
export function useChartTooltipDismiss<T extends HTMLElement = HTMLDivElement>() {
  const ref = useRef<T>(null);
  const [dismissed, setDismissed] = useState(false);
  useEffect(() => {
    const inside = (event: Event) => event.target instanceof Node && !!ref.current?.contains(event.target);
    const onDown = (event: PointerEvent) => {
      if (inside(event)) setDismissed(false);
      else if (event.pointerType !== "mouse") setDismissed(true);
    };
    const onResume = (event: Event) => {
      if (inside(event)) setDismissed(false);
    };
    const onMove = (event: PointerEvent) => {
      if (event.pointerType === "mouse") onResume(event);
    };
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("pointermove", onMove, true);
    document.addEventListener("focusin", onResume, true);
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("pointermove", onMove, true);
      document.removeEventListener("focusin", onResume, true);
    };
  }, []);
  return { ref, active: dismissed ? false : undefined };
}
