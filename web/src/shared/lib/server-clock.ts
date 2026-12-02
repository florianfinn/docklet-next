// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original hub clock estimate for run timers.

/**
 * Hub clock estimate from HTTP Date headers. Run timestamps come from the hub, so
 * elapsed times measured against a skewed browser clock would start far from zero.
 */
let offset = 0;

/** Date headers have one-second resolution; smaller differences stay uncorrected. */
const TOLERANCE_MS = 2000;
/** Slow answers (long polls, queues) give no usable midpoint. */
const MAX_ROUND_TRIP_MS = 2000;

/** Records one answer's Date header against the local send and receive times. */
export function observeServerDate(header: string | null, sentAt: number, receivedAt: number) {
  const server = header ? Date.parse(header) : NaN;
  if (!Number.isFinite(server) || receivedAt - sentAt > MAX_ROUND_TRIP_MS) return;
  // The header truncates to whole seconds; +500 ms centres it.
  const difference = server + 500 - (sentAt + receivedAt) / 2;
  offset = Math.abs(difference) > TOLERANCE_MS ? difference : 0;
}

/** Current time on the hub clock as epoch milliseconds. */
export function serverNow(): number {
  return Date.now() + offset;
}

/** Test reset. */
export function resetServerClock() {
  offset = 0;
}
