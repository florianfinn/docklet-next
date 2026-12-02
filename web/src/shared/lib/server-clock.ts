// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original hub clock estimate for run timers.

/**
 * Hub clock estimate from HTTP Date headers. Run timestamps come from the hub, so
 * elapsed times measured against a skewed browser clock would start far from zero.
 *
 * Each answer bounds the offset: the header truncates to whole seconds and was
 * stamped between sending and receiving. Bounds of successive answers are
 * intersected, so the estimate stays within the first answer's bound as it narrows;
 * a contradicting answer (the browser clock was changed) starts a new interval. The
 * correction applies continuously, without a threshold that would switch it on and off.
 */
let low = -Infinity;
let high = Infinity;

/** Slow answers (long polls, queues) give too wide a bound. */
const MAX_ROUND_TRIP_MS = 2000;

/** Records one hub answer's Date header against the local send and receive times. */
export function observeServerDate(header: string | null, sentAt: number, receivedAt: number) {
  const server = header ? Date.parse(header) : NaN;
  const roundTrip = receivedAt - sentAt;
  // A negative round trip means the browser clock stepped back during the request.
  if (!Number.isFinite(server) || roundTrip < 0 || roundTrip > MAX_ROUND_TRIP_MS) return;
  const nextLow = server - receivedAt;
  const nextHigh = server + 1000 - sentAt;
  if (nextLow > high || nextHigh < low) {
    low = nextLow;
    high = nextHigh;
    return;
  }
  low = Math.max(low, nextLow);
  high = Math.min(high, nextHigh);
}

/** Estimated hub minus browser clock in milliseconds; 0 before any usable answer. */
export function serverOffset(): number {
  return Number.isFinite(low) && Number.isFinite(high) ? (low + high) / 2 : 0;
}

/** Current time on the hub clock as epoch milliseconds. */
export function serverNow(): number {
  return Date.now() + serverOffset();
}

/** Test reset. */
export function resetServerClock() {
  low = -Infinity;
  high = Infinity;
}
