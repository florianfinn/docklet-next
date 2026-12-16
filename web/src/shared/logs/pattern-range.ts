// Source: docklet-next/issues/475
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 hub wall-clock log range conversion.

import { isTime, parseDate, zonedParts, zonedTimeToInstant } from "@/domain/schedule";

/** Hub wall-clock input; conversion shares the schedule fold/gap policy. */
export const localInput = (ms: number, zone: string) => { const p = zonedParts(new Date(ms), zone); return `${p.date}T${p.time}`; };
export const parseInput = (value: string, zone: string) => {
  const [date, time] = value.split("T");
  return date && time && parseDate(date) && isTime(time) ? zonedTimeToInstant(date, time, zone).getTime() : NaN;
};
