// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original refresh of the container state after Docker events.

/** At most one refresh in this time, however often a container restarts. */
export const CONTAINER_EVENT_REFRESH_MS = 2_000;
const MINUTE_MS = 60_000, SAMPLE_MARGIN_MS = 10_000;

/**
 * A crash or a stop outside Docklet starts no run; the hub only marks the event frame: read the shown state again.
 * Whether a stopped container failed comes from the hub's sample at each full minute (runtime-history.md), which is
 * older than the event. So read again after each of the next two samples; the second covers a slow host.
 */
export function createContainerEvents(refresh: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined, sample: ReturnType<typeof setTimeout> | undefined, samples = 0;
  const afterSample = () => {
    sample = setTimeout(() => { sample = undefined; refresh(); if (--samples > 0) afterSample(); }, MINUTE_MS - Date.now() % MINUTE_MS + SAMPLE_MARGIN_MS);
  };
  return {
    observe(containers: boolean | undefined) {
      if (!containers) return;
      samples = 2;
      if (!sample) afterSample();
      timer ??= setTimeout(() => { timer = undefined; refresh(); }, CONTAINER_EVENT_REFRESH_MS);
    },
    reset() { clearTimeout(timer); clearTimeout(sample); timer = sample = undefined; samples = 0; },
  };
}
