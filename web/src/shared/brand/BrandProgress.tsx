// Source: docklet-next/issues/580
// Revision: 0564141e448f582b173733d72d7abd7007725c0d
// Retrieved: 2026-12-20
// License: Apache-2.0
// Deviations: Original cross-fade from the looping loader to the static logo when a long wait ends.

import { useEffect, useState } from "react";

import { cn } from "@/shared/lib/utils";

import { BrandLoader } from "./BrandLoader";
import { BrandLogo } from "./BrandLogo";

/** Fade duration; the loader stays mounted (and looping) until it is invisible. */
export const SETTLE_FADE_MS = 500;
/** Loader bar (h-0.5) plus its gap-4: the box keeps this height so the text below does not jump. */
const BAR_SPACE = 18;
const layer = "col-start-1 row-start-1 transition-opacity motion-reduce:transition-none";

/** Loader while `done` is false; then the static logo fades in over it and the loader fades out. */
export function BrandProgress({ done, size = 48 }: { done: boolean; size?: number }) {
  const [settled, setSettled] = useState(done);
  // A new wait brings the loader back at once; only the fade-out waits.
  if (!done && settled) setSettled(false);
  useEffect(() => {
    if (!done) return;
    const timer = setTimeout(() => setSettled(true), SETTLE_FADE_MS);
    return () => clearTimeout(timer);
  }, [done]);
  return <span data-slot="brand-progress" data-done={done || undefined} className="grid items-start justify-items-center" style={{ minHeight: size + BAR_SPACE }}>
    {!settled && <span aria-hidden={done || undefined} className={cn(layer, done && "opacity-0")} style={{ transitionDuration: `${SETTLE_FADE_MS}ms` }}><BrandLoader size={size} /></span>}
    <span aria-hidden={!done || undefined} className={cn(layer, !done && "opacity-0")} style={{ transitionDuration: `${SETTLE_FADE_MS}ms` }}><BrandLogo size={size} motion={false} /></span>
  </span>;
}
