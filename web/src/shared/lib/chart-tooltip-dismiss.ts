// Source: docklet-next/web/src/features/security/OverviewCharts.tsx
// Revision: a2c76d8f0b3b6cea458c360ab9c5cc46827b44ad
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original outside-press dismissal for touch-opened chart tooltips.

import { useEffect, useRef, useState } from "react";

/**
 * Recharts keeps a touch-opened tooltip after the finger lifts, because touch has no pointer leave.
 * A press outside the chart hides it until the next press inside; pass `active` to the chart's Tooltip.
 */
export function useChartTooltipDismiss<T extends HTMLElement = HTMLDivElement>() {
  const ref = useRef<T>(null);
  const [dismissed, setDismissed] = useState(false);
  useEffect(() => {
    const onDown = (event: PointerEvent) => setDismissed(!(event.target instanceof Node && ref.current?.contains(event.target)));
    document.addEventListener("pointerdown", onDown, true);
    return () => document.removeEventListener("pointerdown", onDown, true);
  }, []);
  return { ref, active: dismissed ? false : undefined };
}
