// Source: docklet-next/issues/483
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 return target after local sign-in.

const FALLBACK = "/dashboard";
const BASE = "http://docklet.invalid";
const GATE_PATHS = new Set(["/login", "/setup"]);

/** The requested in-app location (path, query and hash) that local sign-in returns to. */
export function requestedLocation(location: { pathname: string; search: string; hash: string }): string {
  return location.pathname + location.search + location.hash;
}

/**
 * Where local sign-in continues: the stored in-app target when it is safe, else the dashboard. Safe means one leading
 * `/`, no backslash or control character, same origin after resolving, and not a sign-in or setup gate.
 */
export function returnTarget(value: unknown): string {
  // eslint-disable-next-line no-control-regex
  if (typeof value !== "string" || !value.startsWith("/") || value.startsWith("//") || /[\\\u0000-\u001f\u007f]/.test(value)) return FALLBACK;
  let url: URL;
  try { url = new URL(value, BASE); } catch { return FALLBACK; }
  if (url.origin !== BASE) return FALLBACK;
  const target = url.pathname + url.search + url.hash;
  // Resolving dot segments can leave a network path (`/a/..//host`): check the serialized result again.
  if (target.startsWith("//")) return FALLBACK;
  // Route matching ignores case and percent-encoding, so the gate check does too.
  let path: string;
  try { path = decodeURIComponent(url.pathname).toLowerCase().replace(/\/+$/, "") || "/"; } catch { return FALLBACK; }
  if (GATE_PATHS.has(path)) return FALLBACK;
  return target;
}
