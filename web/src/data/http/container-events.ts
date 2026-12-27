// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original refresh of the container state after Docker events.

/** At most one refresh in this time, however often a container restarts. */
export const CONTAINER_EVENT_REFRESH_MS = 2_000;

/** A crash or a stop outside Docklet reaches the page only as a Docker event: read the shown state again. */
export function createContainerEvents(refresh: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return {
    observe(type: string) {
      if (timer || !type.startsWith("container.")) return;
      timer = setTimeout(() => { timer = undefined; refresh(); }, CONTAINER_EVENT_REFRESH_MS);
    },
    reset() { clearTimeout(timer); timer = undefined; },
  };
}
